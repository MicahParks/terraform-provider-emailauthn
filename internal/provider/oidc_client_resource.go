package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

var (
	_ resource.ResourceWithConfigure        = (*oidcClientResource)(nil)
	_ resource.ResourceWithImportState      = (*oidcClientResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*oidcClientResource)(nil)
	_ resource.ResourceWithConfigValidators = (*oidcClientResource)(nil)

	oidcClientName = childPattern("oidcClients", idSegment)
	oidcClientLogo = []logo{{path: "logo_path", sha256: "logo_sha256"}}

	secretTypes = map[string]attr.Type{
		"name":          types.StringType,
		"hint":          types.StringType,
		"create_time":   timetypes.RFC3339Type{},
		"last_use_time": timetypes.RFC3339Type{},
	}
)

type oidcClientResource struct {
	resourceBase
}

func newOidcClientResource() resource.Resource {
	return &oidcClientResource{}
}

type oidcClientModel struct {
	ID                     types.String      `tfsdk:"id"`
	Project                types.String      `tfsdk:"project"`
	DisplayName            types.String      `tfsdk:"display_name"`
	Kind                   types.String      `tfsdk:"kind"`
	RedirectURIs           types.List        `tfsdk:"redirect_uris"`
	PostLogoutRedirectURIs types.List        `tfsdk:"post_logout_redirect_uris"`
	AllowedGroups          types.Set         `tfsdk:"allowed_groups"`
	AlwaysReauthenticate   types.Bool        `tfsdk:"always_reauthenticate"`
	IntrospectionAllowed   types.Bool        `tfsdk:"introspection_allowed"`
	SecretVersion          types.Int64       `tfsdk:"secret_version"`
	ClientID               types.String      `tfsdk:"client_id"`
	ClientSecret           types.String      `tfsdk:"client_secret"`
	ClientSecretName       types.String      `tfsdk:"client_secret_name"`
	Secrets                types.List        `tfsdk:"secrets"`
	LogoPath               types.String      `tfsdk:"logo_path"`
	LogoURI                types.String      `tfsdk:"logo_uri"`
	LogoSHA256             types.String      `tfsdk:"logo_sha256"`
	CreateTime             timetypes.RFC3339 `tfsdk:"create_time"`
	Etag                   types.String      `tfsdk:"etag"`
}

func (m *oidcClientModel) fill(c *adminv1.OidcClient) {
	m.ID = types.StringValue(c.GetName())
	m.Project = types.StringValue(projectOf(c.GetName()))
	m.DisplayName = types.StringValue(c.GetDisplayName())
	m.Kind = enumString(c.GetKind())
	m.RedirectURIs = stringList(c.GetRedirectUris())
	m.PostLogoutRedirectURIs = stringList(c.GetPostLogoutRedirectUris())
	m.AllowedGroups = stringSet(c.GetAllowedGroups())
	m.AlwaysReauthenticate = types.BoolValue(c.GetAlwaysReauthenticate())
	m.IntrospectionAllowed = types.BoolValue(c.GetIntrospectionAllowed())
	m.ClientID = types.StringValue(c.GetClientId())
	m.LogoURI = types.StringValue(c.GetLogoUri())
	m.LogoSHA256 = types.StringValue(c.GetLogoSha256())
	m.CreateTime = timetypes.NewRFC3339TimeValue(c.GetCreateTime().AsTime())
	m.Etag = types.StringValue(c.GetEtag())
	secrets := make([]attr.Value, 0, len(c.GetSecrets()))
	held := false
	for _, s := range c.GetSecrets() {
		lastUse := timetypes.NewRFC3339Null()
		if s.HasLastUseTime() {
			lastUse = timetypes.NewRFC3339TimeValue(s.GetLastUseTime().AsTime())
		}
		secrets = append(secrets, types.ObjectValueMust(secretTypes, map[string]attr.Value{
			"name":          types.StringValue(s.GetName()),
			"hint":          types.StringValue(s.GetHint()),
			"create_time":   timetypes.NewRFC3339TimeValue(s.GetCreateTime().AsTime()),
			"last_use_time": lastUse,
		}))
		held = held || s.GetName() == m.ClientSecretName.ValueString()
	}
	m.Secrets = types.ListValueMust(types.ObjectType{AttrTypes: secretTypes}, secrets)
	if !held {
		m.ClientSecret = types.StringNull()
		m.ClientSecretName = types.StringNull()
	}
}

func (m *oidcClientModel) hold(s *adminv1.OidcClientSecret) {
	if s.GetSecret() != "" {
		m.ClientSecret = types.StringValue(s.GetSecret())
		m.ClientSecretName = types.StringValue(s.GetName())
	}
}

func (m oidcClientModel) message() *adminv1.OidcClient {
	return adminv1.OidcClient_builder{
		Name:                   proto.String(m.ID.ValueString()),
		DisplayName:            proto.String(m.DisplayName.ValueString()),
		Kind:                   enumOf[adminv1.OidcClientKind](m.Kind.ValueString()).Enum(),
		RedirectUris:           listStrings(m.RedirectURIs),
		PostLogoutRedirectUris: listStrings(m.PostLogoutRedirectURIs),
		AllowedGroups:          setStrings(m.AllowedGroups),
		AlwaysReauthenticate:   proto.Bool(m.AlwaysReauthenticate.ValueBool()),
		IntrospectionAllowed:   proto.Bool(m.IntrospectionAllowed.ValueBool()),
		Etag:                   proto.String(m.Etag.ValueString()),
	}.Build()
}

func uriList(description string) schema.ListAttribute {
	return schema.ListAttribute{
		ElementType:         types.StringType,
		Optional:            true,
		Computed:            true,
		Default:             listdefault.StaticValue(stringList(nil)),
		MarkdownDescription: description + " At most 50, each matched exactly.",
		Validators:          []validator.List{listvalidator.UniqueValues(), listvalidator.SizeAtMost(50), listvalidator.ValueStringsAre(trimmedValidator())},
	}
}

func (r *oidcClientResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oidc_client"
}

func (r *oidcClientResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An application that signs users in through the project's OpenID Connect provider and hosted sign-in page. A confidential client gets a secret when it is created; bump `secret_version` to rotate it in place. The hosted page shows the client's logo, uploaded from a local file: `logo_path`.",
		Attributes: map[string]schema.Attribute{
			"id":           idAttribute("projects/{project}/oidcClients/{oidc_client}"),
			"project":      projectAttribute(),
			"display_name": requiredString("The name the hosted page shows, 1 to 100 characters.", trimmedValidator(), stringvalidator.UTF8LengthAtMost(100)),
			"kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`confidential`, a server that keeps a secret, or `public`, a browser or native app that uses PKCE alone. Changing it replaces the client, and its `client_id` with it.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.OneOf(enumTexts(adminv1.OidcClientKind(0).Descriptor())...)},
			},
			"redirect_uris":             uriList("Where an authorization may return. A public client may also use a native app's private-use scheme, such as `com.example.app:/callback`."),
			"post_logout_redirect_uris": uriList("Where RP-initiated logout may return."),
			"allowed_groups": schema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				Default:             setdefault.StaticValue(stringSet(nil)),
				MarkdownDescription: "Groups of the project, `projects/{project}/groups/{group}` such as `emailauthn_group.staff.id`, whose members alone may sign in. Empty admits every user. At most 100.",
				Validators:          []validator.Set{setvalidator.SizeAtMost(100), setvalidator.ValueStringsAre(stringvalidator.RegexMatches(childPattern("groups", idSegment), "must be a group's resource name, projects/{project}/groups/{group}"))},
			},
			"always_reauthenticate": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Ignore the browser session: every authorization runs the hosted page.",
			},
			"introspection_allowed": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "The client may call the introspection endpoint. Confidential clients only.",
			},
			"secret_version": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(1),
				MarkdownDescription: "Change it to rotate a confidential client's secret in place: the apply creates a new secret, then deletes the one Terraform held. A client holds at most two secrets, so a rotation fails while a second one, made outside Terraform, exists.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"client_id": computedString("The OAuth client ID."),
			"client_secret": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "A confidential client's secret, `ea_cs_…`. Returned only when the secret is created, so it is null for a public client, after an import, and once the secret is deleted outside Terraform.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"client_secret_name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The resource name of the secret in `client_secret`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"secrets": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Every secret the client holds, at most two, whoever made them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name":          schema.StringAttribute{Computed: true, MarkdownDescription: "`projects/{project}/oidcClients/{oidc_client}/secrets/{secret}`."},
					"hint":          schema.StringAttribute{Computed: true, MarkdownDescription: "The secret's last characters."},
					"create_time":   schema.StringAttribute{Computed: true, CustomType: timetypes.RFC3339Type{}, MarkdownDescription: "When it was created."},
					"last_use_time": schema.StringAttribute{Computed: true, CustomType: timetypes.RFC3339Type{}, MarkdownDescription: "When it last authenticated, null if never."},
				}},
			},
			"logo_path":   logoPathAttribute("the client's logo, at most 512 KB and 4000 pixels on a side"),
			"logo_uri":    schema.StringAttribute{Computed: true, MarkdownDescription: "The logo's URL, empty without one."},
			"logo_sha256": logoHashAttribute("logo"),
			"create_time": computedTime("When the client was created."),
			"etag":        etagAttribute("client"),
		},
	}
}

func (r *oidcClientResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{introspectionFit{}}
}

type introspectionFit struct{}

func (introspectionFit) Description(context.Context) string {
	return "introspection_allowed is only for confidential clients"
}

func (v introspectionFit) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (introspectionFit) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var kind types.String
	var introspection types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("kind"), &kind)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("introspection_allowed"), &introspection)...)
	if kind.ValueString() == "public" && introspection.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("introspection_allowed"), "Public client", "A public client cannot authenticate to the introspection endpoint, so introspection_allowed is for confidential clients only.")
	}
}

// ModifyPlan hashes the logo file, so a changed file plans an update, and plans a new secret when
// secret_version changes.
func (r *oidcClientResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	planLogos(ctx, &resp.Plan, oidcClientLogo, &resp.Diagnostics)
	if req.State.Raw.IsNull() || resp.Diagnostics.HasError() {
		return
	}
	var plan, state oidcClientModel
	resp.Diagnostics.Append(resp.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if differs(plan.LogoSHA256, state.LogoSHA256) || plan.LogoSHA256.IsUnknown() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("logo_uri"), types.StringUnknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("etag"), types.StringUnknown())...)
	}
	if plan.SecretVersion.Equal(state.SecretVersion) || plan.Kind.ValueString() != "confidential" {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("client_secret"), types.StringUnknown())...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("client_secret_name"), types.StringUnknown())...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("secrets"), types.ListUnknown(types.ObjectType{AttrTypes: secretTypes}))...)
}

func (r *oidcClientResource) get(ctx context.Context, name string) (*adminv1.OidcClient, error) {
	got, err := client.Call(ctx, r.client.OidcClients.GetOidcClient, adminv1.GetOidcClientRequest_builder{Name: proto.String(name)}.Build())
	return got.GetOidcClient(), err
}

// applyLogo makes the stored logo, whose hash is stored, match the configured file, sending the
// client's etag. It returns the client after the call, nil when it made none or failed.
func (r *oidcClientResource) applyLogo(ctx context.Context, plan oidcClientModel, stored, etag string, diags *diag.Diagnostics) *adminv1.OidcClient {
	if !known(plan.LogoPath) {
		return nil
	}
	name := proto.String(plan.ID.ValueString())
	if plan.LogoPath.ValueString() == "" {
		if stored == "" {
			return nil
		}
		deleted, err := client.Call(ctx, r.client.OidcClients.DeleteOidcClientLogo, adminv1.DeleteOidcClientLogoRequest_builder{Name: name, Etag: proto.String(etag)}.Build())
		if err != nil {
			failed(diags, "Removing the OIDC client's logo", err)
			return nil
		}
		return deleted.GetOidcClient()
	}
	content, err := logoContent(plan.LogoPath.ValueString(), plan.LogoSHA256.ValueString())
	if err != nil {
		diags.AddError("Reading the OIDC client's logo", err.Error())
		return nil
	}
	if sha256Hex(content) == stored {
		return nil
	}
	uploaded, err := client.Call(ctx, r.client.OidcClients.UploadOidcClientLogo, adminv1.UploadOidcClientLogoRequest_builder{Name: name, Content: content, Etag: proto.String(etag)}.Build())
	if err != nil {
		failed(diags, "Uploading the OIDC client's logo", err)
		return nil
	}
	return uploaded.GetOidcClient()
}

func (r *oidcClientResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan oidcClientModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c := plan.message()
	c.ClearName()
	c.ClearEtag()
	created, err := client.Call(ctx, r.client.OidcClients.CreateOidcClient, adminv1.CreateOidcClientRequest_builder{
		Parent:     proto.String(plan.Project.ValueString()),
		OidcClient: c,
		RequestId:  requestID(),
	}.Build())
	if err != nil {
		failed(&resp.Diagnostics, "Creating the OIDC client", err)
		return
	}
	state := plan
	state.ClientSecret, state.ClientSecretName = types.StringNull(), types.StringNull()
	state.hold(created.GetSecret())
	state.fill(created.GetOidcClient())
	plan.ID = state.ID
	if logoed := r.applyLogo(ctx, plan, state.LogoSHA256.ValueString(), state.Etag.ValueString(), &resp.Diagnostics); logoed != nil {
		state.fill(logoed)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *oidcClientResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state oidcClientModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.get(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Reading the OIDC client", err)
		return
	}
	state.fill(c)
	if state.SecretVersion.IsNull() {
		state.SecretVersion = types.Int64Value(1)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *oidcClientResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state oidcClientModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var c changes
	c.check(plan.DisplayName, state.DisplayName, "display_name")
	c.check(plan.RedirectURIs, state.RedirectURIs, "redirect_uris")
	c.check(plan.PostLogoutRedirectURIs, state.PostLogoutRedirectURIs, "post_logout_redirect_uris")
	c.check(plan.AllowedGroups, state.AllowedGroups, "allowed_groups")
	c.check(plan.AlwaysReauthenticate, state.AlwaysReauthenticate, "always_reauthenticate")
	c.check(plan.IntrospectionAllowed, state.IntrospectionAllowed, "introspection_allowed")
	next := plan
	next.ClientSecret, next.ClientSecretName = state.ClientSecret, state.ClientSecretName
	plan.Etag = state.Etag
	current := (*adminv1.OidcClient)(nil)
	if len(c.paths) > 0 {
		updated, err := client.Call(ctx, r.client.OidcClients.UpdateOidcClient, adminv1.UpdateOidcClientRequest_builder{
			OidcClient: plan.message(),
			UpdateMask: mask(c.paths),
		}.Build())
		if err != nil {
			failed(&resp.Diagnostics, "Updating the OIDC client", err)
			return
		}
		current = updated.GetOidcClient()
	}
	stored, etag := state.LogoSHA256.ValueString(), state.Etag.ValueString()
	if current != nil {
		stored, etag = current.GetLogoSha256(), current.GetEtag()
	}
	if logoed := r.applyLogo(ctx, plan, stored, etag, &resp.Diagnostics); logoed != nil {
		current = logoed
	} else if resp.Diagnostics.HasError() {
		return
	}
	if !plan.SecretVersion.Equal(state.SecretVersion) && plan.Kind.ValueString() == "confidential" {
		created, err := client.Call(ctx, r.client.OidcClients.CreateOidcClientSecret, adminv1.CreateOidcClientSecretRequest_builder{
			Parent:    proto.String(state.ID.ValueString()),
			RequestId: requestID(),
		}.Build())
		if err != nil {
			failed(&resp.Diagnostics, "Creating the OIDC client's new secret", err)
			return
		}
		next.hold(created.GetSecret())
		kept := state
		kept.hold(created.GetSecret())
		kept.SecretVersion = plan.SecretVersion
		resp.Diagnostics.Append(resp.State.Set(ctx, kept)...)
		if old := state.ClientSecretName.ValueString(); old != "" {
			_, err := client.Call(ctx, r.client.OidcClients.DeleteOidcClientSecret, adminv1.DeleteOidcClientSecretRequest_builder{Name: proto.String(old)}.Build())
			if err != nil && !client.IsNotFound(err) {
				failed(&resp.Diagnostics, "Deleting the OIDC client's old secret, which still works: "+old, err)
			}
		}
		current = nil
	}
	if current == nil {
		var err error
		if current, err = r.get(ctx, state.ID.ValueString()); err != nil {
			failed(&resp.Diagnostics, "Reading the OIDC client", err)
			return
		}
	}
	next.fill(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
}

func (r *oidcClientResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state oidcClientModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.OidcClients.DeleteOidcClient, adminv1.DeleteOidcClientRequest_builder{
		Name: proto.String(state.ID.ValueString()),
		Etag: proto.String(state.Etag.ValueString()),
	}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Deleting the OIDC client", err)
	}
}

func (r *oidcClientResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, oidcClientName, "projects/{project}/oidcClients/{oidc_client}", req, resp)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("secret_version"), int64(1))...)
}
