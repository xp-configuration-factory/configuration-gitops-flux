// Package main generates the E2ETest for Flux: a network and an EKS cluster, then a Flux instance on it.
// The ProviderConfig it creates uses web identity (no credential value is in this program).
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
)

func main() {
	manifests := resourcesToItems[metav1alpha1.E2ETestSpecManifestsItem](
		eks(),
		flux(),
	)
	initResources := resourcesToItems[metav1alpha1.E2ETestSpecInitResourcesItem](
		noDefaultActivation(),
		pkg("Configuration", "configuration-aws-eks", "xpkg.upbound.io/upbound/configuration-aws-eks:v2.4.0"),
		pkg("Configuration", "configuration-aws-network", "xpkg.upbound.io/upbound/configuration-aws-network:v2.2.0"),
		pkg("Provider", "upbound-provider-family-aws", "xpkg.upbound.io/upbound/provider-family-aws:v2.11.0"),
	)
	extraResources := resourcesToItems[metav1alpha1.E2ETestSpecExtraResourcesItem](
		providerConfig(),
		// Not a manifest: up deletes manifests all at once, and in-cluster
		// controllers (public subnets) lose the AWS APIs with the network's
		// routes before they delete their volumes and load balancers. The
		// workflow deletes extraResources after everything else.
		network(),
	)
	test := metav1alpha1.E2ETest{
		APIVersion: ptr.To(metav1alpha1.E2ETestAPIVersionmetaDevUpboundIoV1Alpha1),
		Kind:       ptr.To(metav1alpha1.E2ETestKindE2ETest),
		Metadata: &metav1.ObjectMeta{
			Name: ptr.To("flux-e2e-test"),
		},
		Spec: &metav1alpha1.E2ETestSpec{
			Crossplane: &metav1alpha1.E2ETestSpecCrossplane{
				Version: ptr.To("2.5.0-up.2"),
				State:   ptr.To(metav1alpha1.E2ETestSpecCrossplaneStateRunning),
				AutoUpgrade: &metav1alpha1.E2ETestSpecCrossplaneAutoUpgrade{
					Channel: ptr.To(metav1alpha1.E2ETestSpecCrossplaneAutoUpgradeChannelRapid),
				},
			},
			DefaultConditions:     &[]string{"Ready"},
			Manifests:             &manifests,
			InitResources:         &initResources,
			ExtraResources:        &extraResources,
			SetupTimeoutSeconds:   ptr.To(600),
			CleanupTimeoutSeconds: ptr.To(600),
			SkipDelete:            ptr.To(false),
			TimeoutSeconds:        ptr.To(4500),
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

// noDefaultActivation switches off the default policy, which activates every
// type: the Flux instance becomes Ready only if this package's own policy
// activates all it composes. The network and cluster packages ship theirs.
func noDefaultActivation() map[string]any {
	return map[string]any{
		"apiVersion": "apiextensions.crossplane.io/v1alpha1",
		"kind":       "ManagedResourceActivationPolicy",
		"metadata":   map[string]any{"name": "default"},
		"spec":       map[string]any{"activate": []string{""}},
	}
}

func providerConfig() map[string]any {
	return map[string]any{
		"apiVersion": "aws.m.upbound.io/v1beta1",
		"kind":       "ProviderConfig",
		"metadata": map[string]any{
			"name":      "default",
			"namespace": "default",
		},
		"spec": map[string]any{
			"credentials": map[string]any{
				"source": "Upbound",
				"upbound": map[string]any{
					"webIdentity": map[string]any{
						"roleARN": "arn:aws:iam::609897127049:role/solutions-e2e-provider-aws",
					},
				},
			},
		},
	}
}

func pkg(kind, name, pkg string) map[string]any {
	return map[string]any{
		"apiVersion": "pkg.crossplane.io/v1",
		"kind":       kind,
		"metadata":   map[string]any{"name": name},
		"spec":       map[string]any{"package": pkg},
	}
}

func subnet(az, kind, cidr string) map[string]any {
	return map[string]any{"availabilityZone": az, "type": kind, "cidrBlock": cidr}
}

func network() map[string]any {
	return map[string]any{
		"apiVersion": "aws.platform.upbound.io/v1alpha1",
		"kind":       "Network",
		"metadata": map[string]any{
			"name":      "configuration-gitops-flux-network",
			"namespace": "default",
		},
		"spec": map[string]any{
			"parameters": map[string]any{
				"id":           "uptest-gitops-flux-cluster",
				"region":       "us-west-1",
				"vpcCidrBlock": "192.168.0.0/16",
				"subnets": []any{
					subnet("us-west-1b", "public", "192.168.0.0/18"),
					subnet("us-west-1c", "public", "192.168.64.0/18"),
					subnet("us-west-1b", "private", "192.168.128.0/18"),
					subnet("us-west-1c", "private", "192.168.192.0/18"),
				},
			},
		},
	}
}

func eks() map[string]any {
	return map[string]any{
		"apiVersion": "aws.platform.upbound.io/v1alpha1",
		"kind":       "EKS",
		"metadata": map[string]any{
			"name":      "configuration-gitops-flux-cluster",
			"namespace": "default",
		},
		"spec": map[string]any{
			"parameters": map[string]any{
				"accessConfig": map[string]any{
					"authenticationMode":                      "API_AND_CONFIG_MAP",
					"bootstrapClusterCreatorAdminPermissions": true,
				},
				"id": "uptest-gitops-flux-cluster",
				"nodes": map[string]any{
					"count": 1,
					// t3.small allows 11 pods per node. The EKS addons (kube-proxy,
					// vpc-cni, coredns x2, pod-identity-agent, ebs-csi x3) take 8, and
					// the Flux controllers need 4 more, so one stays Pending and the
					// Helm release never becomes ready. t3.medium allows 17.
					"instanceType": "t3.medium",
				},
				"region":  "us-west-1",
				"version": "1.33",
			},
		},
	}
}

func flux() map[string]any {
	return map[string]any{
		"apiVersion": "gitops.platform.upbound.io/v1alpha1",
		"kind":       "Flux",
		"metadata": map[string]any{
			"name":      "test-flux-instance",
			"namespace": "default",
		},
		"spec": map[string]any{
			"parameters": map[string]any{
				"providerConfigName": "uptest-gitops-flux-cluster",
				"managementPolicies": []any{"*"},
				"operators": map[string]any{
					"flux":     map[string]any{"version": "2.16.4"},
					"fluxSync": map[string]any{"version": "1.13.4"},
				},
				"source": map[string]any{
					"git": map[string]any{
						// A small, valid kustomization that sets its own namespace and
						// creates it: the sync Helm release waits for Flux to reconcile
						// it, so the XR's readiness depends on the synced content, and
						// the XR sets no target namespace for objects that lack one.
						// The previous source, the root of a large repository, never got
						// a status from Flux; whether its size was the cause is untested.
						"url":      "https://github.com/stefanprodan/podinfo",
						"ref":      map[string]any{"name": "refs/tags/6.7.1"},
						"interval": "5m0s",
						"timeout":  "60s",
						"path":     "./deploy/overlays/dev",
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
