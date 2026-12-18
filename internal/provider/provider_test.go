package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bogolyandras/terraform-provider-kapu/internal/kapu"
)

func TestSchemasAreValid(t *testing.T) {
	ctx := context.Background()
	p := New("test")()

	var ps provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &ps)
	if diags := ps.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("provider schema: %v", diags)
	}
	for _, f := range p.Resources(ctx) {
		r := f()
		var rs resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &rs)
		if diags := rs.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Fatalf("resource schema: %v", diags)
		}
	}
}

func strSet(vals ...string) types.Set {
	elems := make([]attr.Value, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

func roleObj(name string, scopes, groups types.Set) attr.Value {
	return types.ObjectValueMust(roleAttrTypes, map[string]attr.Value{
		"name": types.StringValue(name), "scopes": scopes, "groups": groups,
	})
}

func TestRoleGroupValidation(t *testing.T) {
	ctx := context.Background()
	roleType := types.ObjectType{AttrTypes: roleAttrTypes}
	roles := func(vals ...attr.Value) types.Set { return types.SetValueMust(roleType, vals) }
	nullGroups := types.SetNull(types.StringType)

	tests := []struct {
		name    string
		groups  types.Set
		roles   types.Set
		wantErr int
	}{
		{"valid", strSet("admin", "user"), roles(roleObj("a", strSet("s"), strSet("admin", "user"))), 0},
		{"role without groups", strSet("admin"), roles(roleObj("a", strSet("s"), nullGroups)), 0},
		{"missing group", strSet("user"), roles(roleObj("a", strSet("s"), strSet("admin", "user"))), 1},
		{"no groups defined", types.SetNull(types.StringType), roles(roleObj("a", strSet("s"), strSet("admin"))), 1},
		{"unknown groups", types.SetUnknown(types.StringType), roles(roleObj("a", strSet("s"), strSet("admin"))), 0},
		{"unknown roles", strSet("admin"), types.SetUnknown(roleType), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var diags diag.Diagnostics
			got := roleGroupErrors(ctx, resourceModel{Groups: tc.groups, Roles: tc.roles}, &diags)
			if diags.HasError() {
				t.Fatal(diags)
			}
			if len(got) != tc.wantErr {
				t.Fatalf("want %d errors, got %v", tc.wantErr, got)
			}
		})
	}
}

func TestApplyAndSendGroups(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	roleType := types.ObjectType{AttrTypes: roleAttrTypes}

	// Server response from an old server: no groups at all.
	m := resourceModel{Roles: types.SetNull(roleType)}
	applyResource(ctx, &m, &kapu.Resource{ID: "r", Roles: []kapu.Role{{Name: "a", Scopes: []string{"s"}}}}, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if m.Groups.IsNull() || len(m.Groups.Elements()) != 0 {
		t.Fatalf("groups should be an empty set, got %v", m.Groups)
	}
	var rs []roleModel
	m.Roles.ElementsAs(ctx, &rs, false)
	if !rs[0].Groups.IsNull() {
		t.Fatalf("role groups should stay null when not configured, got %v", rs[0].Groups)
	}

	// An explicit empty set in the plan is preserved.
	m = resourceModel{Roles: types.SetValueMust(roleType, []attr.Value{roleObj("a", strSet("s"), strSet())})}
	applyResource(ctx, &m, &kapu.Resource{ID: "r", Roles: []kapu.Role{{Name: "a", Scopes: []string{"s"}}}}, &diags)
	rs = nil
	m.Roles.ElementsAs(ctx, &rs, false)
	if rs[0].Groups.IsNull() {
		t.Fatal("explicit empty role groups should stay an empty set")
	}

	// Groups come back from the server and are sent on the way out, even when empty.
	m = resourceModel{Groups: strSet("admin"), Roles: types.SetValueMust(roleType, []attr.Value{roleObj("a", strSet("s"), types.SetNull(types.StringType))})}
	in := (&resourceResource{}).apiFromPlan(ctx, m, &diags)
	if len(in.Groups) != 1 || in.Roles[0].Groups == nil || len(in.Roles[0].Groups) != 0 {
		t.Fatalf("unexpected request: %+v", in)
	}
}
