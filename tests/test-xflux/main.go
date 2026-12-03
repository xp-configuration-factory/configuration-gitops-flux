// Package main generates the composition test for the Flux composition.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	helmv1beta1 "dev.upbound.io/models/io/crossplane/m/helm/v1beta1"
	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
)

func main() {
	assertResources := resourcesToItems[metav1alpha1.CompositionTestSpecAssertResourcesItem](
		fluxRelease(),
		syncRelease(),
	)
	test := metav1alpha1.CompositionTest{
		APIVersion: ptr.To(metav1alpha1.CompositionTestAPIVersionmetaDevUpboundIoV1Alpha1),
		Kind:       ptr.To(metav1alpha1.CompositionTestKindCompositionTest),
		Metadata: &metav1.ObjectMeta{
			Name: ptr.To("flux-test"),
		},
		Spec: &metav1alpha1.CompositionTestSpec{
			AssertResources: &assertResources,
			CompositionPath: ptr.To("apis/flux/composition.yaml"),
			XrPath:          ptr.To("examples/flux-xr.yaml"),
			XrdPath:         ptr.To("apis/flux/definition.yaml"),
			TimeoutSeconds:  ptr.To(120),
			Validate:        ptr.To(false),
		},
	}

	// Wrap in items array as expected by the test runner
	output := map[string]interface{}{
		"items": []interface{}{test},
	}
	out, err := yaml.Marshal(output)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error encoding YAML: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(string(out))
}

func providerConfigRef() *helmv1beta1.ReleaseSpecProviderConfigRef {
	return &helmv1beta1.ReleaseSpecProviderConfigRef{
		Kind: ptr.To("ProviderConfig"),
		Name: ptr.To("configuration-gitops-flux"),
	}
}

func policies() *[]helmv1beta1.ReleaseSpecManagementPoliciesItem {
	return &[]helmv1beta1.ReleaseSpecManagementPoliciesItem{"*"}
}

// fluxRelease is the expected flux2 release.
func fluxRelease() helmv1beta1.Release {
	return helmv1beta1.Release{
		APIVersion: ptr.To(helmv1beta1.ReleaseAPIVersionhelmMCrossplaneIoV1Beta1),
		Kind:       ptr.To(helmv1beta1.ReleaseKindRelease),
		Metadata: &metav1.ObjectMeta{
			Name: ptr.To("release-flux"),
			Annotations: &map[string]string{
				"crossplane.io/composition-resource-name": "release-flux",
			},
		},
		Spec: &helmv1beta1.ReleaseSpec{
			ProviderConfigRef:  providerConfigRef(),
			ManagementPolicies: policies(),
			ForProvider: &helmv1beta1.ReleaseSpecForProvider{
				Chart: &helmv1beta1.ReleaseSpecForProviderChart{
					Name:    ptr.To("flux2"),
					Version: ptr.To("2.10.6"),
					URL:     ptr.To("https://github.com/fluxcd-community/helm-charts/releases/download/flux2-2.10.6/flux2-2.10.6.tgz"),
				},
				Namespace: ptr.To("flux-system"),
				Values: &helmv1beta1.ReleaseSpecForProviderValues{
					"imageAutomationController": map[string]any{"create": false},
					"imageReflectionController": map[string]any{"create": false},
				},
			},
		},
	}
}

// syncRelease is the expected flux2-sync release.
func syncRelease() helmv1beta1.Release {
	return helmv1beta1.Release{
		APIVersion: ptr.To(helmv1beta1.ReleaseAPIVersionhelmMCrossplaneIoV1Beta1),
		Kind:       ptr.To(helmv1beta1.ReleaseKindRelease),
		Metadata: &metav1.ObjectMeta{
			Name: ptr.To("sync-flux"),
			Annotations: &map[string]string{
				"crossplane.io/composition-resource-name": "sync-flux",
				"crossplane.io/external-name":             "configuration-gitops-flux",
			},
		},
		Spec: &helmv1beta1.ReleaseSpec{
			ProviderConfigRef:  providerConfigRef(),
			ManagementPolicies: policies(),
			ForProvider: &helmv1beta1.ReleaseSpecForProvider{
				Chart: &helmv1beta1.ReleaseSpecForProviderChart{
					Name:       ptr.To("flux2-sync"),
					Version:    ptr.To("1.7.2"),
					Repository: ptr.To("https://fluxcd-community.github.io/helm-charts"),
				},
				Namespace: ptr.To("flux-system"),
				Values: &helmv1beta1.ReleaseSpecForProviderValues{
					"gitRepository": map[string]any{
						"spec": map[string]any{
							// An expression key: the composed release must not set gitImplementation.
							"(gitImplementation == null)": true,
							"timeout":                     "60s",
							"interval":                    "5m0s",
							"url":                         "https://github.com/upbound/platform-ref-aws/",
							"ref": map[string]any{
								"name":   "refs/heads/main",
								"branch": "",
							},
						},
					},
					"kustomization": map[string]any{
						"spec": map[string]any{
							"sourceRef": map[string]any{"kind": "GitRepository"},
							"interval":  "5m0s",
							"path":      "/",
						},
					},
				},
			},
		},
	}
}

func toItem[T any](resource interface{}) T {
	var item T
	if err := convertViaJSON(&item, resource); err != nil {
		panic(fmt.Sprintf("converting item: %v", err))
	}
	return item
}

func resourcesToItems[T any](resources ...interface{}) []T {
	items := make([]T, 0, len(resources))
	for _, res := range resources {
		items = append(items, toItem[T](res))
	}
	return items
}

func convertViaJSON(to, from any) error {
	bs, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(bs, to)
}
