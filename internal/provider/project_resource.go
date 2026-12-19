package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

var (
	_ resource.ResourceWithConfigure   = (*projectResource)(nil)
	_ resource.ResourceWithImportState = (*projectResource)(nil)
)

type projectResource struct {
	resourceBase
}

func newProjectResource() resource.Resource {
	return &projectResource{}
}

type projectModel struct {
	ID                    types.String         `tfsdk:"id"`
	DisplayName           types.String         `tfsdk:"display_name"`
	RedirectURIs          types.List           `tfsdk:"redirect_uris"`
	AllowedOrigins        types.List           `tfsdk:"allowed_origins"`
	ChallengeLifetime     timetypes.GoDuration `tfsdk:"challenge_lifetime"`
	CodeLength            types.Int64          `tfsdk:"code_length"`
	MaxAttempts           types.Int64          `tfsdk:"max_attempts"`
	AccessTokenLifetime   timetypes.GoDuration `tfsdk:"access_token_lifetime"`
	SessionLifetime       timetypes.GoDuration `tfsdk:"session_lifetime"`
	SessionIdleLifetime   timetypes.GoDuration `tfsdk:"session_idle_lifetime"`
	Issuer                types.String         `tfsdk:"issuer"`
	JwksURI               types.String         `tfsdk:"jwks_uri"`
	Etag                  types.String         `tfsdk:"etag"`
	DefaultSecretKey      types.String         `tfsdk:"default_secret_key"`
	DefaultPublishableKey types.String         `tfsdk:"default_publishable_key"`
}

func (m *projectModel) fill(p *adminv1.Project) {
	m.ID = types.StringValue(p.GetName())
	m.DisplayName = types.StringValue(p.GetDisplayName())
	m.RedirectURIs = stringList(p.GetRedirectUris())
	m.AllowedOrigins = stringList(p.GetAllowedOrigins())
	m.ChallengeLifetime = durationValue(p.GetChallengeLifetime())
	m.CodeLength = types.Int64Value(int64(p.GetCodeLength()))
	m.MaxAttempts = types.Int64Value(int64(p.GetMaxAttempts()))
	m.AccessTokenLifetime = durationValue(p.GetAccessTokenLifetime())
	m.SessionLifetime = durationValue(p.GetSessionLifetime())
	m.SessionIdleLifetime = durationValue(p.GetSessionIdleLifetime())
	m.Issuer = types.StringValue(p.GetIssuer())
	m.JwksURI = types.StringValue(p.GetJwksUri())
	m.Etag = types.StringValue(p.GetEtag())
}

func (m projectModel) changes(prior projectModel) (*adminv1.Project, []string) {
	p := &adminv1.Project{}
	var c changes
	if c.check(m.DisplayName, prior.DisplayName, "display_name") {
		p.SetDisplayName(m.DisplayName.ValueString())
	}
	if c.check(m.RedirectURIs, prior.RedirectURIs, "redirect_uris") {
		p.SetRedirectUris(listStrings(m.RedirectURIs))
	}
	if c.check(m.AllowedOrigins, prior.AllowedOrigins, "allowed_origins") {
		p.SetAllowedOrigins(listStrings(m.AllowedOrigins))
	}
	if c.check(m.ChallengeLifetime, prior.ChallengeLifetime, "challenge_lifetime") {
		p.SetChallengeLifetime(duration(m.ChallengeLifetime))
	}
	if c.check(m.CodeLength, prior.CodeLength, "code_length") {
		p.SetCodeLength(int32(m.CodeLength.ValueInt64()))
	}
	if c.check(m.MaxAttempts, prior.MaxAttempts, "max_attempts") {
		p.SetMaxAttempts(int32(m.MaxAttempts.ValueInt64()))
	}
	if c.check(m.AccessTokenLifetime, prior.AccessTokenLifetime, "access_token_lifetime") {
		p.SetAccessTokenLifetime(duration(m.AccessTokenLifetime))
	}
	if c.check(m.SessionLifetime, prior.SessionLifetime, "session_lifetime") {
		p.SetSessionLifetime(duration(m.SessionLifetime))
	}
	if c.check(m.SessionIdleLifetime, prior.SessionIdleLifetime, "session_idle_lifetime") {
		p.SetSessionIdleLifetime(duration(m.SessionIdleLifetime))
	}
	return p, c.paths
}

func durationAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		CustomType:          timetypes.GoDurationType{},
		Optional:            true,
		Computed:            true,
		MarkdownDescription: description + " A Go duration, such as `10m` or `720h`.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func projectSettings() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"redirect_uris": schema.ListAttribute{
			ElementType:         types.StringType,
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Exact URIs a magic link, a social sign-in's return, or an invitation may point at. The first is the default. At most 50.",
			PlanModifiers:       []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			Validators: []validator.List{
				listvalidator.UniqueValues(),
				listvalidator.SizeAtMost(50),
				listvalidator.ValueStringsAre(trimmedValidator()),
			},
		},
		"allowed_origins": schema.ListAttribute{
			ElementType:         types.StringType,
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "`https://host[:port]` origins whose browsers may call with a publishable key or an access token; `http` only for localhost. Lowercase, with no trailing slash. At most 50.",
			PlanModifiers:       []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			Validators: []validator.List{
				listvalidator.UniqueValues(),
				listvalidator.SizeAtMost(50),
				listvalidator.ValueStringsAre(originValidator()),
			},
		},
		"challenge_lifetime":    durationAttribute("How long an emailed code or link stays valid, 1 minute to 60 minutes. The instance defaults it to 10 minutes."),
		"access_token_lifetime": durationAttribute("How long an access token is valid, 1 minute to 24 hours. The instance defaults it to 10 minutes."),
		"session_lifetime":      durationAttribute("How long a session lasts, 1 hour to 400 days. The instance defaults it to 30 days."),
		"session_idle_lifetime": durationAttribute("How long a session may go unused before it ends, up to 400 days; `0s` turns the idle limit off."),
		"code_length": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Digits in an emailed code, 6 to 10. The instance defaults it to 6.",
			PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			Validators:          []validator.Int64{int64validator.Between(6, 10)},
		},
		"max_attempts": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Wrong codes allowed per email, 3 to 10. The instance defaults it to 5.",
			PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			Validators:          []validator.Int64{int64validator.Between(3, 10)},
		},
	}
}

func (r *projectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *projectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := projectSettings()
	attributes["id"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The project's resource name, `projects/{project}`.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	attributes["display_name"] = schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "The project's name, 1 to 100 characters.",
		Validators:          []validator.String{trimmedValidator(), stringvalidator.UTF8LengthAtMost(100)},
	}
	attributes["issuer"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The `iss` of the project's tokens, `{api}/projects/{project}`. Tokens' `aud` is the project's ID.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	attributes["jwks_uri"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Where the project's token signing keys are published.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	attributes["etag"] = etagAttribute("project")
	attributes["default_secret_key"] = schema.StringAttribute{
		Computed:            true,
		Sensitive:           true,
		MarkdownDescription: "The secret key (`ea_sk_…`) the instance creates with the project, named \"Default secret key\". Known only to the apply that creates the project; null after an import.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	attributes["default_publishable_key"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The publishable key (`ea_pk_…`) the instance creates with the project, named \"Default publishable key\". Known only to the apply that creates the project; null after an import.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A project: the tenant that holds its own users, sessions, keys, email provider, branding, sign-in policy, and events. Only an instance admin or the bootstrap token creates one. Destroying it deletes every user and log in it; protect it with `lifecycle { prevent_destroy = true }`.",
		Attributes:          attributes,
	}
}

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, _ := plan.changes(projectModel{})
	created, err := client.Call(ctx, r.client.Projects.CreateProject, adminv1.CreateProjectRequest_builder{
		Project:   project,
		RequestId: requestID(),
	}.Build())
	if err != nil {
		failed(&resp.Diagnostics, "Creating the project", err)
		return
	}
	state := plan
	state.fill(created.GetProject())
	state.DefaultSecretKey = types.StringValue(created.GetSecretKey().GetSecret())
	state.DefaultPublishableKey = types.StringValue(created.GetPublishableKey().GetSecret())
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := client.Call(ctx, r.client.Projects.GetProject, adminv1.GetProjectRequest_builder{Name: proto.String(state.ID.ValueString())}.Build())
	if client.IsNotFound(err) {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Reading the project", err)
		return
	}
	state.fill(got.GetProject())
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	update, paths := plan.changes(state)
	if len(paths) > 0 {
		update.SetName(state.ID.ValueString())
		update.SetEtag(state.Etag.ValueString())
		updated, err := client.Call(ctx, r.client.Projects.UpdateProject, adminv1.UpdateProjectRequest_builder{Project: update, UpdateMask: mask(paths)}.Build())
		if err != nil {
			failed(&resp.Diagnostics, "Updating the project", err)
			return
		}
		plan.fill(updated.GetProject())
	} else {
		plan.Etag = state.Etag
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.Projects.DeleteProject, adminv1.DeleteProjectRequest_builder{
		Name: proto.String(state.ID.ValueString()),
		Etag: proto.String(state.Etag.ValueString()),
	}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Deleting the project", err)
	}
}

func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, projectName, "projects/{project}", req, resp)
}
