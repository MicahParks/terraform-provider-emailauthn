package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

var (
	_ resource.ResourceWithConfigure   = (*apiKeyResource)(nil)
	_ resource.ResourceWithImportState = (*apiKeyResource)(nil)

	apiKeyName = childPattern("apiKeys", idSegment)
)

type apiKeyResource struct {
	resourceBase
}

func newApiKeyResource() resource.Resource {
	return &apiKeyResource{}
}

type apiKeyModel struct {
	ID          types.String      `tfsdk:"id"`
	Project     types.String      `tfsdk:"project"`
	DisplayName types.String      `tfsdk:"display_name"`
	Kind        types.String      `tfsdk:"kind"`
	ExpireTime  timetypes.RFC3339 `tfsdk:"expire_time"`
	Secret      types.String      `tfsdk:"secret"`
	Prefix      types.String      `tfsdk:"prefix"`
	Creator     types.String      `tfsdk:"creator"`
	CreateTime  timetypes.RFC3339 `tfsdk:"create_time"`
}

func (m *apiKeyModel) fill(k *adminv1.ApiKey) {
	m.ID = types.StringValue(k.GetName())
	m.Project = types.StringValue(projectOf(k.GetName()))
	m.DisplayName = types.StringValue(k.GetDisplayName())
	m.Kind = enumString(k.GetKind())
	expires := timetypes.NewRFC3339Null()
	if k.HasExpireTime() {
		expires = timetypes.NewRFC3339TimeValue(k.GetExpireTime().AsTime())
	}
	if !known(m.ExpireTime) || !known(expires) || !sameInstant(m.ExpireTime, expires) {
		m.ExpireTime = expires
	}
	if k.GetSecret() != "" {
		m.Secret = types.StringValue(k.GetSecret())
	}
	m.Prefix = types.StringValue(k.GetPrefix())
	m.Creator = types.StringValue(k.GetCreator())
	m.CreateTime = timetypes.NewRFC3339TimeValue(k.GetCreateTime().AsTime())
}

func computedString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: description,
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func computedTime(description string) schema.StringAttribute {
	return schema.StringAttribute{
		CustomType:          timetypes.RFC3339Type{},
		Computed:            true,
		MarkdownDescription: description,
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func (r *apiKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_key"
}

func (r *apiKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A project's key for the product API: a secret key (`ea_sk_…`) for the customer's backend, or a publishable key (`ea_pk_…`) for browsers and apps. A rename changes the key in place; any other change replaces it with a new key. Destroying it revokes it, and a key revoked outside Terraform is created again.",
		Attributes: map[string]schema.Attribute{
			"id":           idAttribute("projects/{project}/apiKeys/{api_key}"),
			"project":      projectAttribute(),
			"display_name": requiredString("The key's name, 1 to 100 characters. Changing it renames the key in place.", trimmedValidator(), stringvalidator.UTF8LengthAtMost(100)),
			"kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`secret` or `publishable`. Changing it replaces the key.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.OneOf(enumTexts(adminv1.ApiKeyKind(0).Descriptor())...)},
			},
			"expire_time": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Optional:            true,
				MarkdownDescription: "When the key stops working, an RFC 3339 time in the future. Unset never expires. Changing it replaces the key.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"secret": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "The key itself. A secret key's is returned only when it is created, so it is known only to the apply that creates it and is null after an import. A publishable key is safe to ship; read it with `nonsensitive()`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"prefix":      computedString("The key's opening characters, shown in the dashboard."),
			"creator":     computedString("Who created the key: an address, a personal access token's name, or `bootstrap`."),
			"create_time": computedTime("When the key was created."),
		},
	}
}

func (r *apiKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan apiKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key := adminv1.ApiKey_builder{
		DisplayName: proto.String(plan.DisplayName.ValueString()),
		Kind:        enumOf[adminv1.ApiKeyKind](plan.Kind.ValueString()).Enum(),
	}.Build()
	if known(plan.ExpireTime) {
		expires, diags := plan.ExpireTime.ValueRFC3339Time()
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		key.SetExpireTime(timestamppb.New(expires))
	}
	created, err := client.Call(ctx, r.client.ApiKeys.CreateApiKey, adminv1.CreateApiKeyRequest_builder{
		Parent:    proto.String(plan.Project.ValueString()),
		ApiKey:    key,
		RequestId: requestID(),
	}.Build())
	if err != nil {
		failed(&resp.Diagnostics, "Creating the API key", err)
		return
	}
	state := plan
	state.fill(created.GetApiKey())
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *apiKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state apiKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := client.Call(ctx, r.client.ApiKeys.GetApiKey, adminv1.GetApiKeyRequest_builder{Name: proto.String(state.ID.ValueString())}.Build())
	if client.IsNotFound(err) || got.GetApiKey().HasRevokeTime() {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Reading the API key", err)
		return
	}
	state.fill(got.GetApiKey())
	if state.Secret.IsUnknown() {
		state.Secret = types.StringNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *apiKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state apiKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var c changes
	if c.check(plan.DisplayName, state.DisplayName, "display_name") {
		updated, err := client.Call(ctx, r.client.ApiKeys.UpdateApiKey, adminv1.UpdateApiKeyRequest_builder{
			ApiKey:     adminv1.ApiKey_builder{Name: proto.String(state.ID.ValueString()), DisplayName: proto.String(plan.DisplayName.ValueString())}.Build(),
			UpdateMask: mask(c.paths),
		}.Build())
		if err != nil {
			failed(&resp.Diagnostics, "Renaming the API key", err)
			return
		}
		plan.fill(updated.GetApiKey())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *apiKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state apiKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.ApiKeys.RevokeApiKey, adminv1.RevokeApiKeyRequest_builder{Name: proto.String(state.ID.ValueString())}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Revoking the API key", err)
	}
}

func (r *apiKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, apiKeyName, "projects/{project}/apiKeys/{api_key}", req, resp)
}
