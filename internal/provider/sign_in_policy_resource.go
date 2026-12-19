package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
	emailauthnv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/v1"
)

var (
	_ resource.ResourceWithConfigure   = (*signInPolicyResource)(nil)
	_ resource.ResourceWithImportState = (*signInPolicyResource)(nil)

	signInPolicyName = childPattern("signInPolicy")
)

type signInPolicyResource struct {
	resourceBase
}

func newSignInPolicyResource() resource.Resource {
	return &signInPolicyResource{}
}

type signInPolicyModel struct {
	ID                      types.String         `tfsdk:"id"`
	Project                 types.String         `tfsdk:"project"`
	EmailEnabled            types.Bool           `tfsdk:"email_enabled"`
	EmailPreset             types.String         `tfsdk:"email_preset"`
	PasswordEnabled         types.Bool           `tfsdk:"password_enabled"`
	PasswordMinLength       types.Int64          `tfsdk:"password_min_length"`
	PasswordBreachCheck     types.Bool           `tfsdk:"password_breach_check"`
	PasswordAtSignUp        types.String         `tfsdk:"password_at_sign_up"`
	PasskeyEnabled          types.Bool           `tfsdk:"passkey_enabled"`
	PasskeyRpID             types.String         `tfsdk:"passkey_rp_id"`
	PasskeySatisfiesMfa     types.Bool           `tfsdk:"passkey_satisfies_mfa"`
	PasskeyEnrollmentPrompt types.Bool           `tfsdk:"passkey_enrollment_prompt"`
	Mfa                     types.String         `tfsdk:"mfa"`
	MfaTotp                 types.Bool           `tfsdk:"mfa_totp"`
	MfaPasskey              types.Bool           `tfsdk:"mfa_passkey"`
	SignUpsEnabled          types.Bool           `tfsdk:"sign_ups_enabled"`
	AutoLinkSocial          types.Bool           `tfsdk:"auto_link_social"`
	OneEmailPerUser         types.Bool           `tfsdk:"one_email_per_user"`
	ReauthenticationWindow  timetypes.GoDuration `tfsdk:"reauthentication_window"`
	SecurityNotices         types.Bool           `tfsdk:"security_notices"`
	NewDeviceNotices        types.Bool           `tfsdk:"new_device_notices"`
	Etag                    types.String         `tfsdk:"etag"`
}

func (m *signInPolicyModel) fill(p *adminv1.SignInPolicy) {
	m.ID = types.StringValue(p.GetName())
	m.Project = types.StringValue(projectOf(p.GetName()))
	m.EmailEnabled = types.BoolValue(p.GetEmailEnabled())
	m.EmailPreset = enumString(p.GetEmailPreset())
	m.PasswordEnabled = types.BoolValue(p.GetPasswordEnabled())
	m.PasswordMinLength = types.Int64Value(int64(p.GetPasswordMinLength()))
	m.PasswordBreachCheck = types.BoolValue(p.GetPasswordBreachCheck())
	m.PasswordAtSignUp = enumString(p.GetPasswordAtSignUp())
	m.PasskeyEnabled = types.BoolValue(p.GetPasskeyEnabled())
	m.PasskeyRpID = types.StringValue(p.GetPasskeyRpId())
	m.PasskeySatisfiesMfa = types.BoolValue(p.GetPasskeySatisfiesMfa())
	m.PasskeyEnrollmentPrompt = types.BoolValue(p.GetPasskeyEnrollmentPrompt())
	m.Mfa = enumString(p.GetMfa())
	m.MfaTotp = types.BoolValue(p.GetMfaTotp())
	m.MfaPasskey = types.BoolValue(p.GetMfaPasskey())
	m.SignUpsEnabled = types.BoolValue(p.GetSignUpsEnabled())
	m.AutoLinkSocial = types.BoolValue(p.GetAutoLinkSocial())
	m.OneEmailPerUser = types.BoolValue(p.GetOneEmailPerUser())
	m.ReauthenticationWindow = durationValue(p.GetReauthenticationWindow())
	m.SecurityNotices = types.BoolValue(p.GetSecurityNotices())
	m.NewDeviceNotices = types.BoolValue(p.GetNewDeviceNotices())
	m.Etag = types.StringValue(p.GetEtag())
}

func (m signInPolicyModel) changes(prior signInPolicyModel) (*adminv1.SignInPolicy, []string) {
	p := &adminv1.SignInPolicy{}
	var c changes
	if c.check(m.EmailEnabled, prior.EmailEnabled, "email_enabled") {
		p.SetEmailEnabled(m.EmailEnabled.ValueBool())
	}
	if c.check(m.EmailPreset, prior.EmailPreset, "email_preset") {
		p.SetEmailPreset(enumOf[emailauthnv1.EmailPreset](m.EmailPreset.ValueString()))
	}
	if c.check(m.PasswordEnabled, prior.PasswordEnabled, "password_enabled") {
		p.SetPasswordEnabled(m.PasswordEnabled.ValueBool())
	}
	if c.check(m.PasswordMinLength, prior.PasswordMinLength, "password_min_length") {
		p.SetPasswordMinLength(int32(m.PasswordMinLength.ValueInt64()))
	}
	if c.check(m.PasswordBreachCheck, prior.PasswordBreachCheck, "password_breach_check") {
		p.SetPasswordBreachCheck(m.PasswordBreachCheck.ValueBool())
	}
	if c.check(m.PasswordAtSignUp, prior.PasswordAtSignUp, "password_at_sign_up") {
		p.SetPasswordAtSignUp(enumOf[adminv1.PasswordAtSignUp](m.PasswordAtSignUp.ValueString()))
	}
	if c.check(m.PasskeyEnabled, prior.PasskeyEnabled, "passkey_enabled") {
		p.SetPasskeyEnabled(m.PasskeyEnabled.ValueBool())
	}
	if c.check(m.PasskeyRpID, prior.PasskeyRpID, "passkey_rp_id") {
		p.SetPasskeyRpId(m.PasskeyRpID.ValueString())
	}
	if c.check(m.PasskeySatisfiesMfa, prior.PasskeySatisfiesMfa, "passkey_satisfies_mfa") {
		p.SetPasskeySatisfiesMfa(m.PasskeySatisfiesMfa.ValueBool())
	}
	if c.check(m.PasskeyEnrollmentPrompt, prior.PasskeyEnrollmentPrompt, "passkey_enrollment_prompt") {
		p.SetPasskeyEnrollmentPrompt(m.PasskeyEnrollmentPrompt.ValueBool())
	}
	if c.check(m.Mfa, prior.Mfa, "mfa") {
		p.SetMfa(enumOf[emailauthnv1.MfaMode](m.Mfa.ValueString()))
	}
	if c.check(m.MfaTotp, prior.MfaTotp, "mfa_totp") {
		p.SetMfaTotp(m.MfaTotp.ValueBool())
	}
	if c.check(m.MfaPasskey, prior.MfaPasskey, "mfa_passkey") {
		p.SetMfaPasskey(m.MfaPasskey.ValueBool())
	}
	if c.check(m.SignUpsEnabled, prior.SignUpsEnabled, "sign_ups_enabled") {
		p.SetSignUpsEnabled(m.SignUpsEnabled.ValueBool())
	}
	if c.check(m.AutoLinkSocial, prior.AutoLinkSocial, "auto_link_social") {
		p.SetAutoLinkSocial(m.AutoLinkSocial.ValueBool())
	}
	if c.check(m.OneEmailPerUser, prior.OneEmailPerUser, "one_email_per_user") {
		p.SetOneEmailPerUser(m.OneEmailPerUser.ValueBool())
	}
	if c.check(m.ReauthenticationWindow, prior.ReauthenticationWindow, "reauthentication_window") {
		p.SetReauthenticationWindow(duration(m.ReauthenticationWindow))
	}
	if c.check(m.SecurityNotices, prior.SecurityNotices, "security_notices") {
		p.SetSecurityNotices(m.SecurityNotices.ValueBool())
	}
	if c.check(m.NewDeviceNotices, prior.NewDeviceNotices, "new_device_notices") {
		p.SetNewDeviceNotices(m.NewDeviceNotices.ValueBool())
	}
	return p, c.paths
}

func (r *signInPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sign_in_policy"
}

func (r *signInPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "How a project's users sign in: email codes and links, passwords, passkeys, second factors, sign-ups, and security notices. One per project; an attribute left out keeps the instance's value." + resetNote("every field, the passkey relying party ID included,") + " The reset is refused while passkeys are registered under a relying party ID other than the instance's host, or while a user has several addresses.",
		Attributes: map[string]schema.Attribute{
			"id":            idAttribute("projects/{project}/signInPolicy"),
			"project":       projectAttribute(),
			"email_enabled": setting("Sign in with an emailed code or link. The instance defaults it to true."),
			"email_preset": textSetting("What a sign-in email carries: one of `"+joinValues(emailauthnv1.EmailPreset(0).Descriptor())+"`.",
				stringvalidator.OneOf(enumTexts(emailauthnv1.EmailPreset(0).Descriptor())...)),
			"password_enabled":      setting("Sign in with a password."),
			"password_min_length":   numberSetting("A password's least length, 8 to 64. The instance defaults it to 15; a user with a second factor needs only 8.", int64validator.Between(8, 64)),
			"password_breach_check": setting("Check new passwords, and stored ones at sign-in every 30 days, against the Have I Been Pwned range API. Off by default, since it calls a third party."),
			"password_at_sign_up": textSetting("Whether a new user sets a password after proving the address: one of `"+joinValues(adminv1.PasswordAtSignUp(0).Descriptor())+"`.",
				stringvalidator.OneOf(enumTexts(adminv1.PasswordAtSignUp(0).Descriptor())...)),
			"passkey_enabled":           setting("Sign in with a passkey."),
			"passkey_rp_id":             textSetting("The relying party passkeys bind to: the instance's host, or a registrable suffix of it or of an allowed origin. Refused while passkeys exist under another."),
			"passkey_satisfies_mfa":     setting("A passkey with user verification passes MFA alone. The instance defaults it to true."),
			"passkey_enrollment_prompt": setting("Offer a passkey after an email or password sign-in. The instance defaults it to true."),
			"mfa": textSetting("Second factors: one of `"+joinValues(emailauthnv1.MfaMode(0).Descriptor())+"`.",
				stringvalidator.OneOf(enumTexts(emailauthnv1.MfaMode(0).Descriptor())...)),
			"mfa_totp":                setting("An authenticator app counts as a second factor. At least one of `mfa_totp` and `mfa_passkey` while `mfa` is not `off`."),
			"mfa_passkey":             setting("A passkey counts as a second factor."),
			"sign_ups_enabled":        setting("Unknown addresses create users. The instance defaults it to true."),
			"auto_link_social":        setting("A provider-verified address that matches a verified address links without asking. The instance defaults it to true."),
			"one_email_per_user":      setting("A user has exactly one address, and changing it replaces the old one. The instance defaults it to true, and refuses to turn it on while a user has several."),
			"reauthentication_window": durationAttribute("How recent a sign-in sensitive self-service needs, 1 minute to 24 hours. The instance defaults it to 10 minutes."),
			"security_notices":        setting("Email users when a password, address, or factor changes. The instance defaults it to true."),
			"new_device_notices":      setting("Email users on a sign-in from a device not seen in 90 days. The instance defaults it to false."),
			"etag":                    etagAttribute("policy"),
		},
	}
}

func (r *signInPolicyResource) get(ctx context.Context, name string) (*adminv1.SignInPolicy, error) {
	got, err := client.Call(ctx, r.client.SignInPolicies.GetSignInPolicy, adminv1.GetSignInPolicyRequest_builder{Name: proto.String(name)}.Build())
	return got.GetSignInPolicy(), err
}

func (r *signInPolicyResource) apply(ctx context.Context, plan, prior signInPolicyModel) (*adminv1.SignInPolicy, error) {
	update, paths := plan.changes(prior)
	if len(paths) == 0 {
		return nil, nil
	}
	update.SetName(prior.ID.ValueString())
	update.SetEtag(prior.Etag.ValueString())
	updated, err := client.Call(ctx, r.client.SignInPolicies.UpdateSignInPolicy, adminv1.UpdateSignInPolicyRequest_builder{SignInPolicy: update, UpdateMask: mask(paths)}.Build())
	return updated.GetSignInPolicy(), err
}

func (r *signInPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan signInPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.get(ctx, plan.Project.ValueString()+"/signInPolicy")
	if err != nil {
		failed(&resp.Diagnostics, "Reading the sign-in policy", err)
		return
	}
	var state signInPolicyModel
	state.fill(current)
	updated, err := r.apply(ctx, plan, state)
	if err != nil {
		failed(&resp.Diagnostics, "Updating the sign-in policy", err)
		return
	}
	if updated != nil {
		state.fill(updated)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *signInPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state signInPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.get(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Reading the sign-in policy", err)
		return
	}
	state.fill(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *signInPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state signInPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	updated, err := r.apply(ctx, plan, state)
	if err != nil {
		failed(&resp.Diagnostics, "Updating the sign-in policy", err)
		return
	}
	if updated != nil {
		plan.fill(updated)
	} else {
		plan.Etag = state.Etag
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *signInPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state signInPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.SignInPolicies.ResetSignInPolicy, adminv1.ResetSignInPolicyRequest_builder{
		Name: proto.String(state.ID.ValueString()),
		Etag: proto.String(state.Etag.ValueString()),
	}.Build())
	if reason, _ := client.Reason(err); reason == "PASSKEY_RP_ID_IN_USE" {
		resp.Diagnostics.AddError("Resetting the sign-in policy",
			"A reset would move the passkey relying party ID back to the instance's host, and passkeys registered under the current one would stop working, so the instance refused it. Remove those passkeys first, or stop managing the policy without a reset with terraform state rm.\n\n"+err.Error())
		return
	}
	if reason, _ := client.Reason(err); reason == "ONE_EMAIL_PER_USER" {
		resp.Diagnostics.AddError("Resetting the sign-in policy",
			"A reset would hold each user to one address, and some users have several, so the instance refused it. Remove their other addresses first, or stop managing the policy without a reset with terraform state rm.\n\n"+err.Error())
		return
	}
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Resetting the sign-in policy", err)
	}
}

func (r *signInPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, signInPolicyName, "projects/{project}/signInPolicy", req, resp)
}
