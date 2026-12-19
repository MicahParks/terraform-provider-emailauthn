package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

var (
	_ resource.ResourceWithConfigure   = (*emailProviderResource)(nil)
	_ resource.ResourceWithImportState = (*emailProviderResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*emailProviderResource)(nil)

	emailProviderName = childPattern("emailProvider")
	providerKinds     = []string{"resend", "ses", "mailgun", "sendgrid", "postmark", "smtp"}
)

// smtpPasswordKey is the private state key that records whether the instance holds an SMTP
// password, which Terraform cannot read back.
const smtpPasswordKey = "smtp_password_set"

type emailProviderResource struct {
	resourceBase
}

func newEmailProviderResource() resource.Resource {
	return &emailProviderResource{}
}

type resendModel struct {
	ApiKey        types.String `tfsdk:"api_key"`
	WebhookSecret types.String `tfsdk:"webhook_secret"`
}

type sesModel struct {
	Region           types.String `tfsdk:"region"`
	AccessKeyID      types.String `tfsdk:"access_key_id"`
	SecretAccessKey  types.String `tfsdk:"secret_access_key"`
	ConfigurationSet types.String `tfsdk:"configuration_set"`
	SnsTopicARN      types.String `tfsdk:"sns_topic_arn"`
}

type mailgunModel struct {
	ApiKey            types.String `tfsdk:"api_key"`
	Domain            types.String `tfsdk:"domain"`
	Region            types.String `tfsdk:"region"`
	WebhookSigningKey types.String `tfsdk:"webhook_signing_key"`
}

type sendgridModel struct {
	ApiKey           types.String `tfsdk:"api_key"`
	WebhookPublicKey types.String `tfsdk:"webhook_public_key"`
}

type postmarkModel struct {
	ServerToken     types.String `tfsdk:"server_token"`
	MessageStream   types.String `tfsdk:"message_stream"`
	WebhookUsername types.String `tfsdk:"webhook_username"`
	WebhookPassword types.String `tfsdk:"webhook_password"`
}

type smtpModel struct {
	Host     types.String `tfsdk:"host"`
	Port     types.Int64  `tfsdk:"port"`
	Username types.String `tfsdk:"username"`
	Password types.String `tfsdk:"password"`
	Security types.String `tfsdk:"security"`
}

type emailProviderModel struct {
	ID          types.String   `tfsdk:"id"`
	Project     types.String   `tfsdk:"project"`
	FromAddress types.String   `tfsdk:"from_address"`
	FromName    types.String   `tfsdk:"from_name"`
	ReplyTo     types.String   `tfsdk:"reply_to"`
	Resend      *resendModel   `tfsdk:"resend"`
	Ses         *sesModel      `tfsdk:"ses"`
	Mailgun     *mailgunModel  `tfsdk:"mailgun"`
	Sendgrid    *sendgridModel `tfsdk:"sendgrid"`
	Postmark    *postmarkModel `tfsdk:"postmark"`
	Smtp        *smtpModel     `tfsdk:"smtp"`
	WebhookURI  types.String   `tfsdk:"webhook_uri"`
	Etag        types.String   `tfsdk:"etag"`
}

func (m emailProviderModel) message() *adminv1.EmailProvider {
	p := adminv1.EmailProvider_builder{
		Name:        proto.String(m.Project.ValueString() + "/emailProvider"),
		FromAddress: proto.String(m.FromAddress.ValueString()),
		FromName:    proto.String(m.FromName.ValueString()),
		ReplyTo:     proto.String(m.ReplyTo.ValueString()),
	}.Build()
	switch {
	case m.Resend != nil:
		p.SetResend(adminv1.ResendConfig_builder{
			ApiKey:        proto.String(m.Resend.ApiKey.ValueString()),
			WebhookSecret: proto.String(m.Resend.WebhookSecret.ValueString()),
		}.Build())
	case m.Ses != nil:
		p.SetSes(adminv1.SesConfig_builder{
			Region:           proto.String(m.Ses.Region.ValueString()),
			AccessKeyId:      proto.String(m.Ses.AccessKeyID.ValueString()),
			SecretAccessKey:  proto.String(m.Ses.SecretAccessKey.ValueString()),
			ConfigurationSet: proto.String(m.Ses.ConfigurationSet.ValueString()),
			SnsTopicArn:      proto.String(m.Ses.SnsTopicARN.ValueString()),
		}.Build())
	case m.Mailgun != nil:
		p.SetMailgun(adminv1.MailgunConfig_builder{
			ApiKey:            proto.String(m.Mailgun.ApiKey.ValueString()),
			Domain:            proto.String(m.Mailgun.Domain.ValueString()),
			Region:            enumOf[adminv1.MailgunRegion](m.Mailgun.Region.ValueString()).Enum(),
			WebhookSigningKey: proto.String(m.Mailgun.WebhookSigningKey.ValueString()),
		}.Build())
	case m.Sendgrid != nil:
		p.SetSendgrid(adminv1.SendgridConfig_builder{
			ApiKey:           proto.String(m.Sendgrid.ApiKey.ValueString()),
			WebhookPublicKey: proto.String(m.Sendgrid.WebhookPublicKey.ValueString()),
		}.Build())
	case m.Postmark != nil:
		p.SetPostmark(adminv1.PostmarkConfig_builder{
			ServerToken:     proto.String(m.Postmark.ServerToken.ValueString()),
			MessageStream:   proto.String(m.Postmark.MessageStream.ValueString()),
			WebhookUsername: proto.String(m.Postmark.WebhookUsername.ValueString()),
			WebhookPassword: proto.String(m.Postmark.WebhookPassword.ValueString()),
		}.Build())
	case m.Smtp != nil:
		p.SetSmtp(adminv1.SmtpConfig_builder{
			Host:     proto.String(m.Smtp.Host.ValueString()),
			Port:     proto.Int32(int32(m.Smtp.Port.ValueInt64())),
			Username: proto.String(m.Smtp.Username.ValueString()),
			Password: proto.String(m.Smtp.Password.ValueString()),
			Security: enumOf[adminv1.SmtpSecurity](m.Smtp.Security.ValueString()).Enum(),
		}.Build())
	}
	return p
}

// kind names the provider the model configures and lists its fields by their update_mask paths
// within it, secrets included.
func (m emailProviderModel) kind() (string, []providerField) {
	switch {
	case m.Resend != nil:
		return "resend", []providerField{{"api_key", m.Resend.ApiKey}, {"webhook_secret", m.Resend.WebhookSecret}}
	case m.Ses != nil:
		return "ses", []providerField{{"region", m.Ses.Region}, {"access_key_id", m.Ses.AccessKeyID}, {"secret_access_key", m.Ses.SecretAccessKey}, {"configuration_set", m.Ses.ConfigurationSet}, {"sns_topic_arn", m.Ses.SnsTopicARN}}
	case m.Mailgun != nil:
		return "mailgun", []providerField{{"api_key", m.Mailgun.ApiKey}, {"domain", m.Mailgun.Domain}, {"region", m.Mailgun.Region}, {"webhook_signing_key", m.Mailgun.WebhookSigningKey}}
	case m.Sendgrid != nil:
		return "sendgrid", []providerField{{"api_key", m.Sendgrid.ApiKey}, {"webhook_public_key", m.Sendgrid.WebhookPublicKey}}
	case m.Postmark != nil:
		return "postmark", []providerField{{"server_token", m.Postmark.ServerToken}, {"message_stream", m.Postmark.MessageStream}, {"webhook_username", m.Postmark.WebhookUsername}, {"webhook_password", m.Postmark.WebhookPassword}}
	case m.Smtp != nil:
		return "smtp", []providerField{{"host", m.Smtp.Host}, {"port", m.Smtp.Port}, {"username", m.Smtp.Username}, {"password", m.Smtp.Password}, {"security", m.Smtp.Security}}
	}
	return "", nil
}

type providerField struct {
	name  string
	value attr.Value
}

// changes returns the update_mask paths that turn prior into m: the kind alone when it changes,
// which replaces the whole configuration, else each field that differs. An optional secret the
// configuration no longer sets is masked too, which clears it, and an SMTP login moving to another
// server sends its password with it, as the instance requires.
func (m emailProviderModel) changes(prior emailProviderModel) []string {
	var c changes
	c.check(m.FromAddress, prior.FromAddress, "from_address")
	c.check(m.FromName, prior.FromName, "from_name")
	c.check(m.ReplyTo, prior.ReplyTo, "reply_to")
	kind, fields := m.kind()
	priorKind, priorFields := prior.kind()
	if kind != priorKind {
		return append(c.paths, kind)
	}
	for i, f := range fields {
		was := priorFields[i].value
		cleared := f.value.IsNull() && known(was) && !was.Equal(types.StringValue(""))
		if differs(f.value, was) || cleared {
			c.paths = append(c.paths, kind+"."+f.name)
		}
	}
	if kind == "smtp" && smtpMoves(*m.Smtp, *prior.Smtp) && !slices.Contains(c.paths, "smtp.password") &&
		(known(m.Smtp.Password) || m.Smtp.Username.ValueString() == "") {
		c.paths = append(c.paths, "smtp.password")
	}
	return c.paths
}

// smtpMoves reports whether the plan points the SMTP login at another server: a changed host
// (compared without case, as the instance does), port, or security.
func smtpMoves(plan, prior smtpModel) bool {
	host := known(plan.Host) && !strings.EqualFold(plan.Host.ValueString(), prior.Host.ValueString())
	return host || differs(plan.Port, prior.Port) || differs(plan.Security, prior.Security)
}

// smtpPasswordMissing reports whether the plan moves the SMTP login to another server while the
// instance holds a password Terraform has none of to send: the configuration sets none, the state
// holds none to clear, and a username keeps the password in use. The instance refuses that change.
func smtpPasswordMissing(plan, prior smtpModel, stored bool) bool {
	return stored && smtpMoves(plan, prior) && plan.Password.IsNull() && prior.Password.IsNull() &&
		known(plan.Username) && plan.Username.ValueString() != ""
}

// fill writes what the instance holds. A sending key the kind requires is always set, an SES secret
// exactly when there is an access key ID; each secret is kept from state while its hint, or its set
// flag where there is no hint, agrees. The instance hides the webhook URI below Admin, so an empty
// one keeps the URI last read.
func (m *emailProviderModel) fill(p *adminv1.EmailProvider) {
	prior := *m
	m.ID = types.StringValue(p.GetName())
	m.Project = types.StringValue(projectOf(p.GetName()))
	m.FromAddress = types.StringValue(p.GetFromAddress())
	m.FromName = types.StringValue(p.GetFromName())
	m.ReplyTo = types.StringValue(p.GetReplyTo())
	if uri := p.GetWebhookUri(); uri != "" || !known(prior.WebhookURI) {
		m.WebhookURI = types.StringValue(uri)
	}
	m.Etag = types.StringValue(p.GetEtag())
	m.Resend, m.Ses, m.Mailgun, m.Sendgrid, m.Postmark, m.Smtp = nil, nil, nil, nil, nil, nil
	switch {
	case p.HasResend():
		c, was := p.GetResend(), prior.Resend
		if was == nil {
			was = &resendModel{}
		}
		m.Resend = &resendModel{
			ApiKey:        keptHintedSecret(was.ApiKey, true, c.GetApiKeyHint()),
			WebhookSecret: keptHintedSecret(was.WebhookSecret, c.GetWebhookSecretSet(), c.GetWebhookSecretHint()),
		}
	case p.HasSes():
		c, was := p.GetSes(), prior.Ses
		if was == nil {
			was = &sesModel{}
		}
		m.Ses = &sesModel{
			Region:           types.StringValue(c.GetRegion()),
			AccessKeyID:      types.StringValue(c.GetAccessKeyId()),
			SecretAccessKey:  keptHintedSecret(was.SecretAccessKey, c.GetAccessKeyId() != "", c.GetSecretAccessKeyHint()),
			ConfigurationSet: types.StringValue(c.GetConfigurationSet()),
			SnsTopicARN:      types.StringValue(c.GetSnsTopicArn()),
		}
	case p.HasMailgun():
		c, was := p.GetMailgun(), prior.Mailgun
		if was == nil {
			was = &mailgunModel{}
		}
		m.Mailgun = &mailgunModel{
			ApiKey:            keptHintedSecret(was.ApiKey, true, c.GetApiKeyHint()),
			Domain:            types.StringValue(c.GetDomain()),
			Region:            enumString(c.GetRegion()),
			WebhookSigningKey: keptHintedSecret(was.WebhookSigningKey, c.GetWebhookSigningKeySet(), c.GetWebhookSigningKeyHint()),
		}
	case p.HasSendgrid():
		c, was := p.GetSendgrid(), prior.Sendgrid
		if was == nil {
			was = &sendgridModel{}
		}
		m.Sendgrid = &sendgridModel{
			ApiKey:           keptHintedSecret(was.ApiKey, true, c.GetApiKeyHint()),
			WebhookPublicKey: keptHintedSecret(was.WebhookPublicKey, c.GetWebhookPublicKeySet(), c.GetWebhookPublicKeyHint()),
		}
	case p.HasPostmark():
		c, was := p.GetPostmark(), prior.Postmark
		if was == nil {
			was = &postmarkModel{}
		}
		m.Postmark = &postmarkModel{
			ServerToken:     keptHintedSecret(was.ServerToken, true, c.GetServerTokenHint()),
			MessageStream:   types.StringValue(c.GetMessageStream()),
			WebhookUsername: types.StringValue(c.GetWebhookUsername()),
			WebhookPassword: keptHintedSecret(was.WebhookPassword, c.GetWebhookPasswordSet(), c.GetWebhookPasswordHint()),
		}
	case p.HasSmtp():
		c, was := p.GetSmtp(), prior.Smtp
		if was == nil {
			was = &smtpModel{}
		}
		m.Smtp = &smtpModel{
			Host:     types.StringValue(c.GetHost()),
			Port:     types.Int64Value(int64(c.GetPort())),
			Username: types.StringValue(c.GetUsername()),
			Password: keptSecret(was.Password, c.GetPasswordSet()),
			Security: enumString(c.GetSecurity()),
		}
	}
}

func secretAttribute(required bool, description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Required:            required,
		Optional:            !required,
		Sensitive:           true,
		MarkdownDescription: description + " Write-only at the instance: it is never read back, so Terraform keeps the value it sent and notices a change made outside by the instance's hint (its last four characters, none for a secret shorter than 12) where the instance gives one, otherwise only by its being cleared.",
		Validators:          append([]validator.String{stringvalidator.LengthAtLeast(1)}, validators...),
	}
}

func plainSetting(description, fallback string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		Computed:            true,
		Default:             stringdefault.StaticString(fallback),
		MarkdownDescription: description,
		Validators:          validators,
	}
}

func requiredString(description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{Required: true, MarkdownDescription: description, Validators: validators}
}

func kindBlock(description string, attributes map[string]schema.Attribute) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: description + " Exactly one provider is set.",
		Attributes:          attributes,
	}
}

func (r *emailProviderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_provider"
}

func (r *emailProviderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The customer's own sending account for a project. Without one, the project's email is captured in its email log instead of sent. One per project: creating it replaces whatever provider the project had, and destroying it deletes the provider, so the project captures email again. An update writes only the fields that change, and removing an optional secret from the configuration clears it at the instance.",
		Attributes: map[string]schema.Attribute{
			"id":           idAttribute("projects/{project}/emailProvider"),
			"project":      projectAttribute(),
			"from_address": requiredString("The address email is sent from, on a domain the provider has verified.", trimmedValidator()),
			"from_name":    plainSetting("The name shown beside the from address.", ""),
			"reply_to":     plainSetting("Where replies go. Empty sends them to the from address.", ""),
			"webhook_uri": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Where the provider posts delivery events; register it with the provider. The URL holds a token, so the instance shows it only to a project Admin or above: read below Admin, it keeps the URL last read.",
				PlanModifiers:       []planmodifier.String{keptWebhookURI{}},
			},
			"etag": etagAttribute("email provider"),
			"resend": kindBlock("Resend.", map[string]schema.Attribute{
				"api_key":        secretAttribute(true, "The Resend API key."),
				"webhook_secret": secretAttribute(false, "The delivery webhook's signing secret, `whsec_…`."),
			}),
			"ses": kindBlock("Amazon SES.", map[string]schema.Attribute{
				"region":            requiredString("The AWS region, such as `us-east-1`."),
				"access_key_id":     requiredString("The IAM access key ID. A project sends with its own AWS keys, never those of the host the instance runs on.", trimmedValidator()),
				"secret_access_key": secretAttribute(true, "The IAM secret access key."),
				"configuration_set": plainSetting("The configuration set whose SNS destination posts to `webhook_uri`.", ""),
				"sns_topic_arn": plainSetting("The SNS topic that posts to `webhook_uri`, such as `arn:aws:sns:us-east-1:123456789012:emailauthn`. The instance refuses delivery events from any other topic, and every delivery event while it is empty.", "",
					stringvalidator.Any(stringvalidator.OneOf(""), stringvalidator.RegexMatches(snsTopicARN, "must be an SNS topic's ARN, arn:aws:sns:{region}:{account}:{name}, such as arn:aws:sns:us-east-1:123456789012:emailauthn"))),
			}),
			"mailgun": kindBlock("Mailgun.", map[string]schema.Attribute{
				"api_key":             secretAttribute(true, "The Mailgun API key."),
				"domain":              requiredString("The sending domain."),
				"region":              plainSetting("`us` or `eu`.", "us", stringvalidator.OneOf(enumTexts(adminv1.MailgunRegion(0).Descriptor())...)),
				"webhook_signing_key": secretAttribute(false, "The webhook signing key."),
			}),
			"sendgrid": kindBlock("SendGrid.", map[string]schema.Attribute{
				"api_key":            secretAttribute(true, "The SendGrid API key."),
				"webhook_public_key": secretAttribute(false, "The signed event webhook's verification key."),
			}),
			"postmark": kindBlock("Postmark.", map[string]schema.Attribute{
				"server_token":   secretAttribute(true, "The server API token."),
				"message_stream": plainSetting("The message stream.", "outbound"),
				"webhook_username": plainSetting("The HTTP Basic username set on the Postmark webhook, with `webhook_password`; no colon. The instance refuses delivery events without these credentials, and every delivery event while none are set.", "",
					stringvalidator.RegexMatches(noColon, "must not contain a colon")),
				"webhook_password": secretAttribute(false, "The HTTP Basic password set on the Postmark webhook, at least 16 characters, with `webhook_username`.",
					stringvalidator.UTF8LengthAtLeast(webhookPasswordMinLength)),
			}),
			"smtp": kindBlock("Any SMTP server.", map[string]schema.Attribute{
				"host": requiredString("The server's host name."),
				"port": schema.Int64Attribute{
					Required:            true,
					MarkdownDescription: "The server's port, such as 587.",
					Validators:          []validator.Int64{int64validator.Between(1, 65535)},
				},
				"username": plainSetting("The login. Empty sends without one.", ""),
				"password": secretAttribute(false, "The password, set with `username`. The instance refuses a change to `host`, `port`, or `security` unless the password comes with it, so Terraform sends it with such a change, and fails the plan for one while the instance holds a password the configuration does not set."),
				"security": plainSetting("`starttls`, `tls`, or `none`.", "starttls", stringvalidator.OneOf(enumTexts(adminv1.SmtpSecurity(0).Descriptor())...)),
			}),
		},
	}
}

// keptWebhookURI plans the state's webhook URI while it has one, since it changes only when the
// provider is created; an empty one, read below Admin, is left unknown so an apply can fill it.
type keptWebhookURI struct{}

func (keptWebhookURI) Description(context.Context) string {
	return "keeps the webhook URI from state once it is known"
}

func (m keptWebhookURI) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keptWebhookURI) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.StateValue.ValueString() == "" || !req.PlanValue.IsUnknown() {
		return
	}
	resp.PlanValue = req.StateValue
}

func (r *emailProviderResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	var kinds []path.Expression
	for _, kind := range providerKinds {
		kinds = append(kinds, path.MatchRoot(kind))
	}
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(kinds...),
		credentialPair{kind: "smtp", login: "username", secret: "password"},
		credentialPair{kind: "postmark", login: "webhook_username", secret: "webhook_password", loginNeedsSecret: true},
	}
}

// credentialPair refuses a secret configured without the login it belongs to, which the instance
// would refuse at apply or store unused, and, where the login needs it, a login without its secret,
// which the instance refuses.
type credentialPair struct {
	kind, login, secret string
	loginNeedsSecret    bool
}

func (v credentialPair) Description(context.Context) string {
	if v.loginNeedsSecret {
		return v.kind + "." + v.login + " and " + v.kind + "." + v.secret + " are set together"
	}
	return v.kind + "." + v.secret + " is set only with a non-empty " + v.kind + "." + v.login
}

func (v credentialPair) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v credentialPair) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var secret, login types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(v.kind).AtName(v.secret), &secret)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(v.kind).AtName(v.login), &login)...)
	if login.IsUnknown() {
		return
	}
	switch {
	case !secret.IsNull() && login.ValueString() == "":
		resp.Diagnostics.AddAttributeError(path.Root(v.kind).AtName(v.secret), "Secret without "+v.login,
			fmt.Sprintf("%s.%s belongs to %s.%s: set %s too, or leave both out.", v.kind, v.secret, v.kind, v.login, v.login))
	case v.loginNeedsSecret && secret.IsNull() && login.ValueString() != "":
		resp.Diagnostics.AddAttributeError(path.Root(v.kind).AtName(v.secret), "Missing "+v.secret,
			fmt.Sprintf("%s.%s needs %s.%s: set %s too, or leave both out.", v.kind, v.login, v.kind, v.secret, v.secret))
	}
}

// ModifyPlan refuses, before anything is written, an SMTP host, port, or security change the
// instance would refuse: it holds a password, recorded in private state since Terraform cannot read
// it back, and the configuration sets none to send with the change.
func (r *emailProviderResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var planned, prior types.Object
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("smtp"), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("smtp"), &prior)...)
	stored, diags := req.Private.GetKey(ctx, smtpPasswordKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || !known(planned) || !known(prior) {
		return
	}
	var plan, state smtpModel
	resp.Diagnostics.Append(planned.As(ctx, &plan, basetypes.ObjectAsOptions{})...)
	resp.Diagnostics.Append(prior.As(ctx, &state, basetypes.ObjectAsOptions{})...)
	if resp.Diagnostics.HasError() || !smtpPasswordMissing(plan, state, string(stored) == "true") {
		return
	}
	resp.Diagnostics.AddAttributeError(path.Root("smtp").AtName("password"), "SMTP password required",
		"The instance holds an SMTP password that Terraform does not know, and it refuses a change to smtp.host, smtp.port, or smtp.security "+
			"unless smtp.password is sent with it, so a stored password never reaches a server it was not entered for. "+
			"Set smtp.password in the configuration, or set smtp.username to \"\" to send without a login.")
}

// rememberSmtpPassword records in private state whether the instance holds an SMTP password, for
// ModifyPlan.
func rememberSmtpPassword(ctx context.Context, private interface {
	SetKey(context.Context, string, []byte) diag.Diagnostics
}, p *adminv1.EmailProvider, diags *diag.Diagnostics) {
	var value []byte
	if p.GetSmtp().GetPasswordSet() {
		value = []byte("true")
	}
	diags.Append(private.SetKey(ctx, smtpPasswordKey, value)...)
}

func (r *emailProviderResource) write(ctx context.Context, plan emailProviderModel, etag string, paths []string, diags *diag.Diagnostics) (*emailProviderModel, *adminv1.EmailProvider) {
	provider := plan.message()
	provider.SetEtag(etag)
	updated, err := client.Call(ctx, r.client.EmailProviders.UpdateEmailProvider, adminv1.UpdateEmailProviderRequest_builder{
		EmailProvider: provider,
		UpdateMask:    mask(paths),
	}.Build())
	if err != nil {
		failed(diags, "Writing the email provider", err)
		return nil, nil
	}
	state := plan
	state.fill(updated.GetEmailProvider())
	return &state, updated.GetEmailProvider()
}

// Create replaces whatever provider the project has with the configured one: the kind's path in
// the mask writes its whole configuration, so a secret left out is cleared rather than kept. It
// sends the etag of what it replaces, so a provider configured meanwhile is not overwritten.
func (r *emailProviderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan emailProviderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	etag, err := r.replacing(ctx, plan.Project.ValueString()+"/emailProvider")
	if err != nil {
		failed(&resp.Diagnostics, "Reading the email provider", err)
		return
	}
	kind, _ := plan.kind()
	if state, written := r.write(ctx, plan, etag, []string{"from_address", "from_name", "reply_to", kind}, &resp.Diagnostics); state != nil {
		rememberSmtpPassword(ctx, resp.Private, written, &resp.Diagnostics)
		resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	}
}

// replacing is the etag of the provider a create replaces: the configured one's, or the one a
// NOT_FOUND or an unreadable provider's EMAIL_PROVIDER_NOT_CONFIGURED carries in its metadata.
func (r *emailProviderResource) replacing(ctx context.Context, name string) (string, error) {
	got, err := client.Call(ctx, r.client.EmailProviders.GetEmailProvider, adminv1.GetEmailProviderRequest_builder{Name: proto.String(name)}.Build())
	if err == nil {
		return got.GetEmailProvider().GetEtag(), nil
	}
	if reason, metadata := client.Reason(err); (reason == "NOT_FOUND" || reason == "EMAIL_PROVIDER_NOT_CONFIGURED") && metadata["etag"] != "" {
		return metadata["etag"], nil
	}
	return "", err
}

func (r *emailProviderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state emailProviderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := client.Call(ctx, r.client.EmailProviders.GetEmailProvider, adminv1.GetEmailProviderRequest_builder{Name: proto.String(state.ID.ValueString())}.Build())
	if client.IsNotFound(err) {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Reading the email provider", err)
		return
	}
	state.fill(got.GetEmailProvider())
	rememberSmtpPassword(ctx, resp.Private, got.GetEmailProvider(), &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *emailProviderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state emailProviderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	paths := plan.changes(state)
	if len(paths) == 0 {
		plan.WebhookURI, plan.Etag = state.WebhookURI, state.Etag
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		return
	}
	if next, written := r.write(ctx, plan, state.Etag.ValueString(), paths, &resp.Diagnostics); next != nil {
		rememberSmtpPassword(ctx, resp.Private, written, &resp.Diagnostics)
		resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
	}
}

func (r *emailProviderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state emailProviderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.EmailProviders.DeleteEmailProvider, adminv1.DeleteEmailProviderRequest_builder{
		Name: proto.String(state.ID.ValueString()),
		Etag: proto.String(state.Etag.ValueString()),
	}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Deleting the email provider", err)
	}
}

func (r *emailProviderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, emailProviderName, "projects/{project}/emailProvider", req, resp)
}
