package main

import (
	"fmt"

	"k8s.io/utils/ptr"

	helmv1beta1 "dev.upbound.io/models/io/crossplane/m/helm/v1beta1"
	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
)

const (
	externalNameAnnKey = "crossplane.io/external-name"
	releaseNamespace   = "flux-system"

	// Helm waits for a release up to this long, which absorbs webhook
	// start-up races and registry rate limiting.
	releaseWaitTimeout   = "1800s"
	releaseRollbackTries = 15
)

// metadata is the metadata of every composed resource: the XR's labels, and
// the annotations. Crossplane adds the composition-resource-name annotation
// from the desired resources' keys.
func (p *parameters) metadata(name string, annotations map[string]string) *metav1.ObjectMeta {
	labels := map[string]string{}
	for k, v := range p.labels {
		labels[k] = v
	}
	m := &metav1.ObjectMeta{Name: ptr.To(name), Labels: &labels}
	if len(annotations) > 0 {
		m.Annotations = &annotations
	}
	return m
}

func (p *parameters) policies() *[]helmv1beta1.ReleaseSpecManagementPoliciesItem {
	policies := make([]helmv1beta1.ReleaseSpecManagementPoliciesItem, len(p.managementPolicies))
	for i, m := range p.managementPolicies {
		policies[i] = helmv1beta1.ReleaseSpecManagementPoliciesItem(m)
	}
	return &policies
}

func (p *parameters) release(meta *metav1.ObjectMeta, chart *helmv1beta1.ReleaseSpecForProviderChart, values map[string]any) *helmv1beta1.Release {
	return &helmv1beta1.Release{
		APIVersion: ptr.To(helmv1beta1.ReleaseAPIVersionhelmMCrossplaneIoV1Beta1),
		Kind:       ptr.To(helmv1beta1.ReleaseKindRelease),
		Metadata:   meta,
		Spec: &helmv1beta1.ReleaseSpec{
			ProviderConfigRef: &helmv1beta1.ReleaseSpecProviderConfigRef{
				Kind: ptr.To("ProviderConfig"),
				Name: ptr.To(p.providerConfigName),
			},
			ManagementPolicies: p.policies(),
			RollbackLimit:      ptr.To(int32(releaseRollbackTries)),
			ForProvider: &helmv1beta1.ReleaseSpecForProvider{
				Chart:       chart,
				Namespace:   ptr.To(releaseNamespace),
				Values:      (*helmv1beta1.ReleaseSpecForProviderValues)(&values),
				Wait:        ptr.To(true),
				WaitTimeout: ptr.To(releaseWaitTimeout),
			},
		},
	}
}

// fluxRelease installs Flux itself.
func fluxRelease(p *parameters) *helmv1beta1.Release {
	return p.release(
		p.metadata(keyFlux, nil),
		&helmv1beta1.ReleaseSpecForProviderChart{
			Name:    ptr.To("flux2"),
			Version: ptr.To(p.fluxVersion),
			URL:     ptr.To(fmt.Sprintf("https://github.com/fluxcd-community/helm-charts/releases/download/flux2-%s/flux2-%s.tgz", p.fluxVersion, p.fluxVersion)),
		},
		map[string]any{
			"imageAutomationController": map[string]any{"create": false},
			"imageReflectionController": map[string]any{"create": false},
		},
	)
}

// syncRelease syncs the Git source into the cluster. Its external name is the
// provider config's name.
func syncRelease(p *parameters) *helmv1beta1.Release {
	kustomization := map[string]any{
		"sourceRef": map[string]any{"kind": "GitRepository"},
		"interval":  p.gitInterval,
		"path":      p.gitPath,
	}
	if p.kubeConfigName != "" {
		kustomization["kubeConfig"] = map[string]any{
			"secretRef": map[string]any{
				"name": p.kubeConfigName,
				"key":  p.kubeConfigKey,
			},
		}
	}
	return p.release(
		p.metadata(keySync, map[string]string{externalNameAnnKey: p.providerConfigName}),
		&helmv1beta1.ReleaseSpecForProviderChart{
			Name:       ptr.To("flux2-sync"),
			Version:    ptr.To(p.fluxSyncVersion),
			Repository: ptr.To("https://fluxcd-community.github.io/helm-charts"),
		},
		map[string]any{
			"gitRepository": map[string]any{
				"spec": map[string]any{
					"timeout":  p.gitTimeout,
					"interval": p.gitInterval,
					"url":      p.gitURL,
					"ref":      map[string]any{"name": p.gitRef, "branch": ""},
				},
			},
			"kustomization": map[string]any{"spec": kustomization},
		},
	)
}

// usage keeps release-flux (the Flux controllers and CRDs) until sync-flux is
// uninstalled. It has no generated model, so it is a map.
func usage(p *parameters, fluxName, syncName string) map[string]any {
	release := func(name string) map[string]any {
		return map[string]any{
			"apiVersion":  "helm.m.crossplane.io/v1beta1",
			"kind":        "Release",
			"resourceRef": map[string]any{"name": name},
		}
	}
	return map[string]any{
		"apiVersion": "protection.crossplane.io/v1beta1",
		"kind":       "Usage",
		"metadata":   p.metadata(keyUsage, nil),
		"spec": map[string]any{
			"replayDeletion": true,
			"reason":         "release-flux (Flux controllers and CRDs) must stay until sync-flux is uninstalled",
			"of":             release(fluxName),
			"by":             release(syncName),
		},
	}
}
