package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

var (
	_ resource.ResourceWithConfigure   = (*invitationResource)(nil)
	_ resource.ResourceWithImportState = (*invitationResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*invitationResource)(nil)

	invitationName = childPattern("invitations", idSegment)
)

type invitationResource struct {
	resourceBase
}

func newInvitationResource() resource.Resource {
	return &invitationResource{}
}

type invitationModel struct {
	ID         types.String      `tfsdk:"id"`
	Project    types.String      `tfsdk:"project"`
	Email      types.String      `tfsdk:"email"`
	Role       types.String      `tfsdk:"role"`
	Accepted   types.Bool        `tfsdk:"accepted"`
	Expired    types.Bool        `tfsdk:"expired"`
	CreateTime timetypes.RFC3339 `tfsdk:"create_time"`
	ExpireTime timetypes.RFC3339 `tfsdk:"expire_time"`
}

func (m *invitationModel) fill(i *adminv1.Invitation, now time.Time) {
	m.ID = types.StringValue(i.GetName())
	m.Project = types.StringValue(projectOf(i.GetName()))
	m.Email = types.StringValue(i.GetEmail())
	m.Role = enumString(i.GetRole())
	m.Accepted = types.BoolValue(false)
	m.Expired = types.BoolValue(!i.GetExpireTime().AsTime().After(now))
	m.CreateTime = timetypes.NewRFC3339TimeValue(i.GetCreateTime().AsTime())
	m.ExpireTime = timetypes.NewRFC3339TimeValue(i.GetExpireTime().AsTime())
}

func (r *invitationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_invitation"
}

func (r *invitationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An invitation to join a project's dashboard, emailed to the address and good for 7 days. Once the address is a member, by accepting or by `emailauthn_member` adding its account, the invitation stays in state with `accepted = true`, and the member's role is then `emailauthn_member`'s to manage. An invitation that expires stays in state with `expired = true`, and the next apply replaces it with a new one while the configuration still has it. One declined or revoked outside Terraform is sent again on the next apply. Destroying a pending or expired invitation revokes it; destroying an accepted one changes nothing.",
		Attributes: map[string]schema.Attribute{
			"id":      idAttribute("projects/{project}/invitations/{invitation}"),
			"project": projectAttribute(),
			"email":   emailAttribute("The address to invite."),
			"role":    roleAttribute("The role the invitation grants. Changing it sends a new invitation.", true),
			"accepted": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "The address is now a member.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"expired": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "The invitation expired before it was accepted, so it no longer lets the address join; the next apply replaces it.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"create_time": computedTime("When the invitation was sent."),
			"expire_time": computedTime("When the invitation stops working."),
		},
	}
}

// ModifyPlan replaces an expired invitation the configuration still has; one leaving the
// configuration is only destroyed.
func (r *invitationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var expired types.Bool
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("expired"), &expired)...)
	if !expired.ValueBool() {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("expired"), false)...)
	resp.RequiresReplace = append(resp.RequiresReplace, path.Root("expired"))
}

func (r *invitationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan invitationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := client.Call(ctx, r.client.Members.CreateInvitation, adminv1.CreateInvitationRequest_builder{
		Parent: proto.String(plan.Project.ValueString()),
		Invitation: adminv1.Invitation_builder{
			Email: proto.String(plan.Email.ValueString()),
			Role:  enumOf[adminv1.MemberRole](plan.Role.ValueString()).Enum(),
		}.Build(),
		RequestId: requestID(),
	}.Build())
	if err != nil {
		failed(&resp.Diagnostics, "Creating the invitation", err)
		return
	}
	plan.fill(created.GetInvitation(), time.Now())
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read keeps an invitation the instance no longer holds when its address became a member, flagged
// accepted, or when it was already seen expired and has since been pruned; otherwise it was declined
// or revoked, and is dropped.
func (r *invitationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state invitationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := client.Call(ctx, r.client.Members.GetInvitation, adminv1.GetInvitationRequest_builder{Name: proto.String(state.ID.ValueString())}.Build())
	if err == nil {
		state.fill(got.GetInvitation(), time.Now())
		resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
		return
	}
	if !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Reading the invitation", err)
		return
	}
	member, err := memberByEmail(ctx, r.client, projectOf(state.ID.ValueString()), state.Email.ValueString())
	if client.IsNotFound(err) {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Looking up the project's member", err)
		return
	}
	switch {
	case member != nil:
		state.Accepted, state.Expired = types.BoolValue(true), types.BoolValue(false)
	case state.Expired.ValueBool():
	default:
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *invitationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan invitationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *invitationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state invitationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || state.Accepted.ValueBool() {
		return
	}
	_, err := client.Call(ctx, r.client.Members.DeleteInvitation, adminv1.DeleteInvitationRequest_builder{Name: proto.String(state.ID.ValueString())}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Revoking the invitation", err)
	}
}

func (r *invitationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, invitationName, "projects/{project}/invitations/{invitation}", req, resp)
}
