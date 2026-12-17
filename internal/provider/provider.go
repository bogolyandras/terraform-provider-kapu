// Package provider implements the Terraform provider for kapu-idp-go.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bogolyandras/terraform-provider-kapu/internal/kapu"
)

var _ provider.Provider = &kapuProvider{}

type kapuProvider struct {
	version string
}

// New returns a provider factory.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &kapuProvider{version: version} }
}

type providerModel struct {
	Issuer       types.String `tfsdk:"issuer"`
	AdminURL     types.String `tfsdk:"admin_url"`
	ClientID     types.String `tfsdk:"client_id"`
	ClientSecret types.String `tfsdk:"client_secret"`
}

func (p *kapuProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "kapu"
	resp.Version = p.version
}

func (p *kapuProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage OAuth clients and resources of a kapu-idp-go identity provider through its admin API. " +
			"The provider authenticates with the client_credentials grant, using a confidential client that has " +
			"the `admin:config` scope (create it once with `kapu-idp-go client add --id terraform --scope admin:config`).",
		Attributes: map[string]schema.Attribute{
			"issuer": schema.StringAttribute{
				Optional:    true,
				Description: "Base URL of the IdP (the `KAPU_ISSUER` of the server), e.g. `https://id.example.com`. Can also be set with the `KAPU_ISSUER` environment variable.",
			},
			"admin_url": schema.StringAttribute{
				Optional:    true,
				Description: "Base URL of the admin API, only needed when it is served on its own listener (`KAPU_ADMIN_ADDR`). Defaults to `issuer`. Can also be set with `KAPU_ADMIN_URL`.",
			},
			"client_id": schema.StringAttribute{
				Optional:    true,
				Description: "ID of the confidential client with the `admin:config` scope. Can also be set with `KAPU_CLIENT_ID`.",
			},
			"client_secret": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Secret of that client. Can also be set with `KAPU_CLIENT_SECRET`.",
			},
		},
	}
}

func valueOrEnv(v types.String, env string) string {
	if !v.IsNull() && !v.IsUnknown() {
		return v.ValueString()
	}
	return os.Getenv(env)
}

func (p *kapuProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for name, v := range map[string]types.String{"issuer": cfg.Issuer, "admin_url": cfg.AdminURL, "client_id": cfg.ClientID, "client_secret": cfg.ClientSecret} {
		if v.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Unknown value",
				"The provider cannot be configured with a value that is only known after apply.")
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	issuer := valueOrEnv(cfg.Issuer, "KAPU_ISSUER")
	adminURL := valueOrEnv(cfg.AdminURL, "KAPU_ADMIN_URL")
	clientID := valueOrEnv(cfg.ClientID, "KAPU_CLIENT_ID")
	secret := valueOrEnv(cfg.ClientSecret, "KAPU_CLIENT_SECRET")

	if issuer == "" {
		resp.Diagnostics.AddAttributeError(path.Root("issuer"), "Missing issuer", "Set `issuer` or the KAPU_ISSUER environment variable.")
	}
	if clientID == "" {
		resp.Diagnostics.AddAttributeError(path.Root("client_id"), "Missing client_id", "Set `client_id` or the KAPU_CLIENT_ID environment variable.")
	}
	if secret == "" {
		resp.Diagnostics.AddAttributeError(path.Root("client_secret"), "Missing client_secret", "Set `client_secret` or the KAPU_CLIENT_SECRET environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	c := kapu.New(issuer, adminURL, clientID, secret, nil)
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *kapuProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{NewClientResource, NewResourceResource}
}

func (p *kapuProvider) DataSources(context.Context) []func() datasource.DataSource {
	return nil
}
