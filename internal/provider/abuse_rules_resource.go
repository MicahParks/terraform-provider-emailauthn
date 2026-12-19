package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
	emailauthnv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/v1"
)

var (
	_ resource.ResourceWithConfigure        = (*abuseRulesResource)(nil)
	_ resource.ResourceWithImportState      = (*abuseRulesResource)(nil)
	_ resource.ResourceWithConfigValidators = (*abuseRulesResource)(nil)

	abuseRulesName = childPattern("abuseRules")
)

type abuseRulesResource struct {
	resourceBase
}

func newAbuseRulesResource() resource.Resource {
	return &abuseRulesResource{}
}

type abuseRulesModel struct {
	ID                        types.String `tfsdk:"id"`
	Project                   types.String `tfsdk:"project"`
	ChallengesPerEmailPerHour types.Int64  `tfsdk:"challenges_per_email_per_hour"`
	ChallengesPerIPPerHour    types.Int64  `tfsdk:"challenges_per_ip_per_hour"`
	FailedSignInsPerIPPerHour types.Int64  `tfsdk:"failed_sign_ins_per_ip_per_hour"`
	AllowedEmailDomains       types.Set    `tfsdk:"allowed_email_domains"`
	BlockedEmailDomains       types.Set    `tfsdk:"blocked_email_domains"`
	BlockDisposableEmails     types.Bool   `tfsdk:"block_disposable_emails"`
	CaptchaProvider           types.String `tfsdk:"captcha_provider"`
	CaptchaSiteKey            types.String `tfsdk:"captcha_site_key"`
	CaptchaSecret             types.String `tfsdk:"captcha_secret"`
	Etag                      types.String `tfsdk:"etag"`
}

func (m *abuseRulesModel) fill(a *adminv1.AbuseRules) {
	m.ID = types.StringValue(a.GetName())
	m.Project = types.StringValue(projectOf(a.GetName()))
	m.ChallengesPerEmailPerHour = types.Int64Value(int64(a.GetChallengesPerEmailPerHour()))
	m.ChallengesPerIPPerHour = types.Int64Value(int64(a.GetChallengesPerIpPerHour()))
	m.FailedSignInsPerIPPerHour = types.Int64Value(int64(a.GetFailedSignInsPerIpPerHour()))
	m.AllowedEmailDomains = stringSet(a.GetAllowedEmailDomains())
	m.BlockedEmailDomains = stringSet(a.GetBlockedEmailDomains())
	m.BlockDisposableEmails = types.BoolValue(a.GetBlockDisposableEmails())
	m.CaptchaProvider = enumString(a.GetCaptchaProvider())
	m.CaptchaSiteKey = types.StringValue(a.GetCaptchaSiteKey())
	m.CaptchaSecret = keptHintedSecret(m.CaptchaSecret, a.GetCaptchaSecretSet(), a.GetCaptchaSecretHint())
	m.Etag = types.StringValue(a.GetEtag())
}

func (m abuseRulesModel) changes(prior abuseRulesModel) (*adminv1.AbuseRules, []string) {
	a := &adminv1.AbuseRules{}
	var c changes
	if c.check(m.ChallengesPerEmailPerHour, prior.ChallengesPerEmailPerHour, "challenges_per_email_per_hour") {
		a.SetChallengesPerEmailPerHour(int32(m.ChallengesPerEmailPerHour.ValueInt64()))
	}
	if c.check(m.ChallengesPerIPPerHour, prior.ChallengesPerIPPerHour, "challenges_per_ip_per_hour") {
		a.SetChallengesPerIpPerHour(int32(m.ChallengesPerIPPerHour.ValueInt64()))
	}
	if c.check(m.FailedSignInsPerIPPerHour, prior.FailedSignInsPerIPPerHour, "failed_sign_ins_per_ip_per_hour") {
		a.SetFailedSignInsPerIpPerHour(int32(m.FailedSignInsPerIPPerHour.ValueInt64()))
	}
	if c.check(m.AllowedEmailDomains, prior.AllowedEmailDomains, "allowed_email_domains") {
		a.SetAllowedEmailDomains(setStrings(m.AllowedEmailDomains))
	}
	if c.check(m.BlockedEmailDomains, prior.BlockedEmailDomains, "blocked_email_domains") {
		a.SetBlockedEmailDomains(setStrings(m.BlockedEmailDomains))
	}
	if c.check(m.BlockDisposableEmails, prior.BlockDisposableEmails, "block_disposable_emails") {
		a.SetBlockDisposableEmails(m.BlockDisposableEmails.ValueBool())
	}
	moved := c.check(m.CaptchaProvider, prior.CaptchaProvider, "captcha_provider")
	if moved {
		a.SetCaptchaProvider(enumOf[emailauthnv1.CaptchaProvider](m.CaptchaProvider.ValueString()))
	}
	if c.check(m.CaptchaSiteKey, prior.CaptchaSiteKey, "captcha_site_key") {
		a.SetCaptchaSiteKey(m.CaptchaSiteKey.ValueString())
	}
	secret := c.check(m.CaptchaSecret, prior.CaptchaSecret, "captcha_secret")
	if moved && !secret && known(m.CaptchaSecret) {
		c.paths = append(c.paths, "captcha_secret")
		secret = true
	}
	if secret {
		a.SetCaptchaSecret(m.CaptchaSecret.ValueString())
	}
	return a, c.paths
}

func domainSetting(description string) schema.SetAttribute {
	return schema.SetAttribute{
		ElementType:         types.StringType,
		Optional:            true,
		Computed:            true,
		MarkdownDescription: description + " Lowercase domains with no @, at most 200.",
		PlanModifiers:       []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
		Validators:          []validator.Set{setvalidator.SizeAtMost(200), setvalidator.ValueStringsAre(domainValidator())},
	}
}

func (r *abuseRulesResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_abuse_rules"
}

func (r *abuseRulesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	hourly := int64validator.Between(0, 10000)
	resp.Schema = schema.Schema{
		MarkdownDescription: "What a project refuses before it sends an email or checks a credential: hourly limits, domain rules, disposable addresses, and a CAPTCHA. One per project; an attribute left out keeps the instance's value." + resetNote("every limit and domain rule, turns CAPTCHA off, and drops its secret,"),
		Attributes: map[string]schema.Attribute{
			"id":                              idAttribute("projects/{project}/abuseRules"),
			"project":                         projectAttribute(),
			"challenges_per_email_per_hour":   numberSetting("Emails one address may be sent per hour, 1 to 10000, or 0 for no limit. The instance defaults it to 5.", hourly),
			"challenges_per_ip_per_hour":      numberSetting("Emails one IP address may request per hour, 1 to 10000, or 0 for no limit. The instance defaults it to 30.", hourly),
			"failed_sign_ins_per_ip_per_hour": numberSetting("Failed passwords, codes, and second factors one IP address may submit per hour across the project, 1 to 10000, or 0 for no limit. The instance defaults it to 100.", hourly),
			"allowed_email_domains":           domainSetting("When not empty, only addresses at these domains may sign in by email."),
			"blocked_email_domains":           domainSetting("Addresses at these domains may not sign in by email."),
			"block_disposable_emails":         setting("Refuse addresses at known disposable-email domains."),
			"captcha_provider": textSetting("The CAPTCHA that publishable-key and hosted-page flows must carry: one of `"+joinValues(emailauthnv1.CaptchaProvider(0).Descriptor())+"`. Any but `none` needs `captcha_site_key` and `captcha_secret`; `none` clears the secret.",
				stringvalidator.OneOf(enumTexts(emailauthnv1.CaptchaProvider(0).Descriptor())...)),
			"captcha_site_key": textSetting("The CAPTCHA's site key, shown to browsers.", stringvalidator.LengthAtMost(500)),
			"captcha_secret":   secretAttribute(false, "The CAPTCHA's secret key, which the instance seals. Set it with `captcha_provider`, and leave it out for `none`, which holds no secret."),
			"etag":             etagAttribute("rules"),
		},
	}
}

func (r *abuseRulesResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{captchaFit{}}
}

// captchaFit refuses a CAPTCHA secret without a provider to use it: the instance drops a secret when
// the provider is none, and the apply would end with state that does not match the plan.
type captchaFit struct{}

func (captchaFit) Description(context.Context) string {
	return "captcha_secret is set only with a captcha_provider other than none"
}

func (v captchaFit) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (captchaFit) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var provider, secret types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("captcha_provider"), &provider)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("captcha_secret"), &secret)...)
	if secret.IsNull() || provider.IsUnknown() || (!provider.IsNull() && provider.ValueString() != "none") {
		return
	}
	resp.Diagnostics.AddAttributeError(path.Root("captcha_secret"), "Secret without a CAPTCHA",
		"captcha_secret belongs to captcha_provider: set captcha_provider to the CAPTCHA the secret is for, or leave captcha_secret out.")
}

func (r *abuseRulesResource) get(ctx context.Context, name string) (*adminv1.AbuseRules, error) {
	got, err := client.Call(ctx, r.client.AbuseRules.GetAbuseRules, adminv1.GetAbuseRulesRequest_builder{Name: proto.String(name)}.Build())
	return got.GetAbuseRules(), err
}

func (r *abuseRulesResource) apply(ctx context.Context, plan, prior abuseRulesModel) (*adminv1.AbuseRules, error) {
	update, paths := plan.changes(prior)
	if len(paths) == 0 {
		return nil, nil
	}
	update.SetName(prior.ID.ValueString())
	update.SetEtag(prior.Etag.ValueString())
	updated, err := client.Call(ctx, r.client.AbuseRules.UpdateAbuseRules, adminv1.UpdateAbuseRulesRequest_builder{AbuseRules: update, UpdateMask: mask(paths)}.Build())
	return updated.GetAbuseRules(), err
}

func (r *abuseRulesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan abuseRulesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.get(ctx, plan.Project.ValueString()+"/abuseRules")
	if err != nil {
		failed(&resp.Diagnostics, "Reading the abuse rules", err)
		return
	}
	state := abuseRulesModel{CaptchaSecret: types.StringNull()}
	state.fill(current)
	updated, err := r.apply(ctx, plan, state)
	if err != nil {
		failed(&resp.Diagnostics, "Updating the abuse rules", err)
		return
	}
	state.CaptchaSecret = plan.CaptchaSecret
	if updated != nil {
		state.fill(updated)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *abuseRulesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state abuseRulesModel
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
		failed(&resp.Diagnostics, "Reading the abuse rules", err)
		return
	}
	state.fill(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *abuseRulesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state abuseRulesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	updated, err := r.apply(ctx, plan, state)
	if err != nil {
		failed(&resp.Diagnostics, "Updating the abuse rules", err)
		return
	}
	if updated != nil {
		plan.fill(updated)
	} else {
		plan.Etag = state.Etag
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *abuseRulesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state abuseRulesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.AbuseRules.ResetAbuseRules, adminv1.ResetAbuseRulesRequest_builder{
		Name: proto.String(state.ID.ValueString()),
		Etag: proto.String(state.Etag.ValueString()),
	}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Resetting the abuse rules", err)
	}
}

func (r *abuseRulesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, abuseRulesName, "projects/{project}/abuseRules", req, resp)
}
