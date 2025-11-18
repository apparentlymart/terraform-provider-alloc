package alloc

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"maps"
	"slices"

	"github.com/zclconf/go-cty/cty"

	"github.com/apparentlymart/terraform-provider-alloc/internal/tfplugin6"
)

type Provider struct {
	tfplugin6.UnimplementedProviderServer

	logger          *log.Logger
	deferralAllowed bool
}

var _ tfplugin6.ProviderServer = (*Provider)(nil)

func NewProvider(logger *log.Logger) *Provider {
	return &Provider{
		logger:          logger,
		deferralAllowed: false, // might be set in ConfigureProvider
	}
}

// PlanResourceChange implements tfplugin6.ProviderServer.
func (p *Provider) PlanResourceChange(ctx context.Context, req *tfplugin6.PlanResourceChange_Request) (*tfplugin6.PlanResourceChange_Response, error) {
	configObj, err := allocValFromProto(req.Config)
	if err != nil {
		return &tfplugin6.PlanResourceChange_Response{
			Diagnostics: diagnosticsForErr(
				"Failed to decode configuration value",
				"Configuration value is invalid", err,
			),
		}, nil
	}
	availableVal := configObj.GetAttr("available")
	requestsVal := configObj.GetAttr("requests")
	if !availableVal.IsKnown() {
		if !p.deferralAllowed {
			return &tfplugin6.PlanResourceChange_Response{
				Diagnostics: []*tfplugin6.Diagnostic{
					{
						Severity: tfplugin6.Diagnostic_ERROR,
						Summary:  "Not enough information to plan",
						Detail:   "The keys of \"available\" must use only values known during the planning phase.",
						Attribute: &tfplugin6.AttributePath{
							Steps: []*tfplugin6.AttributePath_Step{
								{
									Selector: &tfplugin6.AttributePath_Step_AttributeName{
										AttributeName: "available",
									},
								},
							},
						},
					},
				},
			}, nil
		}
		return &tfplugin6.PlanResourceChange_Response{
			PlannedState: req.ProposedNewState,
			Deferred: &tfplugin6.Deferred{
				Reason: tfplugin6.Deferred_RESOURCE_CONFIG_UNKNOWN,
			},
		}, nil
	}
	if !requestsVal.IsWhollyKnown() {
		if !p.deferralAllowed {
			return &tfplugin6.PlanResourceChange_Response{
				Diagnostics: []*tfplugin6.Diagnostic{
					{
						Severity: tfplugin6.Diagnostic_ERROR,
						Summary:  "Not enough information to plan",
						Detail:   "All elements of \"requests\" must be values known during the planning phase.",
						Attribute: &tfplugin6.AttributePath{
							Steps: []*tfplugin6.AttributePath_Step{
								{
									Selector: &tfplugin6.AttributePath_Step_AttributeName{
										AttributeName: "requests",
									},
								},
							},
						},
					},
				},
			}, nil
		}
		return &tfplugin6.PlanResourceChange_Response{
			PlannedState: req.ProposedNewState,
			Deferred: &tfplugin6.Deferred{
				Reason: tfplugin6.Deferred_RESOURCE_CONFIG_UNKNOWN,
			},
		}, nil
	}
	if cond := requestsVal.Length().GreaterThan(availableVal.Length()); !cond.IsKnown() || cond.True() {
		return &tfplugin6.PlanResourceChange_Response{
			Diagnostics: []*tfplugin6.Diagnostic{
				{
					Severity: tfplugin6.Diagnostic_ERROR,
					Summary:  "Too many requests",
					Detail:   "There must be at least as many elements in \"available\" as there are in \"requests\".",
					Attribute: &tfplugin6.AttributePath{
						Steps: []*tfplugin6.AttributePath_Step{
							{
								Selector: &tfplugin6.AttributePath_Step_AttributeName{
									AttributeName: "available",
								},
							},
						},
					},
				},
			},
		}, nil
	}

	requestKeys := make(map[string]struct{}, requestsVal.LengthInt())
	for _, rkv := range requestsVal.Elements() {
		requestKeys[rkv.AsString()] = struct{}{}
	}

	// We track the actual allocations in the "private" part of our state object
	// because we want to track by the keys of "available" instead of by their
	// values, even though the values are what we report in the "allocated"
	// attribute. This means that the values in "available" can change without
	// destroying their existing allocations as long as the keys stay
	// consistent.
	priorAllocs, err := trackingDataFromMsgpack(req.PriorPrivate)
	if err != nil {
		return &tfplugin6.PlanResourceChange_Response{
			Diagnostics: diagnosticsForErr("Invalid allocation data in prior state", "Failed to deserialize allocation data from prior state", err),
		}, nil
	}
	allValues := make(map[string]cty.Value, availableVal.LengthInt())
	for kv, vv := range availableVal.Elements() {
		allValues[kv.AsString()] = vv
	}
	unallocatedValues := make(map[string]cty.Value, availableVal.LengthInt())
	maps.Copy(unallocatedValues, allValues)
	vacatedValues := make(map[string]cty.Value)

	plannedAllocs := make(map[string]string, len(priorAllocs))
	plannedVals := make(map[string]cty.Value, requestsVal.LengthInt())
	// First we'll preserve any allocations whose request and value keys
	// are still valid in the current configuration.
	for rk, vk := range priorAllocs {
		delete(unallocatedValues, vk)
		if _, ok := requestKeys[rk]; !ok {
			if v, ok := allValues[vk]; ok {
				vacatedValues[vk] = v
			}
			continue // this allocation is no longer requested
		}
		if _, ok := allValues[vk]; ok {
			plannedAllocs[rk] = vk
			plannedVals[rk] = allValues[vk]
		}
	}

	for _, rkv := range requestsVal.Elements() {
		rk := rkv.AsString()
		if _, ok := plannedAllocs[rk]; ok {
			// This one retains its previous allocation.
			continue
		}
		if allocKey, allocVal, ok := takeOneFromMap(unallocatedValues); ok {
			plannedAllocs[rk] = allocKey
			plannedVals[rk] = allocVal
		} else if allocKey, allocVal, ok := takeOneFromMap(vacatedValues); ok {
			// Although we prefer to use values that were completely unused
			// in the prior state, if we don't have enough then we'll use
			// values that previously belonged to no-longer-present requests
			// as a fallback, at the risk of causing collisions where the
			// same object is being both released and claimed in the same round.
			plannedAllocs[rk] = allocKey
			plannedVals[rk] = allocVal
		} else {
			// Should not be possible to get here because there should always
			// be at least as many available values as there are requests.
			return &tfplugin6.PlanResourceChange_Response{
				Diagnostics: diagnosticsForErr("Insufficient values to allocate", "Allocation failure", fmt.Errorf("no values left when allocating value for request %q", rk)),
			}, nil
		}
	}

	var allocatedVal cty.Value
	if len(plannedVals) != 0 {
		allocatedVal = cty.MapVal(plannedVals)
	} else {
		allocatedVal = cty.MapValEmpty(availableVal.Type().ElementType())
	}
	plannedValProto, err := allocValToProto(cty.ObjectVal(map[string]cty.Value{
		"available": availableVal,
		"requests":  requestsVal,
		"allocated": allocatedVal,
	}))
	if err != nil {
		return &tfplugin6.PlanResourceChange_Response{
			Diagnostics: diagnosticsForErr("Cannot serialize result", "Failed to produce PlanResourceChange response value", err),
		}, nil
	}
	plannedPrivate, err := trackingDataToMsgpack(plannedAllocs)
	if err != nil {
		return &tfplugin6.PlanResourceChange_Response{
			Diagnostics: diagnosticsForErr("Cannot serialize result", "Failed to produce PlanResourceChange tracking data", err),
		}, nil
	}
	return &tfplugin6.PlanResourceChange_Response{
		PlannedState:   plannedValProto,
		PlannedPrivate: plannedPrivate,
	}, nil
}

// ApplyResourceChange implements tfplugin6.ProviderServer.
func (p *Provider) ApplyResourceChange(ctx context.Context, req *tfplugin6.ApplyResourceChange_Request) (*tfplugin6.ApplyResourceChange_Response, error) {
	// We do all the work during PlanResourceChange since there isn't actually
	// any remote system behind this provider, so we can just copy the values
	// directly from the plan into the new state.
	//
	// (This is okay to do because OpenTofu/Terraform always produce a
	// "final plan" during the apply phase where all of the given configuration
	// values are wholly known, and so by the time we get here everything in
	// the plan should also be wholly known because we copied values verbatim
	// from the configuration into the plan.)
	return &tfplugin6.ApplyResourceChange_Response{
		NewState: req.PlannedState,
		Private:  req.PlannedPrivate,
	}, nil
}

// ConfigureProvider implements tfplugin6.ProviderServer.
func (p *Provider) ConfigureProvider(ctx context.Context, req *tfplugin6.ConfigureProvider_Request) (*tfplugin6.ConfigureProvider_Response, error) {
	if req.ClientCapabilities != nil && req.ClientCapabilities.DeferralAllowed {
		p.deferralAllowed = true
	}
	return &tfplugin6.ConfigureProvider_Response{}, nil
}

// GetFunctions implements tfplugin6.ProviderServer.
func (p *Provider) GetFunctions(context.Context, *tfplugin6.GetFunctions_Request) (*tfplugin6.GetFunctions_Response, error) {
	return &tfplugin6.GetFunctions_Response{}, nil
}

// GetMetadata implements tfplugin6.ProviderServer.
func (p *Provider) GetMetadata(context.Context, *tfplugin6.GetMetadata_Request) (*tfplugin6.GetMetadata_Response, error) {
	return &tfplugin6.GetMetadata_Response{
		ServerCapabilities: &tfplugin6.ServerCapabilities{},
	}, nil
}

// GetProviderSchema implements tfplugin6.ProviderServer.
func (p *Provider) GetProviderSchema(context.Context, *tfplugin6.GetProviderSchema_Request) (*tfplugin6.GetProviderSchema_Response, error) {
	return &tfplugin6.GetProviderSchema_Response{
		Provider: &tfplugin6.Schema{
			Block: &tfplugin6.Schema_Block{},
		},
		ResourceSchemas: map[string]*tfplugin6.Schema{
			"alloc": {
				Block: &tfplugin6.Schema_Block{
					Attributes: []*tfplugin6.Schema_Attribute{
						{
							Name:     "available",
							Type:     []byte(`["map","dynamic"]`),
							Required: true,
						},
						{
							Name:     "requests",
							Type:     []byte(`["set","string"]`),
							Required: true,
						},
						{
							Name:     "allocated",
							Type:     []byte(`["map","dynamic"]`),
							Computed: true,
						},
					},
				},
			},
		},
	}, nil
}

// ReadResource implements tfplugin6.ProviderServer.
func (p *Provider) ReadResource(ctx context.Context, req *tfplugin6.ReadResource_Request) (*tfplugin6.ReadResource_Response, error) {
	return &tfplugin6.ReadResource_Response{
		NewState: req.CurrentState,
		Private:  req.Private,
	}, nil
}

// StopProvider implements tfplugin6.ProviderServer.
func (p *Provider) StopProvider(context.Context, *tfplugin6.StopProvider_Request) (*tfplugin6.StopProvider_Response, error) {
	return &tfplugin6.StopProvider_Response{}, nil
}

// UpgradeResourceState implements tfplugin6.ProviderServer.
func (p *Provider) UpgradeResourceState(ctx context.Context, req *tfplugin6.UpgradeResourceState_Request) (*tfplugin6.UpgradeResourceState_Response, error) {
	obj, err := allocValFromJSON(req.RawState.Json)
	if err != nil {
		return &tfplugin6.UpgradeResourceState_Response{
			Diagnostics: diagnosticsForErr(
				"Failed to upgrade previous run state",
				"Previous run state is invalid", err,
			),
		}, nil
	}
	ret, err := allocValToProto(obj)
	if err != nil {
		return &tfplugin6.UpgradeResourceState_Response{
			Diagnostics: diagnosticsForErr(
				"Failed reserialize previous run state",
				"Previous run state is invalid", err,
			),
		}, nil
	}
	return &tfplugin6.UpgradeResourceState_Response{
		UpgradedState: ret,
	}, nil
}

// ValidateProviderConfig implements tfplugin6.ProviderServer.
func (p *Provider) ValidateProviderConfig(context.Context, *tfplugin6.ValidateProviderConfig_Request) (*tfplugin6.ValidateProviderConfig_Response, error) {
	return &tfplugin6.ValidateProviderConfig_Response{}, nil
}

// ValidateResourceConfig implements tfplugin6.ProviderServer.
func (p *Provider) ValidateResourceConfig(context.Context, *tfplugin6.ValidateResourceConfig_Request) (*tfplugin6.ValidateResourceConfig_Response, error) {
	return &tfplugin6.ValidateResourceConfig_Response{}, nil
}

func takeOneFromMap[K cmp.Ordered, V any](m map[K]V) (K, V, bool) {
	var chosenK K
	var chosenV V
	if len(m) == 0 {
		return chosenK, chosenV, false
	}
	keys := slices.Collect(maps.Keys(m))
	slices.Sort(keys)
	chosenK = keys[0]
	chosenV = m[chosenK]
	delete(m, chosenK)
	return chosenK, chosenV, true
}
