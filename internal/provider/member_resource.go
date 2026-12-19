package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

var (
	_ resource.ResourceWithConfigure   = (*memberResource)(nil)
	_ resource.ResourceWithImportState = (*memberResource)(nil)

	memberName = childPattern("members", idSegment)
)

type memberResource struct {
	resourceBase
}

func newMemberResource() resource.Resource {
	return &memberResource{}
}

type memberModel struct {
	ID          types.String      `tfsdk:"id"`
	Project     types.String      `tfsdk:"project"`
	Email       types.String      `tfsdk:"email"`
	Role        types.String      `tfsdk:"role"`
	DisplayName types.String      `tfsdk:"display_name"`
	CreateTime  timetypes.RFC3339 `tfsdk:"create_time"`
	Etag        types.String      `tfsdk:"etag"`
}

func (m *memberModel) fill(member *adminv1.Member) {
	m.ID = types.StringValue(member.GetName())
	m.Project = types.StringValue(projectOf(member.GetName()))
	m.Email = types.StringValue(member.GetEmail())
	m.Role = enumString(member.GetRole())
	m.DisplayName = types.StringValue(member.GetDisplayName())
	m.CreateTime = timetypes.NewRFC3339TimeValue(member.GetCreateTime().AsTime())
	m.Etag = types.StringValue(member.GetEtag())
}

func roleAttribute(description string, replace bool) schema.StringAttribute {
	a := schema.StringAttribute{
		Required:            true,
		MarkdownDescription: description + " One of `" + joinValues(adminv1.MemberRole(0).Descriptor()) + "`; only an owner grants `owner`.",
		Validators:          []validator.String{stringvalidator.OneOf(enumTexts(adminv1.MemberRole(0).Descriptor())...)},
	}
	if replace {
		a.PlanModifiers = []planmodifier.String{stringplanmodifier.RequiresReplace()}
	}
	return a
}

func emailAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:            true,
		MarkdownDescription: description + " Changing it replaces the resource.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		Validators:          []validator.String{stringvalidator.RegexMatches(emailFormat, "must be a lowercase email address")},
	}
}

func (r *memberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_member"
}

func (r *memberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A dashboard account's role in a project. Creating it adopts the account if it is already a member, setting its role, and otherwise adds an account that already signs in to the dashboard, with no email. An address with no account cannot be added: invite it with `emailauthn_invitation`, and apply this once the invitation is accepted. Destroying it removes the member from the project; the last owner cannot be removed.",
		Attributes: map[string]schema.Attribute{
			"id":           idAttribute("projects/{project}/members/{member}"),
			"project":      projectAttribute(),
			"email":        emailAttribute("The account's address."),
			"role":         roleAttribute("The member's role.", false),
			"display_name": computedString("The account's name."),
			"create_time":  computedTime("When the account joined the project."),
			"etag":         etagAttribute("membership"),
		},
	}
}

// memberByEmail is the project's member with the address, nil when there is none.
func memberByEmail(ctx context.Context, c *client.Client, project, email string) (*adminv1.Member, error) {
	got, err := client.Call(ctx, c.Members.ListMembers, adminv1.ListMembersRequest_builder{Parent: proto.String(project), Email: proto.String(email)}.Build())
	for _, m := range got.GetMembers() {
		if strings.EqualFold(m.GetEmail(), email) {
			return m, nil
		}
	}
	return nil, err
}

func (r *memberResource) setRole(ctx context.Context, name, role, etag string) (*adminv1.Member, error) {
	updated, err := client.Call(ctx, r.client.Members.UpdateMember, adminv1.UpdateMemberRequest_builder{
		Member: adminv1.Member_builder{
			Name: proto.String(name),
			Role: enumOf[adminv1.MemberRole](role).Enum(),
			Etag: proto.String(etag),
		}.Build(),
		UpdateMask: mask([]string{"role"}),
	}.Build())
	return updated.GetMember(), err
}

func (r *memberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan memberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, email, role := plan.Project.ValueString(), plan.Email.ValueString(), plan.Role.ValueString()
	member, err := memberByEmail(ctx, r.client, project, email)
	if err != nil {
		failed(&resp.Diagnostics, "Looking up the project's member", err)
		return
	}
	switch {
	case member == nil:
		created, err := client.Call(ctx, r.client.Members.CreateMember, adminv1.CreateMemberRequest_builder{
			Parent:    proto.String(project),
			Member:    adminv1.Member_builder{Email: proto.String(email), Role: enumOf[adminv1.MemberRole](role).Enum()}.Build(),
			RequestId: requestID(),
		}.Build())
		if reason, metadata := client.Reason(err); reason == "NOT_FOUND" && metadata["missing"] == "account" {
			resp.Diagnostics.AddAttributeError(path.Root("email"), "No account",
				fmt.Sprintf("No dashboard account signs in with %s, so it cannot be added to %s. Invite the address with emailauthn_invitation, and apply this resource after the invitation is accepted.", email, project))
			return
		}
		if err != nil {
			failed(&resp.Diagnostics, "Adding the member", err)
			return
		}
		member = created.GetMember()
	case enumText(member.GetRole()) != role:
		if member, err = r.setRole(ctx, member.GetName(), role, member.GetEtag()); err != nil {
			failed(&resp.Diagnostics, "Setting the member's role", err)
			return
		}
	}
	plan.fill(member)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *memberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state memberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := client.Call(ctx, r.client.Members.GetMember, adminv1.GetMemberRequest_builder{Name: proto.String(state.ID.ValueString())}.Build())
	if client.IsNotFound(err) {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Reading the member", err)
		return
	}
	state.fill(got.GetMember())
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *memberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state memberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	member, err := r.setRole(ctx, state.ID.ValueString(), plan.Role.ValueString(), state.Etag.ValueString())
	if err != nil {
		failed(&resp.Diagnostics, "Setting the member's role", err)
		return
	}
	plan.fill(member)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *memberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state memberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.Members.DeleteMember, adminv1.DeleteMemberRequest_builder{
		Name: proto.String(state.ID.ValueString()),
		Etag: proto.String(state.Etag.ValueString()),
	}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Removing the member", err)
	}
}

func (r *memberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, memberName, "projects/{project}/members/{member}", req, resp)
}
