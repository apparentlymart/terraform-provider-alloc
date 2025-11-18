package alloc

import (
	"fmt"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/json"
	"github.com/zclconf/go-cty/cty/msgpack"

	"github.com/apparentlymart/terraform-provider-alloc/internal/tfplugin6"
)

var allocType = cty.Object(map[string]cty.Type{
	"available": cty.Map(cty.DynamicPseudoType),
	"requests":  cty.Set(cty.String),
	"allocated": cty.Map(cty.DynamicPseudoType),
})

func allocValFromJSON(src []byte) (cty.Value, error) {
	return json.Unmarshal(src, allocType)
}

func allocValFromMsgpack(src []byte) (cty.Value, error) {
	return msgpack.Unmarshal(src, allocType)
}

func allocValFromProto(dv *tfplugin6.DynamicValue) (cty.Value, error) {
	switch {
	case len(dv.Json) != 0:
		return allocValFromJSON(dv.Json)
	case len(dv.Msgpack) != 0:
		return allocValFromMsgpack(dv.Msgpack)
	default:
		return cty.NilVal, fmt.Errorf("unsupported dynamic value serialization format")
	}
}

func allocValToMsgpack(obj cty.Value) ([]byte, error) {
	return msgpack.Marshal(obj, allocType)
}

func allocValToProto(obj cty.Value) (*tfplugin6.DynamicValue, error) {
	src, err := allocValToMsgpack(obj)
	if err != nil {
		return nil, err
	}
	return &tfplugin6.DynamicValue{
		Msgpack: src,
	}, nil
}

func trackingDataFromMsgpack(src []byte) (map[string]string, error) {
	if len(src) == 0 {
		return nil, nil
	}
	v, err := msgpack.Unmarshal(src, cty.Map(cty.String))
	if err != nil {
		return nil, err
	}
	if !v.IsWhollyKnown() {
		return nil, fmt.Errorf("unexpected unknown values")
	}
	ret := make(map[string]string, v.LengthInt())
	for kv, vv := range v.Elements() {
		ret[kv.AsString()] = vv.AsString()
	}
	return ret, nil
}

func trackingDataToMsgpack(data map[string]string) ([]byte, error) {
	elems := make(map[string]cty.Value, len(data))
	for k, v := range data {
		elems[k] = cty.StringVal(v)
	}
	var v cty.Value
	if len(elems) != 0 {
		v = cty.MapVal(elems)
	} else {
		v = cty.MapValEmpty(cty.String)
	}
	return msgpack.Marshal(v, cty.Map(cty.String))
}

func diagnosticForErr(summary, prefix string, err error) *tfplugin6.Diagnostic {
	return &tfplugin6.Diagnostic{
		Severity: tfplugin6.Diagnostic_ERROR,
		Summary:  summary,
		Detail:   fmt.Sprintf("%s: %s.", prefix, err),
	}
}

func diagnosticsForErr(summary, prefix string, err error) []*tfplugin6.Diagnostic {
	if err == nil {
		return nil
	}
	return []*tfplugin6.Diagnostic{
		diagnosticForErr(summary, prefix, err),
	}
}
