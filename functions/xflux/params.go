package main

import (
	"fmt"
	"regexp"

	"github.com/crossplane/function-sdk-go/errors"

	gitopsv1alpha1 "dev.upbound.io/models/io/upbound/platform/gitops/v1alpha1"
)

// The composition resource names this function emits.
const (
	keyFlux  = "release-flux"
	keySync  = "sync-flux"
	keyUsage = "usage-release-flux-by-sync-flux"
)

// Defaults for parameters that are unset or empty.
const (
	defaultFluxVersion     = "2.10.6"
	defaultFluxSyncVersion = "1.7.2"
	defaultGitPath         = "/"
	defaultGitInterval     = "5m0s"
	defaultGitTimeout      = "60s"
	defaultKubeConfigKey   = "kubeconfig"
)

// The formats the XRD sets on the Git source's url, interval and timeout.
var (
	urlPattern      = regexp.MustCompile(`^(http|https|ssh)://.*$`)
	intervalPattern = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?(ms|s|m|h))+$`)
	timeoutPattern  = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?(ms|s|m))+$`)
)

// parameters are the XR's spec.parameters, validated and with defaults
// applied.
type parameters struct {
	labels             map[string]string
	providerConfigName string
	managementPolicies []string
	fluxVersion        string
	fluxSyncVersion    string
	gitURL             string
	gitRef             string
	gitPath            string
	gitInterval        string
	gitTimeout         string
	kubeConfigName     string
	kubeConfigKey      string
}

// orDefault returns s, or def when s is empty.
func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// parseParameters reads spec.parameters from the observed XR. It fails, as
// the generated KCL schema did, when a required field is missing or the Git
// source's url, interval or timeout have the wrong format.
func parseParameters(xr map[string]any) (*parameters, error) {
	var in gitopsv1alpha1.FluxSpecParameters
	if spec, ok := xr["spec"].(map[string]any); ok {
		if raw, ok := spec["parameters"]; ok && raw != nil {
			if err := convertViaJSON(&in, raw); err != nil {
				return nil, errors.Wrap(err, "cannot convert spec.parameters")
			}
		}
	}

	if in.ProviderConfigName == nil {
		return nil, errors.New("spec.parameters.providerConfigName is required")
	}
	if in.Source == nil {
		return nil, errors.New("spec.parameters.source is required")
	}
	if in.Source.Git == nil {
		return nil, errors.New("spec.parameters.source.git is required")
	}
	git := in.Source.Git
	if git.Ref == nil {
		return nil, errors.New("spec.parameters.source.git.ref is required")
	}
	if git.URL == nil {
		return nil, errors.New("spec.parameters.source.git.url is required")
	}
	if !urlPattern.MatchString(*git.URL) {
		return nil, errors.New(fmt.Sprintf("spec.parameters.source.git.url '%s' must match %s", *git.URL, urlPattern))
	}
	if git.Interval != nil && *git.Interval != "" && !intervalPattern.MatchString(*git.Interval) {
		return nil, errors.New(fmt.Sprintf("spec.parameters.source.git.interval '%s' must match %s", *git.Interval, intervalPattern))
	}
	if git.Timeout != nil && *git.Timeout != "" && !timeoutPattern.MatchString(*git.Timeout) {
		return nil, errors.New(fmt.Sprintf("spec.parameters.source.git.timeout '%s' must match %s", *git.Timeout, timeoutPattern))
	}

	p := &parameters{
		providerConfigName: *in.ProviderConfigName,
		fluxVersion:        defaultFluxVersion,
		fluxSyncVersion:    defaultFluxSyncVersion,
		gitURL:             *git.URL,
		gitPath:            defaultGitPath,
		gitInterval:        defaultGitInterval,
		gitTimeout:         defaultGitTimeout,
		kubeConfigKey:      defaultKubeConfigKey,
	}
	if in.ManagementPolicies != nil {
		for _, m := range *in.ManagementPolicies {
			p.managementPolicies = append(p.managementPolicies, string(m))
		}
	}
	if len(p.managementPolicies) == 0 {
		p.managementPolicies = []string{"*"}
	}
	if o := in.Operators; o != nil {
		if o.Flux != nil && o.Flux.Version != nil {
			p.fluxVersion = orDefault(*o.Flux.Version, defaultFluxVersion)
		}
		if o.FluxSync != nil && o.FluxSync.Version != nil {
			p.fluxSyncVersion = orDefault(*o.FluxSync.Version, defaultFluxSyncVersion)
		}
	}
	if git.Ref.Name != nil {
		p.gitRef = *git.Ref.Name
	}
	if git.Path != nil {
		p.gitPath = orDefault(*git.Path, defaultGitPath)
	}
	if git.Interval != nil {
		p.gitInterval = orDefault(*git.Interval, defaultGitInterval)
	}
	if git.Timeout != nil {
		p.gitTimeout = orDefault(*git.Timeout, defaultGitTimeout)
	}
	if k := in.KubeConfigSecretRef; k != nil {
		if k.Name != nil {
			p.kubeConfigName = *k.Name
		}
		if k.Key != nil {
			p.kubeConfigKey = orDefault(*k.Key, defaultKubeConfigKey)
		}
	}
	return p, nil
}
