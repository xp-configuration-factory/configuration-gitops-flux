package main

import (
	"context"
	"encoding/json"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"github.com/crossplane/function-sdk-go/response"
)

// Function composes the Helm releases that install Flux and sync one Git
// source.
type Function struct {
	fnv1.UnimplementedFunctionRunnerServiceServer

	log logging.Logger
}

// RunFunction composes the flux2 and flux2-sync Helm releases of a Flux XR.
func (f *Function) RunFunction(_ context.Context, req *fnv1.RunFunctionRequest) (*fnv1.RunFunctionResponse, error) {
	f.log.Info("Running function", "tag", req.GetMeta().GetTag())
	rsp := response.To(req, response.DefaultTTL)

	oxr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get observed composite resource"))
		return rsp, nil
	}

	p, err := parseParameters(oxr.Resource.Object)
	if err != nil {
		response.Fatal(rsp, err)
		return rsp, nil
	}
	p.labels = oxr.Resource.GetLabels()

	desired, err := request.GetDesiredComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get desired composed resources"))
		return rsp, nil
	}

	observed, err := request.GetObservedComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get observed composed resources"))
		return rsp, nil
	}

	models := map[resource.Name]any{keyFlux: fluxRelease(p)}

	// sync-flux installs GitRepository and Kustomization objects, whose CRDs
	// come with release-flux: install it only once release-flux is Ready, and
	// keep it once it exists, so that a release-flux upgrade doesn't remove it.
	if _, ok := observed[keySync]; ok || isReady(observed, keyFlux) {
		models[keySync] = syncRelease(p)
	}

	// Deletion order: the Flux controllers must outlive the sync objects to
	// clear their finalizers, and the CRDs must exist for Helm to uninstall
	// them.
	if flux, ok := observed[keyFlux]; ok {
		if sync, ok := observed[keySync]; ok {
			models[keyUsage] = usage(p, flux.Resource.GetName(), sync.Resource.GetName())
		}
	}

	for name, model := range models {
		c := composed.New()
		if err := convertViaJSON(c, model); err != nil {
			response.Fatal(rsp, errors.Wrapf(err, "cannot convert %s", name))
			return rsp, nil
		}
		desired[name] = &resource.DesiredComposed{Resource: c}
	}

	if err := response.SetDesiredComposedResources(rsp, desired); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set desired composed resources"))
		return rsp, nil
	}
	return rsp, nil
}

// isReady returns whether the observed composed resource exists and is Ready.
func isReady(observed map[resource.Name]resource.ObservedComposed, name resource.Name) bool {
	o, ok := observed[name]
	return ok && o.Resource.GetCondition(xpv1.TypeReady).Status == "True"
}

// convertViaJSON converts between the generated models, which are not
// runtime.Objects, and the SDK's resource types.
func convertViaJSON(to, from any) error {
	bs, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(bs, to)
}
