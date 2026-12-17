package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bogolyandras/terraform-provider-kapu/internal/kapu"
)

var (
	_ resource.Resource                = &resourceResource{}
	_ resource.ResourceWithConfigure   = &resourceResource{}
	_ resource.ResourceWithImportState = &resourceResource{}
)

func NewResourceResource() resource.Resource { return &resourceResource{} }

type resourceResource struct{ api *kapu.Client }

type resourceModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Audience  types.String `tfsdk:"audience"`
	Scopes    types.Set    `tfsdk:"scopes"`
	Roles     types.Set    `tfsdk:"roles"`
	CreatedAt types.String `tfsdk:"created_at"`
}

type roleModel struct {
	Name   types.String `tfsdk:"name"`
	Scopes types.Set    `tfsdk:"scopes"`
}

func (r *resourceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource"
}

func (r *resourceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A protected resource (an API): its audience, the scopes it defines and the roles that grant them. " +
			"Scope names are unique across all resources. Clients list a resource's scopes to request tokens for it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:      true,
				Description:   "Resource ID, chosen by you. Changing it recreates the resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Display name. Defaults to the ID.",
			},
			"audience": schema.StringAttribute{
				Required:    true,
				Description: "Value of `aud` in access tokens for this resource, e.g. `https://billing.example.com`. Unique across resources.",
			},
			"scopes": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Scopes this resource defines, e.g. `billing:read`.",
			},
			"roles": schema.SetNestedAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Roles that bundle scopes. Users get scopes through roles assigned to them. Dropping a role removes it from its users.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{Required: true, Description: "Role name."},
						"scopes": schema.SetAttribute{
							Required:    true,
							ElementType: types.StringType,
							Description: "Scopes of this resource that the role grants.",
						},
					},
				},
			},
			"created_at": schema.StringAttribute{
				Computed:      true,
				Description:   "Creation time (RFC 3339, UTC).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *resourceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *resourceResource) apiFromPlan(ctx context.Context, m resourceModel, diags *diag.Diagnostics) kapu.Resource {
	in := kapu.Resource{
		Audience: m.Audience.ValueString(),
		Scopes:   setToSlice(ctx, m.Scopes, diags),
		Roles:    []kapu.Role{},
	}
	if !m.Name.IsNull() && !m.Name.IsUnknown() {
		in.Name = m.Name.ValueString()
	}
	if !m.Roles.IsNull() && !m.Roles.IsUnknown() {
		var roles []roleModel
		diags.Append(m.Roles.ElementsAs(ctx, &roles, false)...)
		for _, ro := range roles {
			in.Roles = append(in.Roles, kapu.Role{Name: ro.Name.ValueString(), Scopes: setToSlice(ctx, ro.Scopes, diags)})
		}
	}
	return in
}

func applyResource(m *resourceModel, o *kapu.Resource, diags *diag.Diagnostics) {
	m.ID = types.StringValue(o.ID)
	m.Name = types.StringValue(o.Name)
	m.Audience = types.StringValue(o.Audience)
	m.Scopes = sliceToSet(o.Scopes, diags)
	m.CreatedAt = types.StringValue(o.CreatedAt)
	roles := make([]attr.Value, 0, len(o.Roles))
	for _, ro := range o.Roles {
		obj, d := types.ObjectValue(roleAttrTypes, map[string]attr.Value{
			"name":   types.StringValue(ro.Name),
			"scopes": sliceToSet(ro.Scopes, diags),
		})
		diags.Append(d...)
		roles = append(roles, obj)
	}
	set, d := types.SetValue(types.ObjectType{AttrTypes: roleAttrTypes}, roles)
	diags.Append(d...)
	m.Roles = set
}

func (r *resourceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := plan.ID.ValueString()
	// PUT would silently replace an existing resource, so refuse to adopt one.
	if _, err := r.api.GetResource(ctx, id); err == nil {
		resp.Diagnostics.AddError("Resource already exists",
			"A resource with ID "+id+" already exists. Import it with `terraform import` or pick another ID.")
		return
	} else if !kapu.IsNotFound(err) {
		resp.Diagnostics.AddError("Error checking resource", err.Error())
		return
	}
	in := r.apiFromPlan(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.api.PutResource(ctx, id, in)
	if err != nil {
		resp.Diagnostics.AddError("Error creating resource", err.Error())
		return
	}
	applyResource(&plan, out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *resourceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.api.GetResource(ctx, state.ID.ValueString())
	if kapu.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading resource", err.Error())
		return
	}
	applyResource(&state, out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *resourceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := r.apiFromPlan(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.api.PutResource(ctx, plan.ID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Error updating resource", err.Error())
		return
	}
	applyResource(&plan, out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *resourceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.api.DeleteResource(ctx, state.ID.ValueString()); err != nil && !kapu.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting resource", err.Error())
	}
}

func (r *resourceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
