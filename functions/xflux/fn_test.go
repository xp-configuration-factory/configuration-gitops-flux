package main

import (
	"context"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

const minimalParams = `{"providerConfigName":"pc","source":{"git":{"url":"https://example.com/repo","ref":{"name":"refs/heads/main"}}}}`

func xrJSON(meta, params string) string {
	return `{"apiVersion":"gitops.platform.upbound.io/v1alpha1","kind":"Flux","metadata":{"name":"f","namespace":"default"` + meta + `},"spec":{"parameters":` + params + `}}`
}

// observedRelease is an observed Helm release with the given Ready status.
func observedRelease(name, ready string) *fnv1.Resource {
	return &fnv1.Resource{Resource: resource.MustStructJSON(`{"apiVersion":"helm.m.crossplane.io/v1beta1","kind":"Release",` +
		`"metadata":{"name":"` + name + `-abc12","namespace":"default"},` +
		`"status":{"conditions":[{"type":"Ready","status":"` + ready + `","reason":"x","lastTransitionTime":"2025-01-01T00:00:00Z"}]}}`)}
}

func run(t *testing.T, xr string, observed ...map[string]*fnv1.Resource) *fnv1.RunFunctionResponse {
	t.Helper()
	state := &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}}
	for _, o := range observed {
		state.Resources = o
	}
	req := &fnv1.RunFunctionRequest{Observed: state}
	rsp, err := (&Function{log: logging.NewNopLogger()}).RunFunction(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return rsp
}

func fatals(rsp *fnv1.RunFunctionResponse) []string {
	var msgs []string
	for _, r := range rsp.GetResults() {
		if r.GetSeverity() == fnv1.Severity_SEVERITY_FATAL {
			msgs = append(msgs, r.GetMessage())
		}
	}
	return msgs
}

func desired(t *testing.T, rsp *fnv1.RunFunctionResponse, name string) map[string]any {
	t.Helper()
	r, ok := rsp.GetDesired().GetResources()[name]
	if !ok {
		t.Fatalf("%s: not composed", name)
	}
	return r.GetResource().AsMap()
}

func release(meta map[string]any, policies []any, providerConfig string, chart, values map[string]any) map[string]any {
	return map[string]any{
		"apiVersion": "helm.m.crossplane.io/v1beta1",
		"kind":       "Release",
		"metadata":   meta,
		"spec": map[string]any{
			"providerConfigRef":  map[string]any{"kind": "ProviderConfig", "name": providerConfig},
			"managementPolicies": policies,
			"rollbackLimit":      float64(15),
			"forProvider": map[string]any{
				"chart":       chart,
				"namespace":   "flux-system",
				"values":      values,
				"wait":        true,
				"waitTimeout": "1800s",
			},
		},
	}
}

func TestRunFunction(t *testing.T) {
	fluxValues := map[string]any{
		"imageAutomationController": map[string]any{"create": false},
		"imageReflectionController": map[string]any{"create": false},
	}
	syncValues := func(timeout, interval, url, ref, path string, kubeConfig map[string]any) map[string]any {
		kustomization := map[string]any{
			"sourceRef": map[string]any{"kind": "GitRepository"},
			"interval":  interval,
			"path":      path,
		}
		if kubeConfig != nil {
			kustomization["kubeConfig"] = kubeConfig
		}
		return map[string]any{
			"gitRepository": map[string]any{"spec": map[string]any{
				"timeout": timeout, "interval": interval, "url": url,
				"ref": map[string]any{"name": ref, "branch": ""},
			}},
			"kustomization": map[string]any{"spec": kustomization},
		}
	}
	fluxChart := func(v string) map[string]any {
		return map[string]any{
			"name": "flux2", "version": v,
			"url": "https://github.com/fluxcd-community/helm-charts/releases/download/flux2-" + v + "/flux2-" + v + ".tgz",
		}
	}
	syncChart := func(v string) map[string]any {
		return map[string]any{"name": "flux2-sync", "version": v, "repository": "https://fluxcd-community.github.io/helm-charts"}
	}

	cases := map[string]struct {
		meta     string
		params   string
		wantFlux map[string]any
		wantSync map[string]any
	}{
		"Defaults": {
			params: minimalParams,
			wantFlux: release(map[string]any{"name": "release-flux", "labels": map[string]any{}},
				[]any{"*"}, "pc", fluxChart("2.10.6"), fluxValues),
			wantSync: release(map[string]any{"name": "sync-flux", "labels": map[string]any{},
				"annotations": map[string]any{externalNameAnnKey: "pc"}},
				[]any{"*"}, "pc", syncChart("1.7.2"),
				syncValues("60s", "5m0s", "https://example.com/repo", "refs/heads/main", "/", nil)),
		},
		"EmptyValuesFallBackToDefaults": {
			params: `{"providerConfigName":"pc","managementPolicies":[],"operators":{"flux":{"version":""},"fluxSync":{"version":""}},"kubeConfigSecretRef":{"key":""},` +
				`"source":{"git":{"url":"https://example.com/repo","ref":{},"path":"","interval":"","timeout":""}}}`,
			wantFlux: release(map[string]any{"name": "release-flux", "labels": map[string]any{}},
				[]any{"*"}, "pc", fluxChart("2.10.6"), fluxValues),
			wantSync: release(map[string]any{"name": "sync-flux", "labels": map[string]any{},
				"annotations": map[string]any{externalNameAnnKey: "pc"}},
				[]any{"*"}, "pc", syncChart("1.7.2"),
				syncValues("60s", "5m0s", "https://example.com/repo", "", "/", nil)),
		},
		"EverythingSet": {
			meta: `,"labels":{"team":"a"}`,
			params: `{"providerConfigName":"other","managementPolicies":["Create","Observe"],` +
				`"operators":{"flux":{"version":"3.0.0"},"fluxSync":{"version":"2.0.0"}},` +
				`"kubeConfigSecretRef":{"name":"kc","key":"cfg"},` +
				`"source":{"git":{"url":"ssh://git@example.com/repo","ref":{"name":"refs/tags/v1"},"path":"/clusters","interval":"1h","timeout":"2m"}}}`,
			wantFlux: release(map[string]any{"name": "release-flux", "labels": map[string]any{"team": "a"}},
				[]any{"Create", "Observe"}, "other", fluxChart("3.0.0"), fluxValues),
			wantSync: release(map[string]any{"name": "sync-flux", "labels": map[string]any{"team": "a"},
				"annotations": map[string]any{externalNameAnnKey: "other"}},
				[]any{"Create", "Observe"}, "other", syncChart("2.0.0"),
				syncValues("2m", "1h", "ssh://git@example.com/repo", "refs/tags/v1", "/clusters",
					map[string]any{"secretRef": map[string]any{"name": "kc", "key": "cfg"}})),
		},
		"KubeConfigKeyDefault": {
			params: `{"providerConfigName":"pc","kubeConfigSecretRef":{"name":"kc"},"source":{"git":{"url":"http://example.com/r","ref":{"name":"main"}}}}`,
			wantFlux: release(map[string]any{"name": "release-flux", "labels": map[string]any{}},
				[]any{"*"}, "pc", fluxChart("2.10.6"), fluxValues),
			wantSync: release(map[string]any{"name": "sync-flux", "labels": map[string]any{},
				"annotations": map[string]any{externalNameAnnKey: "pc"}},
				[]any{"*"}, "pc", syncChart("1.7.2"),
				syncValues("60s", "5m0s", "http://example.com/r", "main", "/",
					map[string]any{"secretRef": map[string]any{"name": "kc", "key": "kubeconfig"}})),
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rsp := run(t, xrJSON(tc.meta, tc.params), map[string]*fnv1.Resource{keyFlux: observedRelease(keyFlux, "True")})
			if f := fatals(rsp); len(f) != 0 {
				t.Fatalf("fatal results: %q", f)
			}
			var names []string
			for n := range rsp.GetDesired().GetResources() {
				names = append(names, n)
			}
			slices.Sort(names)
			if diff := cmp.Diff([]string{keyFlux, keySync}, names); diff != "" {
				t.Errorf("desired resources (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantFlux, desired(t, rsp, keyFlux)); diff != "" {
				t.Errorf("%s (-want +got):\n%s", keyFlux, diff)
			}
			if diff := cmp.Diff(tc.wantSync, desired(t, rsp, keySync)); diff != "" {
				t.Errorf("%s (-want +got):\n%s", keySync, diff)
			}
		})
	}
}

func TestRunFunctionGates(t *testing.T) {
	xr := xrJSON("", minimalParams)
	cases := map[string]struct {
		observed map[string]*fnv1.Resource
		want     []string
	}{
		// sync-flux's CRDs come with release-flux: wait for it.
		"NothingObserved": {want: []string{keyFlux}},
		"FluxNotReady": {
			observed: map[string]*fnv1.Resource{keyFlux: observedRelease(keyFlux, "False")},
			want:     []string{keyFlux},
		},
		"FluxReady": {
			observed: map[string]*fnv1.Resource{keyFlux: observedRelease(keyFlux, "True")},
			want:     []string{keyFlux, keySync},
		},
		// Once sync-flux exists it stays, whatever release-flux's state.
		"SyncKeptWhenFluxNotReady": {
			observed: map[string]*fnv1.Resource{
				keyFlux: observedRelease(keyFlux, "False"),
				keySync: observedRelease(keySync, "True"),
			},
			want: []string{keyFlux, keySync, keyUsage},
		},
		// Deletion order: release-flux outlives sync-flux.
		"BothObserved": {
			observed: map[string]*fnv1.Resource{
				keyFlux: observedRelease(keyFlux, "True"),
				keySync: observedRelease(keySync, "True"),
			},
			want: []string{keyFlux, keySync, keyUsage},
		},
		"OnlySyncObserved": {
			observed: map[string]*fnv1.Resource{keySync: observedRelease(keySync, "True")},
			want:     []string{keyFlux, keySync},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rsp := run(t, xr, tc.observed)
			if f := fatals(rsp); len(f) != 0 {
				t.Fatalf("fatal results: %q", f)
			}
			var names []string
			for n := range rsp.GetDesired().GetResources() {
				names = append(names, n)
			}
			slices.Sort(names)
			want := slices.Clone(tc.want)
			slices.Sort(want)
			if diff := cmp.Diff(want, names); diff != "" {
				t.Errorf("desired resources (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRunFunctionUsage(t *testing.T) {
	rsp := run(t, xrJSON(`,"labels":{"team":"a"}`, minimalParams), map[string]*fnv1.Resource{
		keyFlux: observedRelease(keyFlux, "True"),
		keySync: observedRelease(keySync, "True"),
	})
	want := map[string]any{
		"apiVersion": "protection.crossplane.io/v1beta1",
		"kind":       "Usage",
		"metadata":   map[string]any{"name": keyUsage, "labels": map[string]any{"team": "a"}},
		"spec": map[string]any{
			"replayDeletion": true,
			"reason":         "release-flux (Flux controllers and CRDs) must stay until sync-flux is uninstalled",
			"of": map[string]any{
				"apiVersion": "helm.m.crossplane.io/v1beta1", "kind": "Release",
				"resourceRef": map[string]any{"name": "release-flux-abc12"},
			},
			"by": map[string]any{
				"apiVersion": "helm.m.crossplane.io/v1beta1", "kind": "Release",
				"resourceRef": map[string]any{"name": "sync-flux-abc12"},
			},
		},
	}
	if diff := cmp.Diff(want, desired(t, rsp, keyUsage)); diff != "" {
		t.Errorf("%s (-want +got):\n%s", keyUsage, diff)
	}
}

func TestRunFunctionFatal(t *testing.T) {
	git := func(g string) string {
		return `{"providerConfigName":"pc","source":{"git":` + g + `}}`
	}
	cases := map[string]struct {
		params string
		want   string
	}{
		"NoParameters":         {params: `null`, want: "spec.parameters.providerConfigName is required"},
		"NoProviderConfigName": {params: `{"source":{"git":{"url":"https://e.com","ref":{}}}}`, want: "spec.parameters.providerConfigName is required"},
		"NoSource":             {params: `{"providerConfigName":"pc"}`, want: "spec.parameters.source is required"},
		"NoGit":                {params: `{"providerConfigName":"pc","source":{}}`, want: "spec.parameters.source.git is required"},
		"NoRef":                {params: git(`{"url":"https://e.com"}`), want: "spec.parameters.source.git.ref is required"},
		"NoURL":                {params: git(`{"ref":{}}`), want: "spec.parameters.source.git.url is required"},
		"BadURL": {
			params: git(`{"url":"ftp://e.com","ref":{}}`),
			want:   "spec.parameters.source.git.url 'ftp://e.com' must match ^(http|https|ssh)://.*$",
		},
		"BadInterval": {
			params: git(`{"url":"https://e.com","ref":{},"interval":"5x"}`),
			want:   "spec.parameters.source.git.interval '5x' must match ^([0-9]+(\\.[0-9]+)?(ms|s|m|h))+$",
		},
		"TimeoutInHours": {
			params: git(`{"url":"https://e.com","ref":{},"timeout":"1h"}`),
			want:   "spec.parameters.source.git.timeout '1h' must match ^([0-9]+(\\.[0-9]+)?(ms|s|m))+$",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rsp := run(t, xrJSON("", tc.params))
			if got := fatals(rsp); len(got) != 1 || got[0] != tc.want {
				t.Errorf("fatal results: want [%s], got %q", tc.want, got)
			}
			if n := len(rsp.GetDesired().GetResources()); n != 0 {
				t.Errorf("desired resources: want none, got %d", n)
			}
		})
	}
}
