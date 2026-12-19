package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
	emailauthnv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/v1"
)

var (
	_ resource.ResourceWithConfigure        = (*groupResource)(nil)
	_ resource.ResourceWithImportState      = (*groupResource)(nil)
	_ resource.ResourceWithConfigValidators = (*groupResource)(nil)

	groupName = childPattern("groups", idSegment)
)

type groupResource struct {
	resourceBase
}

func newGroupResource() resource.Resource {
	return &groupResource{}
}

type groupModel struct {
	ID              types.String      `tfsdk:"id"`
	Project         types.String      `tfsdk:"project"`
	DisplayName     types.String      `tfsdk:"display_name"`
	Description     types.String      `tfsdk:"description"`
	AutoJoin        types.String      `tfsdk:"auto_join"`
	AutoJoinDomains types.Set         `tfsdk:"auto_join_domains"`
	MemberCount     types.Int64       `tfsdk:"member_count"`
	CreateTime      timetypes.RFC3339 `tfsdk:"create_time"`
	Etag            types.String      `tfsdk:"etag"`
}

func (m *groupModel) fill(g *emailauthnv1.Group) {
	m.ID = types.StringValue(g.GetName())
	m.Project = types.StringValue(projectOf(g.GetName()))
	m.DisplayName = types.StringValue(g.GetDisplayName())
	m.Description = types.StringValue(g.GetDescription())
	m.AutoJoin = types.StringValue("off")
	if g.GetAutoJoin() != 0 {
		m.AutoJoin = enumString(g.GetAutoJoin())
	}
	m.AutoJoinDomains = stringSet(g.GetAutoJoinDomains())
	m.MemberCount = types.Int64Value(int64(g.GetMemberCount()))
	m.CreateTime = timetypes.NewRFC3339TimeValue(g.GetCreateTime().AsTime())
	m.Etag = types.StringValue(g.GetEtag())
}

func (m groupModel) message() *emailauthnv1.Group {
	return emailauthnv1.Group_builder{
		Name:            proto.String(m.ID.ValueString()),
		DisplayName:     proto.String(m.DisplayName.ValueString()),
		Description:     proto.String(m.Description.ValueString()),
		AutoJoin:        enumOf[emailauthnv1.GroupAutoJoin](m.AutoJoin.ValueString()).Enum(),
		AutoJoinDomains: setStrings(m.AutoJoinDomains),
		Etag:            proto.String(m.Etag.ValueString()),
	}.Build()
}

func (r *groupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (r *groupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A named set of a project's users, carried in the `groups` claim and able to gate an OpenID Connect client. Membership is the users', not Terraform's: `member_count` is read only.",
		Attributes: map[string]schema.Attribute{
			"id":           idAttribute("projects/{project}/groups/{group}"),
			"project":      projectAttribute(),
			"display_name": requiredString("The group's name, unique in the project case-insensitively, 1 to 100 characters.", trimmedValidator(), stringvalidator.UTF8LengthAtMost(100)),
			"description":  plainSetting("At most 500 characters.", "", clearableValidator(), stringvalidator.UTF8LengthAtMost(500)),
			"auto_join": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("off"),
				MarkdownDescription: "Which new users join the group when they are created: `off`, `everyone`, or `domains` (users whose primary address is at one of `auto_join_domains`, subdomains included). A change leaves existing users alone.",
				Validators:          []validator.String{stringvalidator.OneOf(enumTexts(emailauthnv1.GroupAutoJoin(0).Descriptor())...)},
			},
			"auto_join_domains": schema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				Default:             setdefault.StaticValue(stringSet(nil)),
				MarkdownDescription: "The domains `auto_join = \"domains\"` matches, lowercase with no @, at most 50. Only for `domains`.",
				Validators:          []validator.Set{setvalidator.SizeAtMost(50), setvalidator.ValueStringsAre(domainValidator())},
			},
			"member_count": schema.Int64Attribute{Computed: true, MarkdownDescription: "How many users are in the group."},
			"create_time":  computedTime("When the group was created."),
			"etag":         etagAttribute("group"),
		},
	}
}

func (r *groupResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{autoJoinFit{}}
}

type autoJoinFit struct{}

func (autoJoinFit) Description(context.Context) string {
	return "auto_join_domains is set exactly when auto_join is domains"
}

func (v autoJoinFit) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (autoJoinFit) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var mode types.String
	var domains types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("auto_join"), &mode)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("auto_join_domains"), &domains)...)
	if mode.IsUnknown() || domains.IsUnknown() {
		return
	}
	byDomain := mode.ValueString() == "domains"
	hasDomains := len(domains.Elements()) > 0
	switch {
	case byDomain && !hasDomains:
		resp.Diagnostics.AddAttributeError(path.Root("auto_join_domains"), "Missing domains", `auto_join = "domains" needs at least one domain.`)
	case !byDomain && hasDomains:
		resp.Diagnostics.AddAttributeError(path.Root("auto_join_domains"), "Domains without domains mode", `auto_join_domains is only for auto_join = "domains".`)
	}
}

func (r *groupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	group := plan.message()
	group.ClearName()
	group.ClearEtag()
	created, err := client.Call(ctx, r.client.Groups.CreateProjectGroup, adminv1.CreateProjectGroupRequest_builder{
		Parent:    proto.String(plan.Project.ValueString()),
		Group:     group,
		RequestId: requestID(),
	}.Build())
	if err != nil {
		failed(&resp.Diagnostics, "Creating the group", err)
		return
	}
	state := plan
	state.fill(created.GetGroup())
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *groupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := client.Call(ctx, r.client.Groups.GetProjectGroup, adminv1.GetProjectGroupRequest_builder{Name: proto.String(state.ID.ValueString())}.Build())
	if client.IsNotFound(err) {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Reading the group", err)
		return
	}
	state.fill(got.GetGroup())
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *groupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var c changes
	c.check(plan.DisplayName, state.DisplayName, "display_name")
	c.check(plan.Description, state.Description, "description")
	c.check(plan.AutoJoin, state.AutoJoin, "auto_join")
	c.check(plan.AutoJoinDomains, state.AutoJoinDomains, "auto_join_domains")
	plan.Etag = state.Etag
	if len(c.paths) > 0 {
		updated, err := client.Call(ctx, r.client.Groups.UpdateProjectGroup, adminv1.UpdateProjectGroupRequest_builder{
			Group:      plan.message(),
			UpdateMask: mask(c.paths),
		}.Build())
		if err != nil {
			failed(&resp.Diagnostics, "Updating the group", err)
			return
		}
		plan.fill(updated.GetGroup())
	} else {
		plan.MemberCount = state.MemberCount
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *groupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.Groups.DeleteProjectGroup, adminv1.DeleteProjectGroupRequest_builder{
		Name: proto.String(state.ID.ValueString()),
		Etag: proto.String(state.Etag.ValueString()),
	}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Deleting the group", err)
	}
}

func (r *groupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, groupName, "projects/{project}/groups/{group}", req, resp)
}
