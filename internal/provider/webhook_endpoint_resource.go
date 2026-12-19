package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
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
	_ resource.ResourceWithConfigure   = (*webhookEndpointResource)(nil)
	_ resource.ResourceWithImportState = (*webhookEndpointResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*webhookEndpointResource)(nil)

	webhookEndpointName = childPattern("webhookEndpoints", idSegment)
)

type webhookEndpointResource struct {
	resourceBase
}

func newWebhookEndpointResource() resource.Resource {
	return &webhookEndpointResource{}
}

type webhookEndpointModel struct {
	ID         types.String      `tfsdk:"id"`
	Project    types.String      `tfsdk:"project"`
	URI        types.String      `tfsdk:"uri"`
	EventTypes types.Set         `tfsdk:"event_types"`
	Disabled   types.Bool        `tfsdk:"disabled"`
	Secret     types.String      `tfsdk:"secret"`
	CreateTime timetypes.RFC3339 `tfsdk:"create_time"`
	Etag       types.String      `tfsdk:"etag"`
}

func (m *webhookEndpointModel) fill(e *adminv1.WebhookEndpoint, eventTypes []string) {
	m.ID = types.StringValue(e.GetName())
	m.Project = types.StringValue(projectOf(e.GetName()))
	m.URI = types.StringValue(e.GetUri())
	m.EventTypes = stringSet(eventTypes)
	m.Etag = types.StringValue(e.GetEtag())
	m.Disabled = types.BoolValue(e.GetDisabled())
	if e.GetSecret() != "" {
		m.Secret = types.StringValue(e.GetSecret())
	}
	m.CreateTime = timetypes.NewRFC3339TimeValue(e.GetCreateTime().AsTime())
}

func (r *webhookEndpointResource) message(ctx context.Context, m webhookEndpointModel, diags *diag.Diagnostics) *adminv1.WebhookEndpoint {
	eventTypes, err := r.events.types(ctx, setStrings(m.EventTypes))
	if err != nil {
		diags.AddAttributeError(path.Root("event_types"), "Unknown event type", err.Error())
		return nil
	}
	return adminv1.WebhookEndpoint_builder{
		Name:       proto.String(m.ID.ValueString()),
		Uri:        proto.String(m.URI.ValueString()),
		EventTypes: eventTypes,
		Disabled:   proto.Bool(m.Disabled.ValueBool()),
		Etag:       proto.String(m.Etag.ValueString()),
	}.Build()
}

func (r *webhookEndpointResource) fill(ctx context.Context, m *webhookEndpointModel, e *adminv1.WebhookEndpoint, diags *diag.Diagnostics) bool {
	names, err := r.events.names(ctx, e.GetEventTypes())
	if err != nil {
		diags.AddError("Reading the webhook endpoint's event types", err.Error())
		return false
	}
	m.fill(e, names)
	return true
}

// ModifyPlan checks event_types against the event types the instance lists, so a name it does not
// write fails the plan rather than the apply.
func (r *webhookEndpointResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.events == nil {
		return
	}
	var eventTypes types.Set
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("event_types"), &eventTypes)...)
	if !known(eventTypes) {
		return
	}
	unknown, all, err := r.events.unknown(ctx, setStrings(eventTypes))
	if err != nil {
		resp.Diagnostics.AddError("Checking event_types", err.Error())
		return
	}
	if len(unknown) > 0 {
		resp.Diagnostics.AddAttributeError(path.Root("event_types"), "Unknown event type",
			fmt.Sprintf("The instance writes no event type named %s. It writes: %s.", strings.Join(unknown, ", "), strings.Join(all, ", ")))
	}
}

func (r *webhookEndpointResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook_endpoint"
}

func (r *webhookEndpointResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A URL the instance posts a project's events to, each signed with the endpoint's secret.",
		Attributes: map[string]schema.Attribute{
			"id":      idAttribute("projects/{project}/webhookEndpoints/{webhook_endpoint}"),
			"project": projectAttribute(),
			"uri": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Where events are posted: an absolute `https` or `http` URL without credentials.",
				Validators:          []validator.String{trimmedValidator(), stringvalidator.RegexMatches(webhookURL, "must be an absolute https or http URL")},
			},
			"event_types": schema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				Default:             setdefault.StaticValue(stringSet(nil)),
				MarkdownDescription: "The events to send, such as `user.created` or `sign_in.succeeded`, checked at plan time against the event types the instance lists. Empty, the default, sends every event.",
				Validators:          []validator.Set{setvalidator.ValueStringsAre(trimmedValidator())},
			},
			"disabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Stop sending without deleting the endpoint.",
			},
			"secret": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "The signing secret, `whsec_…`, which verifies each delivery's signature. Returned only when the endpoint is created, so it is null after an import.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"create_time": computedTime("When the endpoint was created."),
			"etag":        etagAttribute("endpoint"),
		},
	}
}

func (r *webhookEndpointResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan webhookEndpointModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint := r.message(ctx, plan, &resp.Diagnostics)
	if endpoint == nil {
		return
	}
	endpoint.ClearName()
	endpoint.ClearEtag()
	created, err := client.Call(ctx, r.client.Webhooks.CreateWebhookEndpoint, adminv1.CreateWebhookEndpointRequest_builder{
		Parent:          proto.String(plan.Project.ValueString()),
		WebhookEndpoint: endpoint,
		RequestId:       requestID(),
	}.Build())
	if err != nil {
		failed(&resp.Diagnostics, "Creating the webhook endpoint", err)
		return
	}
	state := plan
	if r.fill(ctx, &state, created.GetWebhookEndpoint(), &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	}
}

func (r *webhookEndpointResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state webhookEndpointModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := client.Call(ctx, r.client.Webhooks.GetWebhookEndpoint, adminv1.GetWebhookEndpointRequest_builder{Name: proto.String(state.ID.ValueString())}.Build())
	if client.IsNotFound(err) {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Reading the webhook endpoint", err)
		return
	}
	if !r.fill(ctx, &state, got.GetWebhookEndpoint(), &resp.Diagnostics) {
		return
	}
	if state.Secret.IsUnknown() {
		state.Secret = types.StringNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *webhookEndpointResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state webhookEndpointModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var c changes
	c.check(plan.URI, state.URI, "uri")
	c.check(plan.EventTypes, state.EventTypes, "event_types")
	c.check(plan.Disabled, state.Disabled, "disabled")
	if len(c.paths) == 0 {
		plan.Etag = state.Etag
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		return
	}
	plan.Etag = state.Etag
	endpoint := r.message(ctx, plan, &resp.Diagnostics)
	if endpoint == nil {
		return
	}
	updated, err := client.Call(ctx, r.client.Webhooks.UpdateWebhookEndpoint, adminv1.UpdateWebhookEndpointRequest_builder{
		WebhookEndpoint: endpoint,
		UpdateMask:      mask(c.paths),
	}.Build())
	if err != nil {
		failed(&resp.Diagnostics, "Updating the webhook endpoint", err)
		return
	}
	if r.fill(ctx, &plan, updated.GetWebhookEndpoint(), &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	}
}

func (r *webhookEndpointResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state webhookEndpointModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.Webhooks.DeleteWebhookEndpoint, adminv1.DeleteWebhookEndpointRequest_builder{
		Name: proto.String(state.ID.ValueString()),
		Etag: proto.String(state.Etag.ValueString()),
	}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Deleting the webhook endpoint", err)
	}
}

func (r *webhookEndpointResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, webhookEndpointName, "projects/{project}/webhookEndpoints/{webhook_endpoint}", req, resp)
}
