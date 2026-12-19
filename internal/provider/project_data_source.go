package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

var (
	_ datasource.DataSourceWithConfigure        = (*projectDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*projectDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*projectsDataSource)(nil)
)

type projectDataSource struct {
	dataSourceBase
}

func newProjectDataSource() datasource.DataSource {
	return &projectDataSource{}
}

type projectSummary struct {
	ID            types.String      `tfsdk:"id"`
	DisplayName   types.String      `tfsdk:"display_name"`
	Issuer        types.String      `tfsdk:"issuer"`
	JwksURI       types.String      `tfsdk:"jwks_uri"`
	Role          types.String      `tfsdk:"role"`
	CapturesEmail types.Bool        `tfsdk:"captures_email"`
	CreateTime    timetypes.RFC3339 `tfsdk:"create_time"`
}

func summarize(p *adminv1.Project) projectSummary {
	return projectSummary{
		ID:            types.StringValue(p.GetName()),
		DisplayName:   types.StringValue(p.GetDisplayName()),
		Issuer:        types.StringValue(p.GetIssuer()),
		JwksURI:       types.StringValue(p.GetJwksUri()),
		Role:          enumString(p.GetRole()),
		CapturesEmail: types.BoolValue(p.GetCapturesEmail()),
		CreateTime:    timetypes.NewRFC3339TimeValue(p.GetCreateTime().AsTime()),
	}
}

type projectLookup struct {
	projectSummary
	RedirectURIs        types.List           `tfsdk:"redirect_uris"`
	AllowedOrigins      types.List           `tfsdk:"allowed_origins"`
	ChallengeLifetime   timetypes.GoDuration `tfsdk:"challenge_lifetime"`
	CodeLength          types.Int64          `tfsdk:"code_length"`
	MaxAttempts         types.Int64          `tfsdk:"max_attempts"`
	AccessTokenLifetime timetypes.GoDuration `tfsdk:"access_token_lifetime"`
	SessionLifetime     timetypes.GoDuration `tfsdk:"session_lifetime"`
	SessionIdleLifetime timetypes.GoDuration `tfsdk:"session_idle_lifetime"`
}

func summaryAttributes(lookup bool) map[string]schema.Attribute {
	attributes := map[string]schema.Attribute{
		"id":             schema.StringAttribute{Computed: true, MarkdownDescription: "The project's resource name, `projects/{project}`."},
		"display_name":   schema.StringAttribute{Computed: true, MarkdownDescription: "The project's name."},
		"issuer":         schema.StringAttribute{Computed: true, MarkdownDescription: "The `iss` of the project's tokens and its OpenID Connect issuer."},
		"jwks_uri":       schema.StringAttribute{Computed: true, MarkdownDescription: "Where the project's public signing keys are published."},
		"role":           schema.StringAttribute{Computed: true, MarkdownDescription: "The caller's role in the project; `owner` for the bootstrap token."},
		"captures_email": schema.BoolAttribute{Computed: true, MarkdownDescription: "The project has no email provider, so its email is captured in its email log instead of sent."},
		"create_time":    schema.StringAttribute{Computed: true, CustomType: timetypes.RFC3339Type{}, MarkdownDescription: "When the project was created."},
	}
	if lookup {
		attributes["id"] = schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "The project's resource name, `projects/{project}`. Set this or `display_name`.",
			Validators:          []validator.String{projectValidator()},
		}
		attributes["display_name"] = schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "The project's name, matched exactly. Set this or `id`; more than one project with the name is an error.",
		}
		duration := func(description string) schema.StringAttribute {
			return schema.StringAttribute{Computed: true, CustomType: timetypes.GoDurationType{}, MarkdownDescription: description}
		}
		attributes["redirect_uris"] = schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Where a magic link or social sign-in may return."}
		attributes["allowed_origins"] = schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The browser origins publishable keys answer."}
		attributes["challenge_lifetime"] = duration("How long a code or link works.")
		attributes["code_length"] = schema.Int64Attribute{Computed: true, MarkdownDescription: "Digits in an emailed code."}
		attributes["max_attempts"] = schema.Int64Attribute{Computed: true, MarkdownDescription: "Wrong codes before a challenge is spent."}
		attributes["access_token_lifetime"] = duration("How long an access token is good for.")
		attributes["session_lifetime"] = duration("How long a session lasts at most.")
		attributes["session_idle_lifetime"] = duration("How long a session lasts unused.")
	}
	return attributes
}

func (d *projectDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (d *projectDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One project, found by its resource name or its display name.",
		Attributes:          summaryAttributes(true),
	}
}

func (d *projectDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("display_name"))}
}

func listProjects(ctx context.Context, c *client.Client) ([]*adminv1.Project, error) {
	var projects []*adminv1.Project
	token := ""
	for {
		page, err := client.Call(ctx, c.Projects.ListProjects, adminv1.ListProjectsRequest_builder{PageSize: proto.Int32(200), PageToken: proto.String(token)}.Build())
		if err != nil {
			return nil, err
		}
		projects = append(projects, page.GetProjects()...)
		if token = page.GetNextPageToken(); token == "" {
			return projects, nil
		}
	}
}

func (d *projectDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config projectLookup
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var found *adminv1.Project
	if known(config.ID) {
		got, err := client.Call(ctx, d.client.Projects.GetProject, adminv1.GetProjectRequest_builder{Name: proto.String(config.ID.ValueString())}.Build())
		if err != nil {
			failed(&resp.Diagnostics, "Reading the project", err)
			return
		}
		found = got.GetProject()
	} else {
		projects, err := listProjects(ctx, d.client)
		if err != nil {
			failed(&resp.Diagnostics, "Listing projects", err)
			return
		}
		for _, p := range projects {
			if p.GetDisplayName() != config.DisplayName.ValueString() {
				continue
			}
			if found != nil {
				resp.Diagnostics.AddAttributeError(path.Root("display_name"), "More than one project", fmt.Sprintf("%s and %s are both named %q; look the project up by id.", found.GetName(), p.GetName(), p.GetDisplayName()))
				return
			}
			found = p
		}
		if found == nil {
			resp.Diagnostics.AddAttributeError(path.Root("display_name"), "No such project", fmt.Sprintf("No project the token can see is named %q.", config.DisplayName.ValueString()))
			return
		}
	}
	state := projectLookup{
		projectSummary:      summarize(found),
		RedirectURIs:        stringList(found.GetRedirectUris()),
		AllowedOrigins:      stringList(found.GetAllowedOrigins()),
		ChallengeLifetime:   durationValue(found.GetChallengeLifetime()),
		CodeLength:          types.Int64Value(int64(found.GetCodeLength())),
		MaxAttempts:         types.Int64Value(int64(found.GetMaxAttempts())),
		AccessTokenLifetime: durationValue(found.GetAccessTokenLifetime()),
		SessionLifetime:     durationValue(found.GetSessionLifetime()),
		SessionIdleLifetime: durationValue(found.GetSessionIdleLifetime()),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

type projectsDataSource struct {
	dataSourceBase
}

func newProjectsDataSource() datasource.DataSource {
	return &projectsDataSource{}
}

type projectsModel struct {
	Projects []projectSummary `tfsdk:"projects"`
}

func (d *projectsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_projects"
}

func (d *projectsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every project the token can see: all of them for the bootstrap token, the account's own for a personal access token.",
		Attributes: map[string]schema.Attribute{
			"projects": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The projects, ordered by ID.",
				NestedObject:        schema.NestedAttributeObject{Attributes: summaryAttributes(false)},
			},
		},
	}
}

func (d *projectsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	projects, err := listProjects(ctx, d.client)
	if err != nil {
		failed(&resp.Diagnostics, "Listing projects", err)
		return
	}
	state := projectsModel{Projects: make([]projectSummary, len(projects))}
	for i, p := range projects {
		state.Projects[i] = summarize(p)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
