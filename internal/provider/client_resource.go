package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bogolyandras/terraform-provider-kapu/internal/kapu"
)

var (
	_ resource.Resource                = &clientResource{}
	_ resource.ResourceWithConfigure   = &clientResource{}
	_ resource.ResourceWithImportState = &clientResource{}
)

func NewClientResource() resource.Resource { return &clientResource{} }

type clientResource struct{ api *kapu.Client }

type clientModel struct {
	ID                     types.String `tfsdk:"id"`
	Name                   types.String `tfsdk:"name"`
	Confidential           types.Bool   `tfsdk:"confidential"`
	Scopes                 types.Set    `tfsdk:"scopes"`
	GrantTypes             types.Set    `tfsdk:"grant_types"`
	RedirectURIs           types.Set    `tfsdk:"redirect_uris"`
	PostLogoutRedirectURIs types.Set    `tfsdk:"post_logout_redirect_uris"`
	ClientSecret           types.String `tfsdk:"client_secret"`
	CreatedAt              types.String `tfsdk:"created_at"`
}

func (r *clientResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_client"
}

func (r *clientResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	emptySet := setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{}))
	resp.Schema = schema.Schema{
		Description: "An OAuth/OIDC client. The `admin:config` scope cannot be granted through the API; " +
			"the client used by this provider is created with the CLI and is not managed here.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:      true,
				Description:   "Client ID, chosen by you. Changing it recreates the client.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Display name. Defaults to the ID.",
			},
			"confidential": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(true),
				Description:   "Whether the client has a secret (`true`, the default) or is a public PKCE-only client. Cannot change; changing it recreates the client.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"scopes": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Scopes the client may request, e.g. `openid`, `profile`, `email`, `offline_access` or resource scopes like `billing:read`.",
			},
			"grant_types": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "Allowed grants (`authorization_code`, `refresh_token`, `client_credentials`). Derived from the scopes by the server when omitted.",
			},
			"redirect_uris": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default:     emptySet,
				Description: "Allowed redirect URIs (https, or http for localhost; matched exactly).",
			},
			"post_logout_redirect_uris": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default:     emptySet,
				Description: "URIs `/end_session` may redirect to after logout.",
			},
			"client_secret": schema.StringAttribute{
				Computed:      true,
				Sensitive:     true,
				Description:   "Generated secret of a confidential client. The server returns it only once, at creation, so it is empty for imported clients.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Computed:      true,
				Description:   "Creation time (RFC 3339, UTC).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *clientResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *clientResource) apiFromPlan(ctx context.Context, m clientModel, resp *diag.Diagnostics) kapu.OAuthClient {
	in := kapu.OAuthClient{
		Confidential:           m.Confidential.ValueBool(),
		Scopes:                 setToSlice(ctx, m.Scopes, resp),
		RedirectURIs:           setToSlice(ctx, m.RedirectURIs, resp),
		PostLogoutRedirectURIs: setToSlice(ctx, m.PostLogoutRedirectURIs, resp),
	}
	if !m.Name.IsNull() && !m.Name.IsUnknown() {
		in.Name = m.Name.ValueString()
	}
	if !m.GrantTypes.IsNull() && !m.GrantTypes.IsUnknown() {
		in.GrantTypes = setToSlice(ctx, m.GrantTypes, resp)
	}
	return in
}

// applyAPI copies server values into the model. The secret is kept as is unless the server sent one.
func applyClient(m *clientModel, c *kapu.OAuthClient, diags *diag.Diagnostics) {
	m.ID = types.StringValue(c.ID)
	m.Name = types.StringValue(c.Name)
	m.Confidential = types.BoolValue(c.Confidential)
	m.Scopes = sliceToSet(c.Scopes, diags)
	m.GrantTypes = sliceToSet(c.GrantTypes, diags)
	m.RedirectURIs = sliceToSet(c.RedirectURIs, diags)
	m.PostLogoutRedirectURIs = sliceToSet(c.PostLogoutRedirectURIs, diags)
	m.CreatedAt = types.StringValue(c.CreatedAt)
	if c.ClientSecret != "" {
		m.ClientSecret = types.StringValue(c.ClientSecret)
	}
}

func (r *clientResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan clientModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := plan.ID.ValueString()
	// PUT would silently replace an existing client, so refuse to adopt one.
	if _, err := r.api.GetClient(ctx, id); err == nil {
		resp.Diagnostics.AddError("Client already exists",
			"A client with ID "+id+" already exists. Import it with `terraform import` or pick another ID.")
		return
	} else if !kapu.IsNotFound(err) {
		resp.Diagnostics.AddError("Error checking client", err.Error())
		return
	}
	out, _, err := r.api.PutClient(ctx, id, r.apiFromPlan(ctx, plan, &resp.Diagnostics))
	if resp.Diagnostics.HasError() {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error creating client", err.Error())
		return
	}
	plan.ClientSecret = types.StringValue(out.ClientSecret) // empty for public clients
	applyClient(&plan, out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *clientResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state clientModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.api.GetClient(ctx, state.ID.ValueString())
	if kapu.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading client", err.Error())
		return
	}
	if state.ClientSecret.IsNull() { // after import
		state.ClientSecret = types.StringValue("")
	}
	applyClient(&state, out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *clientResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan clientModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, _, err := r.api.PutClient(ctx, plan.ID.ValueString(), r.apiFromPlan(ctx, plan, &resp.Diagnostics))
	if resp.Diagnostics.HasError() {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error updating client", err.Error())
		return
	}
	applyClient(&plan, out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *clientResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state clientModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.api.DeleteClient(ctx, state.ID.ValueString()); err != nil && !kapu.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting client", err.Error())
	}
}

func (r *clientResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
