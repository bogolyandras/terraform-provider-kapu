package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bogolyandras/terraform-provider-kapu/internal/kapu"
)

// setToSlice converts a string set to a non-nil, sorted slice (the API rejects null lists).
func setToSlice(ctx context.Context, s types.Set, diags *diag.Diagnostics) []string {
	out := []string{}
	if s.IsNull() || s.IsUnknown() {
		return out
	}
	diags.Append(s.ElementsAs(ctx, &out, false)...)
	sort.Strings(out)
	return out
}

// sliceToSet converts a slice to a string set, never null.
func sliceToSet(in []string, diags *diag.Diagnostics) types.Set {
	if in == nil {
		in = []string{}
	}
	s, d := types.SetValueFrom(context.Background(), types.StringType, in)
	diags.Append(d...)
	return s
}

func clientFrom(data any, diags *diag.Diagnostics) *kapu.Client {
	if data == nil {
		return nil
	}
	c, ok := data.(*kapu.Client)
	if !ok {
		diags.AddError("Unexpected provider data", "Expected *kapu.Client.")
		return nil
	}
	return c
}

var roleAttrTypes = map[string]attr.Type{
	"name":   types.StringType,
	"scopes": types.SetType{ElemType: types.StringType},
	"groups": types.SetType{ElemType: types.StringType},
}
