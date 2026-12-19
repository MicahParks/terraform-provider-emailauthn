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
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
)

const (
	EnvEndpoint = "EMAILAUTHN_ENDPOINT"
	EnvToken    = "EMAILAUTHN_TOKEN"
)

var _ provider.Provider = (*emailauthnProvider)(nil)

type emailauthnProvider struct {
	version string
}

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Token    types.String `tfsdk:"token"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &emailauthnProvider{version: version}
	}
}

func (p *emailauthnProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "emailauthn"
	resp.Version = p.version
}

func (p *emailauthnProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an EmailAuthn instance's projects and their settings through its management API, `emailauthn.admin.v1`.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The instance's API base URL: its public URL followed by `/api`, such as `https://auth.example.com/api`. Defaults to the `" + EnvEndpoint + "` environment variable.",
			},
			"token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "A personal access token (`ea_pat_…`), which acts as its account with the account's roles, or the instance's bootstrap token (`ea_bt_…`), which acts as an instance admin. Defaults to the `" + EnvToken + "` environment variable.",
			},
		},
	}
}

func (p *emailauthnProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Endpoint.IsUnknown() || config.Token.IsUnknown() {
		resp.Diagnostics.AddError("Unknown provider configuration", "endpoint and token must be known when the provider is configured; set them from values known before apply.")
		return
	}
	endpoint := os.Getenv(EnvEndpoint)
	if !config.Endpoint.IsNull() {
		endpoint = config.Endpoint.ValueString()
	}
	token := os.Getenv(EnvToken)
	if !config.Token.IsNull() {
		token = config.Token.ValueString()
	}
	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing endpoint", "Set endpoint or "+EnvEndpoint+" to the instance's API base URL, such as https://auth.example.com/api.")
	}
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing token", "Set token or "+EnvToken+" to a personal access token or the bootstrap token.")
	}
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := client.New(endpoint, token, "terraform-provider-emailauthn/"+p.version)
	if err != nil {
		resp.Diagnostics.AddError("Invalid provider configuration", err.Error())
		return
	}
	tflog.Debug(ctx, "configured the EmailAuthn client", map[string]any{"endpoint": endpoint})
	data := &providerData{client: c, events: newEventCatalog(c)}
	resp.ResourceData = data
	resp.DataSourceData = data
}

func (p *emailauthnProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newProjectResource,
		newSignInPolicyResource,
		newApiKeyResource,
		newEmailProviderResource,
		newBrandingResource,
		newAbuseRulesResource,
		newWebhookEndpointResource,
		newSocialProviderResource,
		newGroupResource,
		newMemberResource,
		newInvitationResource,
		newOidcClientResource,
	}
}

func (p *emailauthnProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		newProjectDataSource,
		newProjectsDataSource,
	}
}
