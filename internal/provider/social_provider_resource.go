package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
	emailauthnv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/v1"
)

var (
	_ resource.ResourceWithConfigure        = (*socialProviderResource)(nil)
	_ resource.ResourceWithImportState      = (*socialProviderResource)(nil)
	_ resource.ResourceWithConfigValidators = (*socialProviderResource)(nil)

	socialProviderName = childPattern("socialProviders", idSegment)

	appleTypes     = map[string]attr.Type{"team_id": types.StringType, "key_id": types.StringType}
	microsoftTypes = map[string]attr.Type{"tenant": types.StringType}
	gitlabTypes    = map[string]attr.Type{"base_uri": types.StringType}
	oidcTypes      = map[string]attr.Type{"issuer": types.StringType, "scopes": types.SetType{ElemType: types.StringType}, "trust_unverified_email": types.BoolType}
)

type socialProviderResource struct {
	resourceBase
}

func newSocialProviderResource() resource.Resource {
	return &socialProviderResource{}
}

type socialProviderModel struct {
	ID           types.String      `tfsdk:"id"`
	Project      types.String      `tfsdk:"project"`
	Slug         types.String      `tfsdk:"slug"`
	Kind         types.String      `tfsdk:"kind"`
	DisplayName  types.String      `tfsdk:"display_name"`
	Enabled      types.Bool        `tfsdk:"enabled"`
	AllowSignUp  types.Bool        `tfsdk:"allow_sign_up"`
	ClientID     types.String      `tfsdk:"client_id"`
	ClientSecret types.String      `tfsdk:"client_secret"`
	Apple        types.Object      `tfsdk:"apple"`
	Microsoft    types.Object      `tfsdk:"microsoft"`
	Gitlab       types.Object      `tfsdk:"gitlab"`
	Oidc         types.Object      `tfsdk:"oidc"`
	ForceDelete  types.Bool        `tfsdk:"force_delete"`
	CallbackURI  types.String      `tfsdk:"callback_uri"`
	CreateTime   timetypes.RFC3339 `tfsdk:"create_time"`
	Etag         types.String      `tfsdk:"etag"`
}

func objectString(o types.Object, name string) string {
	if v, ok := o.Attributes()[name].(types.String); ok {
		return v.ValueString()
	}
	return ""
}

func objectBool(o types.Object, name string) bool {
	if v, ok := o.Attributes()[name].(types.Bool); ok {
		return v.ValueBool()
	}
	return false
}

func objectSet(o types.Object, name string) []string {
	if v, ok := o.Attributes()[name].(types.Set); ok {
		return setStrings(v)
	}
	return nil
}

func (m *socialProviderModel) fill(p *adminv1.SocialProvider) {
	m.ID = types.StringValue(p.GetName())
	m.Project = types.StringValue(projectOf(p.GetName()))
	m.Slug = types.StringValue(p.GetId())
	m.Kind = enumString(p.GetKind())
	m.DisplayName = types.StringValue(p.GetDisplayName())
	m.Enabled = types.BoolValue(p.GetEnabled())
	m.AllowSignUp = types.BoolValue(p.GetAllowSignUp())
	m.ClientID = types.StringValue(p.GetClientId())
	m.ClientSecret = keptHintedSecret(m.ClientSecret, p.GetClientSecretSet(), p.GetClientSecretHint())
	m.Apple = types.ObjectNull(appleTypes)
	m.Microsoft = types.ObjectNull(microsoftTypes)
	m.Gitlab = types.ObjectNull(gitlabTypes)
	m.Oidc = types.ObjectNull(oidcTypes)
	switch {
	case p.HasApple():
		m.Apple = types.ObjectValueMust(appleTypes, map[string]attr.Value{
			"team_id": types.StringValue(p.GetApple().GetTeamId()),
			"key_id":  types.StringValue(p.GetApple().GetKeyId()),
		})
	case p.HasMicrosoft():
		m.Microsoft = types.ObjectValueMust(microsoftTypes, map[string]attr.Value{"tenant": types.StringValue(p.GetMicrosoft().GetTenant())})
	case p.HasGitlab():
		m.Gitlab = types.ObjectValueMust(gitlabTypes, map[string]attr.Value{"base_uri": types.StringValue(p.GetGitlab().GetBaseUri())})
	case p.HasOidc():
		m.Oidc = types.ObjectValueMust(oidcTypes, map[string]attr.Value{
			"issuer":                 types.StringValue(p.GetOidc().GetIssuer()),
			"scopes":                 stringSet(p.GetOidc().GetScopes()),
			"trust_unverified_email": types.BoolValue(p.GetOidc().GetTrustUnverifiedEmail()),
		})
	}
	m.CallbackURI = types.StringValue(p.GetCallbackUri())
	m.CreateTime = timetypes.NewRFC3339TimeValue(p.GetCreateTime().AsTime())
	m.Etag = types.StringValue(p.GetEtag())
}

func (m socialProviderModel) message() *adminv1.SocialProvider {
	p := adminv1.SocialProvider_builder{
		Name:         proto.String(m.ID.ValueString()),
		Id:           proto.String(m.Slug.ValueString()),
		Kind:         enumOf[emailauthnv1.SocialProviderKind](m.Kind.ValueString()).Enum(),
		Enabled:      proto.Bool(m.Enabled.ValueBool()),
		AllowSignUp:  proto.Bool(m.AllowSignUp.ValueBool()),
		ClientId:     proto.String(m.ClientID.ValueString()),
		ClientSecret: proto.String(m.ClientSecret.ValueString()),
		Etag:         proto.String(m.Etag.ValueString()),
	}.Build()
	if known(m.DisplayName) {
		p.SetDisplayName(m.DisplayName.ValueString())
	}
	switch {
	case known(m.Apple):
		p.SetApple(adminv1.AppleSettings_builder{TeamId: proto.String(objectString(m.Apple, "team_id")), KeyId: proto.String(objectString(m.Apple, "key_id"))}.Build())
	case known(m.Microsoft):
		p.SetMicrosoft(adminv1.MicrosoftSettings_builder{Tenant: proto.String(objectString(m.Microsoft, "tenant"))}.Build())
	case known(m.Gitlab):
		p.SetGitlab(adminv1.GitlabSettings_builder{BaseUri: proto.String(objectString(m.Gitlab, "base_uri"))}.Build())
	case known(m.Oidc):
		p.SetOidc(adminv1.OidcSettings_builder{
			Issuer:               proto.String(objectString(m.Oidc, "issuer")),
			Scopes:               objectSet(m.Oidc, "scopes"),
			TrustUnverifiedEmail: proto.Bool(objectBool(m.Oidc, "trust_unverified_email")),
		}.Build())
	}
	return p
}

func settingsBlock(description string, computed bool, attributes map[string]schema.Attribute) schema.SingleNestedAttribute {
	block := schema.SingleNestedAttribute{
		Optional:            true,
		Computed:            computed,
		MarkdownDescription: description,
		Attributes:          attributes,
	}
	if computed {
		block.PlanModifiers = []planmodifier.Object{objectplanmodifier.UseStateForUnknown()}
	}
	return block
}

func (r *socialProviderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_social_provider"
}

func (r *socialProviderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A sign-in button for an outside account: Google, Apple, GitHub, Microsoft, GitLab, Discord, or any OpenID Connect issuer. The instance checks the settings, and for GitLab and OpenID Connect fetches the issuer's discovery document, when the provider is created or its connection changes.",
		Attributes: map[string]schema.Attribute{
			"id":      idAttribute("projects/{project}/socialProviders/{social_provider}"),
			"project": projectAttribute(),
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The provider's ID in the project and in its callback URL: `google`, `apple`, …, or a custom slug for OpenID Connect. 1 to 32 lowercase letters, digits, and hyphens, starting with a letter. Changing it replaces the provider.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.RegexMatches(slugFormat, "must be 1 to 32 lowercase letters, digits, and hyphens, starting with a letter")},
			},
			"kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "One of `" + joinValues(emailauthnv1.SocialProviderKind(0).Descriptor()) + "`. Changing it replaces the provider.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.OneOf(enumTexts(emailauthnv1.SocialProviderKind(0).Descriptor())...)},
			},
			"display_name": textSetting("The button's label, at most 100 characters. The instance defaults it to the provider's name.", trimmedValidator(), stringvalidator.UTF8LengthAtMost(100)),
			"enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Show the button. Turning off the project's only first factor is refused.",
			},
			"allow_sign_up": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Unknown accounts create users, while the sign-in policy allows sign-ups.",
			},
			"client_id": requiredString("The OAuth client ID; Apple's Services ID.", trimmedValidator()),
			"client_secret": schema.StringAttribute{
				Required:            true,
				Sensitive:           true,
				MarkdownDescription: "The OAuth client secret; Apple's `.p8` private key. Write-only at the instance: it is never read back, so Terraform keeps the value it sent and notices a change made outside by the instance's hint, its last four characters (an Apple key's before its PEM footer; none for a secret shorter than 12), and sends the configured value again. The instance refuses a change to `oidc.issuer` or `gitlab.base_uri` unless the secret comes with it, so Terraform sends it with any such change.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"apple": settingsBlock("Required for `apple`.", false, map[string]schema.Attribute{
				"team_id": requiredString("The 10-character team ID from Apple's developer account."),
				"key_id":  requiredString("The 10-character ID of the `.p8` key."),
			}),
			"microsoft": settingsBlock("For `microsoft`.", true, map[string]schema.Attribute{
				"tenant": plainSetting("`common` (work, school, and personal accounts), `organizations`, `consumers`, or a tenant ID or domain.", "common"),
			}),
			"gitlab": settingsBlock("For `gitlab`.", true, map[string]schema.Attribute{
				"base_uri": plainSetting("A self-managed GitLab's URL.", "https://gitlab.com"),
			}),
			"oidc": settingsBlock("Required for `oidc`.", false, map[string]schema.Attribute{
				"issuer": requiredString("The issuer, `https://…`; discovery is at `{issuer}/.well-known/openid-configuration`."),
				"scopes": schema.SetAttribute{
					ElementType:         types.StringType,
					Optional:            true,
					Computed:            true,
					Default:             setdefault.StaticValue(stringSet(nil)),
					MarkdownDescription: "Scopes beyond `openid email`, which are always asked for.",
					Validators:          []validator.Set{setvalidator.ValueStringsAre(stringvalidator.NoneOf("openid", "email"))},
				},
				"trust_unverified_email": schema.BoolAttribute{
					Optional:            true,
					Computed:            true,
					Default:             booldefault.StaticBool(false),
					MarkdownDescription: "Trust `email` without `email_verified: true`. Turn on only for an issuer that verifies every address.",
				},
			}),
			"force_delete": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Let destroying the provider delete the identities users linked through it. Without it, destroying a provider anyone has linked fails.",
			},
			"callback_uri": computedString("The redirect URI to register with the provider."),
			"create_time":  computedTime("When the provider was created."),
			"etag":         etagAttribute("provider"),
		},
	}
}

func (r *socialProviderResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{settingsFit{}}
}

type settingsFit struct{}

func (settingsFit) Description(context.Context) string {
	return "only the settings block of the provider's kind is set, and apple and oidc have theirs"
}

func (v settingsFit) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (settingsFit) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var kind types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("kind"), &kind)...)
	if !known(kind) {
		return
	}
	for _, block := range []string{"apple", "microsoft", "gitlab", "oidc"} {
		var value types.Object
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(block), &value)...)
		if block == kind.ValueString() {
			if value.IsNull() && (block == "apple" || block == "oidc") {
				resp.Diagnostics.AddAttributeError(path.Root(block), "Missing settings", "A "+block+" provider needs its "+block+" block.")
			}
			continue
		}
		if !value.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root(block), "Settings do not fit", block+" settings do not fit a "+kind.ValueString()+" provider.")
		}
	}
}

// changes returns the update_mask paths that turn prior into m. A changed OIDC issuer or GitLab URL
// sends the client secret with it, since the instance refuses to send a stored secret to an issuer
// it was not entered for.
func (m socialProviderModel) changes(prior socialProviderModel) []string {
	var c changes
	c.check(m.DisplayName, prior.DisplayName, "display_name")
	c.check(m.Enabled, prior.Enabled, "enabled")
	c.check(m.AllowSignUp, prior.AllowSignUp, "allow_sign_up")
	c.check(m.ClientID, prior.ClientID, "client_id")
	secret := c.check(m.ClientSecret, prior.ClientSecret, "client_secret")
	c.check(m.Apple, prior.Apple, "apple")
	c.check(m.Microsoft, prior.Microsoft, "microsoft")
	gitlab := c.check(m.Gitlab, prior.Gitlab, "gitlab")
	oidc := c.check(m.Oidc, prior.Oidc, "oidc")
	moved := (gitlab && objectString(m.Gitlab, "base_uri") != objectString(prior.Gitlab, "base_uri")) ||
		(oidc && objectString(m.Oidc, "issuer") != objectString(prior.Oidc, "issuer"))
	if moved && !secret && known(m.ClientSecret) {
		c.paths = append(c.paths, "client_secret")
	}
	return c.paths
}

func (r *socialProviderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan socialProviderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	provider := plan.message()
	provider.ClearName()
	provider.ClearEtag()
	created, err := client.Call(ctx, r.client.SocialProviders.CreateSocialProvider, adminv1.CreateSocialProviderRequest_builder{
		Parent:         proto.String(plan.Project.ValueString()),
		SocialProvider: provider,
		RequestId:      requestID(),
	}.Build())
	if err != nil {
		failed(&resp.Diagnostics, "Creating the social provider", err)
		return
	}
	state := plan
	state.fill(created.GetSocialProvider())
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *socialProviderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state socialProviderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := client.Call(ctx, r.client.SocialProviders.GetSocialProvider, adminv1.GetSocialProviderRequest_builder{Name: proto.String(state.ID.ValueString())}.Build())
	if client.IsNotFound(err) {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Reading the social provider", err)
		return
	}
	state.fill(got.GetSocialProvider())
	if state.ForceDelete.IsNull() {
		state.ForceDelete = types.BoolValue(false)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *socialProviderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state socialProviderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Etag = state.Etag
	if paths := plan.changes(state); len(paths) > 0 {
		updated, err := client.Call(ctx, r.client.SocialProviders.UpdateSocialProvider, adminv1.UpdateSocialProviderRequest_builder{
			SocialProvider: plan.message(),
			UpdateMask:     mask(paths),
		}.Build())
		if err != nil {
			failed(&resp.Diagnostics, "Updating the social provider", err)
			return
		}
		plan.fill(updated.GetSocialProvider())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *socialProviderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state socialProviderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.SocialProviders.DeleteSocialProvider, adminv1.DeleteSocialProviderRequest_builder{
		Name:  proto.String(state.ID.ValueString()),
		Force: proto.Bool(state.ForceDelete.ValueBool()),
		Etag:  proto.String(state.Etag.ValueString()),
	}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Deleting the social provider", err)
	}
}

func (r *socialProviderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, socialProviderName, "projects/{project}/socialProviders/{social_provider}", req, resp)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("force_delete"), false)...)
}
