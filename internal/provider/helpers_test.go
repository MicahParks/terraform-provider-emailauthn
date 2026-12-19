package provider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
	emailauthnv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/v1"
)

func TestEventCatalog(t *testing.T) {
	calls := 0
	fail := true
	catalog := &eventCatalog{list: func(context.Context) ([]*adminv1.EventTypeName, error) {
		calls++
		if fail {
			return nil, errors.New("down")
		}
		return []*adminv1.EventTypeName{
			adminv1.EventTypeName_builder{Type: emailauthnv1.EventType_EVENT_TYPE_USER_CREATED.Enum(), DottedName: proto.String("user.created")}.Build(),
			adminv1.EventTypeName_builder{Type: emailauthnv1.EventType_EVENT_TYPE_SIGN_IN_POLICY_UPDATED.Enum(), DottedName: proto.String("sign_in_policy.updated")}.Build(),
		}, nil
	}}
	ctx := context.Background()
	if _, err := catalog.types(ctx, []string{"user.created"}); err == nil {
		t.Fatal("a failed list was not reported")
	}
	fail = false
	types, err := catalog.types(ctx, []string{"sign_in_policy.updated", "user.created"})
	if err != nil || !slices.Equal(types, []emailauthnv1.EventType{emailauthnv1.EventType_EVENT_TYPE_SIGN_IN_POLICY_UPDATED, emailauthnv1.EventType_EVENT_TYPE_USER_CREATED}) {
		t.Fatalf("types = %v, %v", types, err)
	}
	names, err := catalog.names(ctx, types)
	if err != nil || !slices.Equal(names, []string{"sign_in_policy.updated", "user.created"}) {
		t.Fatalf("names = %v, %v", names, err)
	}
	unknown, all, err := catalog.unknown(ctx, []string{"user.created", "user.nope"})
	if err != nil || !slices.Equal(unknown, []string{"user.nope"}) || !slices.Equal(all, []string{"sign_in_policy.updated", "user.created"}) {
		t.Fatalf("unknown = %v, %v, %v", unknown, all, err)
	}
	if _, err := catalog.types(ctx, []string{"user.nope"}); err == nil {
		t.Fatal("an unknown name converted")
	}
	if calls != 2 {
		t.Fatalf("listed %d times, want 2: once failing, then once kept", calls)
	}
}

func TestEnumText(t *testing.T) {
	tests := map[string]struct {
		text   string
		number int32
		got    func(string) int32
		back   func(int32) string
	}{
		"api key kind": {
			text: "publishable", number: int32(adminv1.ApiKeyKind_API_KEY_KIND_PUBLISHABLE),
			got:  func(s string) int32 { return int32(enumOf[adminv1.ApiKeyKind](s)) },
			back: func(n int32) string { return enumText(adminv1.ApiKeyKind(n)) },
		},
		"two-word value": {
			text: "code_and_link", number: int32(emailauthnv1.EmailPreset_EMAIL_PRESET_CODE_AND_LINK),
			got:  func(s string) int32 { return int32(enumOf[emailauthnv1.EmailPreset](s)) },
			back: func(n int32) string { return enumText(emailauthnv1.EmailPreset(n)) },
		},
		"unknown text is unspecified": {
			text: "nope", number: 0,
			got:  func(s string) int32 { return int32(enumOf[adminv1.MemberRole](s)) },
			back: func(n int32) string { return "nope" },
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := tc.got(tc.text); got != tc.number {
				t.Fatalf("enumOf(%q) = %d, want %d", tc.text, got, tc.number)
			}
			if back := tc.back(tc.number); back != tc.text {
				t.Fatalf("enumText(%d) = %q, want %q", tc.number, back, tc.text)
			}
		})
	}
	if !enumString(adminv1.MemberRole(0)).IsNull() {
		t.Fatal("the unspecified value is not null")
	}
	if got := enumTexts(adminv1.MemberRole(0).Descriptor()); !slices.Equal(got, []string{"owner", "admin", "developer", "viewer"}) {
		t.Fatalf("enumTexts = %v", got)
	}
}

func TestDiffers(t *testing.T) {
	tests := map[string]struct {
		plan, prior attr.Value
		want        bool
	}{
		"equal strings":           {plan: types.StringValue("a"), prior: types.StringValue("a")},
		"changed string":          {plan: types.StringValue("a"), prior: types.StringValue("b"), want: true},
		"unknown plan":            {plan: types.StringUnknown(), prior: types.StringValue("b")},
		"null plan":               {plan: types.StringNull(), prior: types.StringValue("b")},
		"set from null":           {plan: types.StringValue("a"), prior: types.StringNull(), want: true},
		"same duration, two ways": {plan: timetypes.NewGoDurationValueFromStringMust("10m"), prior: timetypes.NewGoDurationValueFromStringMust("10m0s")},
		"changed duration":        {plan: timetypes.NewGoDurationValueFromStringMust("10m"), prior: timetypes.NewGoDurationValueFromStringMust("11m"), want: true},
		"same time, two zones":    {plan: timetypes.NewRFC3339ValueMust("2030-01-01T00:00:00Z"), prior: timetypes.NewRFC3339ValueMust("2030-01-01T01:00:00+01:00")},
		"set reordered":           {plan: stringSet([]string{"a", "b"}), prior: stringSet([]string{"b", "a"})},
		"list reordered":          {plan: stringList([]string{"a", "b"}), prior: stringList([]string{"b", "a"}), want: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := differs(tc.plan, tc.prior); got != tc.want {
				t.Fatalf("differs = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestSecretHint(t *testing.T) {
	tests := map[string]struct {
		secret, hint string
	}{
		"long":                {secret: "re_abcdef1234", hint: "1234"},
		"exactly twelve":      {secret: "abcdefgh1234", hint: "1234"},
		"short has none":      {secret: "whsec_test", hint: ""},
		"space is trimmed":    {secret: "  re_abcdef1234\n", hint: "1234"},
		"PEM footer stripped": {secret: "-----BEGIN PRIVATE KEY-----\nMIGTAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBHkwdwIBAQQgWXYZ\n-----END PRIVATE KEY-----\n", hint: "WXYZ"},
		"counts characters":   {secret: "ééééééééabcd", hint: "abcd"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := secretHint(tc.secret); got != tc.hint {
				t.Fatalf("secretHint = %q, want %q", got, tc.hint)
			}
		})
	}
}

func TestKeptHintedSecret(t *testing.T) {
	tests := map[string]struct {
		prior types.String
		set   bool
		hint  string
		want  types.String
	}{
		"kept when the hint matches":      {prior: types.StringValue("re_abcdef1234"), set: true, hint: "1234", want: types.StringValue("re_abcdef1234")},
		"dropped when the hint moves":     {prior: types.StringValue("re_abcdef1234"), set: true, hint: "9999", want: types.StringNull()},
		"dropped when it became short":    {prior: types.StringValue("re_abcdef1234"), set: true, hint: "", want: types.StringNull()},
		"short kept without a hint":       {prior: types.StringValue("whsec_x"), set: true, want: types.StringValue("whsec_x")},
		"short dropped when it grew long": {prior: types.StringValue("whsec_x"), set: true, hint: "1234", want: types.StringNull()},
		"dropped when cleared outside":    {prior: types.StringValue("whsec_x"), set: false, want: types.StringNull()},
		"null stays null":                 {prior: types.StringNull(), set: true, hint: "1234", want: types.StringNull()},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := keptHintedSecret(tc.prior, tc.set, tc.hint); !got.Equal(tc.want) {
				t.Fatalf("keptHintedSecret = %v, want %v", got, tc.want)
			}
		})
	}
	if !keptSecret(types.StringValue("pw"), false).IsNull() || keptSecret(types.StringValue("pw"), true).ValueString() != "pw" {
		t.Fatal("keptSecret does not follow the set flag")
	}
}

func TestEmailProviderChanges(t *testing.T) {
	base := func() emailProviderModel {
		return emailProviderModel{FromAddress: types.StringValue("auth@acme.example"), FromName: types.StringValue(""), ReplyTo: types.StringValue("")}
	}
	smtp := func(change func(*smtpModel)) emailProviderModel {
		m := base()
		m.Smtp = &smtpModel{Host: types.StringValue("smtp.acme.example"), Port: types.Int64Value(587), Username: types.StringValue("mailer"), Password: types.StringValue("pw"), Security: types.StringValue("starttls")}
		if change != nil {
			change(m.Smtp)
		}
		return m
	}
	postmark := func(username string, password types.String) emailProviderModel {
		m := base()
		m.Postmark = &postmarkModel{ServerToken: types.StringValue("pm-server-token"), MessageStream: types.StringValue("outbound"), WebhookUsername: types.StringValue(username), WebhookPassword: password}
		return m
	}
	ses := func(topic string) emailProviderModel {
		m := base()
		m.Ses = &sesModel{Region: types.StringValue("us-east-1"), AccessKeyID: types.StringValue("AKIAEXAMPLE"), SecretAccessKey: types.StringValue("ses-secret"), ConfigurationSet: types.StringValue(""), SnsTopicARN: types.StringValue(topic)}
		return m
	}
	resend := base()
	resend.Resend = &resendModel{ApiKey: types.StringValue("re_test_0123456789"), WebhookSecret: types.StringNull()}
	noPassword := func(s *smtpModel) { s.Password = types.StringNull() }
	tests := map[string]struct {
		plan, prior emailProviderModel
		want        []string
	}{
		"nothing":                  {plan: smtp(nil), prior: smtp(nil)},
		"one field":                {plan: smtp(func(s *smtpModel) { s.Username = types.StringValue("sender") }), prior: smtp(nil), want: []string{"smtp.username"}},
		"a secret changed":         {plan: smtp(func(s *smtpModel) { s.Password = types.StringValue("pw2") }), prior: smtp(nil), want: []string{"smtp.password"}},
		"a secret removed":         {plan: smtp(noPassword), prior: smtp(nil), want: []string{"smtp.password"}},
		"a secret drifted":         {plan: smtp(nil), prior: smtp(noPassword), want: []string{"smtp.password"}},
		"never set stays unmasked": {plan: smtp(noPassword), prior: smtp(noPassword)},
		"the kind switched":        {plan: resend, prior: smtp(nil), want: []string{"resend"}},
		"a moved host sends the password": {
			plan: smtp(func(s *smtpModel) { s.Host = types.StringValue("smtp2.acme.example") }), prior: smtp(nil), want: []string{"smtp.host", "smtp.password"},
		},
		"a moved port sends the password": {
			plan: smtp(func(s *smtpModel) { s.Port = types.Int64Value(465) }), prior: smtp(nil), want: []string{"smtp.port", "smtp.password"},
		},
		"a changed security sends the password": {
			plan: smtp(func(s *smtpModel) { s.Security = types.StringValue("tls") }), prior: smtp(nil), want: []string{"smtp.security", "smtp.password"},
		},
		"a host in other case does not move": {
			plan: smtp(func(s *smtpModel) { s.Host = types.StringValue("SMTP.acme.example") }), prior: smtp(nil), want: []string{"smtp.host"},
		},
		"a moved host with a new password sends it once": {
			plan: smtp(func(s *smtpModel) {
				s.Host, s.Password = types.StringValue("smtp2.acme.example"), types.StringValue("pw2")
			}), prior: smtp(nil), want: []string{"smtp.host", "smtp.password"},
		},
		"a moved host with the password removed clears it": {
			plan: smtp(func(s *smtpModel) { s.Host, s.Password = types.StringValue("smtp2.acme.example"), types.StringNull() }), prior: smtp(nil), want: []string{"smtp.host", "smtp.password"},
		},
		"a moved host without a login clears the password": {
			plan: smtp(func(s *smtpModel) {
				s.Host, s.Username, s.Password = types.StringValue("smtp2.acme.example"), types.StringValue(""), types.StringNull()
			}),
			prior: smtp(noPassword), want: []string{"smtp.host", "smtp.username", "smtp.password"},
		},
		"a moved host leaves a password Terraform never had": {
			plan: smtp(func(s *smtpModel) { s.Host, s.Password = types.StringValue("smtp2.acme.example"), types.StringNull() }), prior: smtp(noPassword), want: []string{"smtp.host"},
		},
		"postmark credentials set": {
			plan: postmark("hooks", types.StringValue("a-long-webhook-password")), prior: postmark("", types.StringNull()), want: []string{"postmark.webhook_username", "postmark.webhook_password"},
		},
		"postmark password changed": {
			plan: postmark("hooks", types.StringValue("another-webhook-password")), prior: postmark("hooks", types.StringValue("a-long-webhook-password")), want: []string{"postmark.webhook_password"},
		},
		"postmark credentials removed": {
			plan: postmark("", types.StringNull()), prior: postmark("hooks", types.StringValue("a-long-webhook-password")), want: []string{"postmark.webhook_username", "postmark.webhook_password"},
		},
		"ses topic set": {
			plan: ses("arn:aws:sns:us-east-1:123456789012:emailauthn"), prior: ses(""), want: []string{"ses.sns_topic_arn"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := tc.plan.changes(tc.prior); !slices.Equal(got, tc.want) {
				t.Fatalf("changes = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSmtpPasswordMissing(t *testing.T) {
	smtp := func(change func(*smtpModel)) smtpModel {
		m := smtpModel{Host: types.StringValue("smtp.acme.example"), Port: types.Int64Value(587), Username: types.StringValue("mailer"), Password: types.StringNull(), Security: types.StringValue("starttls")}
		if change != nil {
			change(&m)
		}
		return m
	}
	moved := func(s *smtpModel) { s.Host = types.StringValue("smtp2.acme.example") }
	tests := map[string]struct {
		plan, prior smtpModel
		stored      bool
		want        bool
	}{
		"a moved host with a stored password": {plan: smtp(moved), prior: smtp(nil), stored: true, want: true},
		"a moved port":                        {plan: smtp(func(s *smtpModel) { s.Port = types.Int64Value(465) }), prior: smtp(nil), stored: true, want: true},
		"a changed security":                  {plan: smtp(func(s *smtpModel) { s.Security = types.StringValue("none") }), prior: smtp(nil), stored: true, want: true},
		"nothing stored":                      {plan: smtp(moved), prior: smtp(nil)},
		"nothing moved":                       {plan: smtp(func(s *smtpModel) { s.Username = types.StringValue("sender") }), prior: smtp(nil), stored: true},
		"a host in other case":                {plan: smtp(func(s *smtpModel) { s.Host = types.StringValue("SMTP.ACME.EXAMPLE") }), prior: smtp(nil), stored: true},
		"an unknown host":                     {plan: smtp(func(s *smtpModel) { s.Host = types.StringUnknown() }), prior: smtp(nil), stored: true},
		"a configured password":               {plan: smtp(func(s *smtpModel) { moved(s); s.Password = types.StringValue("pw") }), prior: smtp(nil), stored: true},
		"an unknown password":                 {plan: smtp(func(s *smtpModel) { moved(s); s.Password = types.StringUnknown() }), prior: smtp(nil), stored: true},
		"a password removed, which clears it": {plan: smtp(moved), prior: smtp(func(s *smtpModel) { s.Password = types.StringValue("pw") }), stored: true},
		"no login":                            {plan: smtp(func(s *smtpModel) { moved(s); s.Username = types.StringValue("") }), prior: smtp(nil), stored: true},
		"an unknown login":                    {plan: smtp(func(s *smtpModel) { moved(s); s.Username = types.StringUnknown() }), prior: smtp(nil), stored: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := smtpPasswordMissing(tc.plan, tc.prior, tc.stored); got != tc.want {
				t.Fatalf("smtpPasswordMissing = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestEmailProviderFill(t *testing.T) {
	postmark := func(password string, set bool, hint string) *adminv1.EmailProvider {
		return adminv1.EmailProvider_builder{
			Name:       proto.String("projects/p/emailProvider"),
			WebhookUri: proto.String("http://localhost/api/webhooks/email/token"),
			Postmark: adminv1.PostmarkConfig_builder{
				ServerTokenHint:     proto.String(secretHint("pm-server-token-1234")),
				MessageStream:       proto.String("outbound"),
				WebhookUsername:     proto.String("hooks"),
				WebhookPasswordSet:  proto.Bool(set),
				WebhookPasswordHint: proto.String(hint),
			}.Build(),
		}.Build()
	}
	prior := func(uri types.String) emailProviderModel {
		return emailProviderModel{WebhookURI: uri, Postmark: &postmarkModel{ServerToken: types.StringValue("pm-server-token-1234"), WebhookPassword: types.StringValue("a-long-webhook-password")}}
	}
	hidden := postmark("", true, secretHint("a-long-webhook-password"))
	hidden.SetWebhookUri("")
	tests := map[string]struct {
		prior    emailProviderModel
		got      *adminv1.EmailProvider
		uri      types.String
		password types.String
	}{
		"read by an Admin": {
			prior: prior(types.StringNull()), got: postmark("", true, secretHint("a-long-webhook-password")),
			uri: types.StringValue("http://localhost/api/webhooks/email/token"), password: types.StringValue("a-long-webhook-password"),
		},
		"read below Admin keeps the URI": {
			prior: prior(types.StringValue("http://localhost/api/webhooks/email/old")), got: hidden,
			uri: types.StringValue("http://localhost/api/webhooks/email/old"), password: types.StringValue("a-long-webhook-password"),
		},
		"first read below Admin": {
			prior: prior(types.StringNull()), got: hidden,
			uri: types.StringValue(""), password: types.StringValue("a-long-webhook-password"),
		},
		"a password changed outside": {
			prior: prior(types.StringNull()), got: postmark("", true, "9999"),
			uri: types.StringValue("http://localhost/api/webhooks/email/token"), password: types.StringNull(),
		},
		"a password cleared outside": {
			prior: prior(types.StringNull()), got: postmark("", false, ""),
			uri: types.StringValue("http://localhost/api/webhooks/email/token"), password: types.StringNull(),
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			m := tc.prior
			m.fill(tc.got)
			if !m.WebhookURI.Equal(tc.uri) {
				t.Fatalf("webhook_uri = %v, want %v", m.WebhookURI, tc.uri)
			}
			if !m.Postmark.WebhookPassword.Equal(tc.password) || m.Postmark.WebhookUsername.ValueString() != "hooks" {
				t.Fatalf("postmark = %v, %v", m.Postmark.WebhookUsername, m.Postmark.WebhookPassword)
			}
		})
	}
}

func TestKeptWebhookURI(t *testing.T) {
	tests := map[string]struct {
		state, want types.String
	}{
		"known":            {state: types.StringValue("http://localhost/api/webhooks/email/token"), want: types.StringValue("http://localhost/api/webhooks/email/token")},
		"read below Admin": {state: types.StringValue(""), want: types.StringUnknown()},
		"created":          {state: types.StringNull(), want: types.StringUnknown()},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resp := planmodifier.StringResponse{PlanValue: types.StringUnknown()}
			keptWebhookURI{}.PlanModifyString(context.Background(), planmodifier.StringRequest{StateValue: tc.state, PlanValue: types.StringUnknown(), ConfigValue: types.StringNull()}, &resp)
			if !resp.PlanValue.Equal(tc.want) {
				t.Fatalf("plan = %v, want %v", resp.PlanValue, tc.want)
			}
		})
	}
}

func object(typ tftypes.Type, set map[string]tftypes.Value) tftypes.Value {
	values := map[string]tftypes.Value{}
	for name, attrType := range typ.(tftypes.Object).AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
		if v, ok := set[name]; ok {
			values[name] = v
		}
	}
	return tftypes.NewValue(typ, values)
}

func text(v any) tftypes.Value {
	return tftypes.NewValue(tftypes.String, v)
}

func configDiagnostics(t *testing.T, r resource.ResourceWithConfigValidators, raw tftypes.Value) []string {
	t.Helper()
	s := schemaOf(t, r)
	var got []string
	for _, v := range r.ConfigValidators(t.Context()) {
		resp := resource.ValidateConfigResponse{}
		v.ValidateResource(t.Context(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: raw}}, &resp)
		for _, d := range resp.Diagnostics {
			got = append(got, d.Summary())
		}
	}
	return got
}

func TestCaptchaFit(t *testing.T) {
	r := newAbuseRulesResource().(*abuseRulesResource)
	root := schemaOf(t, r).Type().TerraformType(t.Context())
	const refused = "Secret without a CAPTCHA"
	tests := map[string]struct {
		values map[string]tftypes.Value
		want   []string
	}{
		"neither":                        {},
		"a provider and its secret":      {values: map[string]tftypes.Value{"captcha_provider": text("turnstile"), "captcha_secret": text("s")}},
		"a provider without a secret":    {values: map[string]tftypes.Value{"captcha_provider": text("turnstile")}},
		"none without a secret":          {values: map[string]tftypes.Value{"captcha_provider": text("none")}},
		"an unknown provider":            {values: map[string]tftypes.Value{"captcha_provider": text(tftypes.UnknownValue), "captcha_secret": text("s")}},
		"none with a secret":             {values: map[string]tftypes.Value{"captcha_provider": text("none"), "captcha_secret": text("s")}, want: []string{refused}},
		"none with an unknown secret":    {values: map[string]tftypes.Value{"captcha_provider": text("none"), "captcha_secret": text(tftypes.UnknownValue)}, want: []string{refused}},
		"a secret and no provider named": {values: map[string]tftypes.Value{"captcha_secret": text("s")}, want: []string{refused}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := configDiagnostics(t, r, object(root, tc.values)); !slices.Equal(got, tc.want) {
				t.Fatalf("diagnostics = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLengthsCountCharacters(t *testing.T) {
	tests := map[string]struct {
		resource  resource.Resource
		attribute string
		limit     int
	}{
		"a project's name":         {resource: newProjectResource(), attribute: "display_name", limit: 100},
		"an API key's name":        {resource: newApiKeyResource(), attribute: "display_name", limit: 100},
		"a group's name":           {resource: newGroupResource(), attribute: "display_name", limit: 100},
		"a group's description":    {resource: newGroupResource(), attribute: "description", limit: 500},
		"an OIDC client's name":    {resource: newOidcClientResource(), attribute: "display_name", limit: 100},
		"a social provider's name": {resource: newSocialProviderResource(), attribute: "display_name", limit: 100},
		"the product's name":       {resource: newBrandingResource(), attribute: "product_name", limit: 100},
		"an email's footer":        {resource: newBrandingResource(), attribute: "footer_text", limit: 300},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			attribute := schemaOf(t, tc.resource).Attributes[tc.attribute].(schema.StringAttribute)
			for count, refused := range map[int]bool{tc.limit: false, tc.limit + 1: true} {
				var resp validator.StringResponse
				for _, v := range attribute.Validators {
					v.ValidateString(t.Context(), validator.StringRequest{Path: path.Root(tc.attribute), ConfigValue: types.StringValue(strings.Repeat("日", count))}, &resp)
				}
				if resp.Diagnostics.HasError() != refused {
					t.Fatalf("%d characters: %v, want refused: %t", count, resp.Diagnostics, refused)
				}
			}
		})
	}
}

func TestFailed(t *testing.T) {
	stale, err := connectproto.NewErrorDetail(&errdetails.ErrorInfo{Reason: client.EtagMismatch, Domain: "emailauthn.com"})
	if err != nil {
		t.Fatal(err)
	}
	mismatch := connect.NewError(connect.CodeAborted, "stale").WithDetail(stale)
	tests := map[string]struct {
		err  error
		want string
	}{
		"a change outside Terraform":       {err: mismatch, want: "It changed outside Terraform since the last refresh"},
		"a change the retry may have made": {err: fmt.Errorf("%w: %w", client.ErrMayHaveApplied, mismatch), want: "The instance did not answer the first attempt, which may have made the change"},
		"anything else":                    {err: errors.New("down"), want: "down"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var diags diag.Diagnostics
			failed(&diags, "Updating the group", tc.err)
			if len(diags) != 1 || !strings.HasPrefix(diags[0].Detail(), tc.want) {
				t.Fatalf("diagnostics = %v, want %q", diags, tc.want)
			}
		})
	}
}

func TestCredentialPair(t *testing.T) {
	r := newEmailProviderResource().(*emailProviderResource)
	root := schemaOf(t, r).Type().TerraformType(t.Context()).(tftypes.Object)
	tests := map[string]struct {
		kind   string
		values map[string]tftypes.Value
		want   string
	}{
		"postmark with both":         {kind: "postmark", values: map[string]tftypes.Value{"webhook_username": text("hooks"), "webhook_password": text("a-long-webhook-password")}},
		"postmark with neither":      {kind: "postmark"},
		"postmark username alone":    {kind: "postmark", values: map[string]tftypes.Value{"webhook_username": text("hooks")}, want: "Missing webhook_password"},
		"postmark password alone":    {kind: "postmark", values: map[string]tftypes.Value{"webhook_password": text("a-long-webhook-password")}, want: "Secret without webhook_username"},
		"postmark empty username":    {kind: "postmark", values: map[string]tftypes.Value{"webhook_username": text(""), "webhook_password": text("a-long-webhook-password")}, want: "Secret without webhook_username"},
		"postmark unknown password":  {kind: "postmark", values: map[string]tftypes.Value{"webhook_username": text("hooks"), "webhook_password": text(tftypes.UnknownValue)}},
		"postmark unknown username":  {kind: "postmark", values: map[string]tftypes.Value{"webhook_username": text(tftypes.UnknownValue)}},
		"smtp username alone":        {kind: "smtp", values: map[string]tftypes.Value{"username": text("mailer")}},
		"smtp password alone":        {kind: "smtp", values: map[string]tftypes.Value{"password": text("pw")}, want: "Secret without username"},
		"smtp password with a login": {kind: "smtp", values: map[string]tftypes.Value{"username": text("mailer"), "password": text("pw")}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			raw := object(root, map[string]tftypes.Value{tc.kind: object(root.AttributeTypes[tc.kind], tc.values)})
			got := configDiagnostics(t, r, raw)
			switch {
			case tc.want == "" && len(got) > 0:
				t.Fatalf("diagnostics = %v, want none", got)
			case tc.want != "" && (len(got) != 1 || got[0] != tc.want):
				t.Fatalf("diagnostics = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestSocialProviderChanges(t *testing.T) {
	oidc := func(issuer string, scopes ...string) types.Object {
		return types.ObjectValueMust(oidcTypes, map[string]attr.Value{"issuer": types.StringValue(issuer), "scopes": stringSet(scopes), "trust_unverified_email": types.BoolValue(false)})
	}
	gitlab := func(base string) types.Object {
		return types.ObjectValueMust(gitlabTypes, map[string]attr.Value{"base_uri": types.StringValue(base)})
	}
	model := func(secret string, change func(*socialProviderModel)) socialProviderModel {
		m := socialProviderModel{
			DisplayName: types.StringValue("Corp"), Enabled: types.BoolValue(true), AllowSignUp: types.BoolValue(true), ClientID: types.StringValue("corp-client"), ClientSecret: types.StringValue(secret),
			Apple: types.ObjectNull(appleTypes), Microsoft: types.ObjectNull(microsoftTypes), Gitlab: types.ObjectNull(gitlabTypes), Oidc: oidc("https://idp.example.com"),
		}
		if change != nil {
			change(&m)
		}
		return m
	}
	tests := map[string]struct {
		plan, prior socialProviderModel
		want        []string
	}{
		"a moved issuer sends the secret": {
			plan: model("s1", func(m *socialProviderModel) { m.Oidc = oidc("https://idp2.example.com") }), prior: model("s1", nil), want: []string{"oidc", "client_secret"},
		},
		"a moved issuer with a new secret sends it once": {
			plan: model("s2", func(m *socialProviderModel) { m.Oidc = oidc("https://idp2.example.com") }), prior: model("s1", nil), want: []string{"client_secret", "oidc"},
		},
		"new scopes alone": {
			plan: model("s1", func(m *socialProviderModel) { m.Oidc = oidc("https://idp.example.com", "groups") }), prior: model("s1", nil), want: []string{"oidc"},
		},
		"a moved GitLab sends the secret": {
			plan: model("s1", func(m *socialProviderModel) {
				m.Oidc, m.Gitlab = types.ObjectNull(oidcTypes), gitlab("https://git.example.com")
			}),
			prior: model("s1", func(m *socialProviderModel) {
				m.Oidc, m.Gitlab = types.ObjectNull(oidcTypes), gitlab("https://gitlab.com")
			}),
			want: []string{"gitlab", "client_secret"},
		},
		"a new client ID alone": {
			plan: model("s1", func(m *socialProviderModel) { m.ClientID = types.StringValue("corp-client-2") }), prior: model("s1", nil), want: []string{"client_id"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := tc.plan.changes(tc.prior); !slices.Equal(got, tc.want) {
				t.Fatalf("changes = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAbuseRulesChanges(t *testing.T) {
	model := func(provider string, secret types.String) abuseRulesModel {
		return abuseRulesModel{CaptchaProvider: types.StringValue(provider), CaptchaSiteKey: types.StringValue("site"), CaptchaSecret: secret}
	}
	kept, renewed := types.StringValue("s1"), types.StringValue("s2")
	tests := map[string]struct {
		plan, prior abuseRulesModel
		want        []string
		wantSecret  string
	}{
		"nothing changed":                                  {plan: model("turnstile", kept), prior: model("turnstile", kept)},
		"a new secret alone":                               {plan: model("turnstile", renewed), prior: model("turnstile", kept), want: []string{"captcha_secret"}, wantSecret: "s2"},
		"another provider sends the same secret":           {plan: model("hcaptcha", kept), prior: model("turnstile", kept), want: []string{"captcha_provider", "captcha_secret"}, wantSecret: "s1"},
		"another provider with a new secret sends it once": {plan: model("hcaptcha", renewed), prior: model("turnstile", kept), want: []string{"captcha_provider", "captcha_secret"}, wantSecret: "s2"},
		"another provider with a null secret":              {plan: model("none", types.StringNull()), prior: model("turnstile", kept), want: []string{"captcha_provider"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			update, got := tc.plan.changes(tc.prior)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("changes = %v, want %v", got, tc.want)
			}
			if update.GetCaptchaSecret() != tc.wantSecret {
				t.Fatalf("captcha_secret = %q, want %q", update.GetCaptchaSecret(), tc.wantSecret)
			}
		})
	}
}

func TestFormats(t *testing.T) {
	tests := map[string]struct {
		format interface{ MatchString(string) bool }
		value  string
		want   bool
	}{
		"origin":                     {format: originFormat, value: "https://app.example.com", want: true},
		"origin with port":           {format: originFormat, value: "http://localhost:3000", want: true},
		"origin with a slash":        {format: originFormat, value: "https://app.example.com/"},
		"origin in capitals":         {format: originFormat, value: "https://App.example.com"},
		"domain":                     {format: domainFormat, value: "example.com", want: true},
		"domain with @":              {format: domainFormat, value: "@example.com"},
		"color":                      {format: colorFormat, value: "#1a2b3c", want: true},
		"color in capitals":          {format: colorFormat, value: "#1A2B3C"},
		"slug":                       {format: slugFormat, value: "corp-sso", want: true},
		"slug ending in a hyphen":    {format: slugFormat, value: "corp-"},
		"slug starting with digit":   {format: slugFormat, value: "1corp"},
		"https URL":                  {format: httpsURL, value: "https://example.com/terms", want: true},
		"http is not https":          {format: httpsURL, value: "http://example.com/terms"},
		"webhook over http":          {format: webhookURL, value: "http://localhost:9000/hooks", want: true},
		"webhook with credentials":   {format: webhookURL, value: "https://u:p@example.com/hooks"},
		"email":                      {format: emailFormat, value: "dev@example.com", want: true},
		"email in capitals":          {format: emailFormat, value: "Dev@example.com"},
		"project name":               {format: projectName, value: "projects/abc", want: true},
		"child is not a project":     {format: projectName, value: "projects/abc/groups/def"},
		"group name":                 {format: groupName, value: "projects/abc/groups/def", want: true},
		"trimmed text":               {format: trimmed, value: "Acme", want: true},
		"text with a leading space":  {format: trimmed, value: " Acme"},
		"SNS topic":                  {format: snsTopicARN, value: "arn:aws:sns:us-east-1:123456789012:emailauthn", want: true},
		"FIFO SNS topic in GovCloud": {format: snsTopicARN, value: "arn:aws-us-gov:sns:us-gov-west-1:123456789012:events.fifo", want: true},
		"SNS topic without account":  {format: snsTopicARN, value: "arn:aws:sns:us-east-1::emailauthn"},
		"SQS queue is not a topic":   {format: snsTopicARN, value: "arn:aws:sqs:us-east-1:123456789012:emailauthn"},
		"username":                   {format: noColon, value: "hooks", want: true},
		"username with a colon":      {format: noColon, value: "hooks:x"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := tc.format.MatchString(tc.value); got != tc.want {
				t.Fatalf("MatchString(%q) = %t, want %t", tc.value, got, tc.want)
			}
		})
	}
}

func TestProjectOf(t *testing.T) {
	tests := map[string]struct {
		name, want string
	}{
		"a project":  {name: "projects/abc", want: "projects/abc"},
		"a child":    {name: "projects/abc/groups/def", want: "projects/abc"},
		"a grandkid": {name: "projects/abc/oidcClients/def/secrets/ghi", want: "projects/abc"},
		"nothing":    {name: "", want: ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := projectOf(tc.name); got != tc.want {
				t.Fatalf("projectOf(%q) = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

func TestCheckLogo(t *testing.T) {
	encode := func(w, h int, format string) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		var b bytes.Buffer
		var err error
		if format == "jpeg" {
			err = jpeg.Encode(&b, img, nil)
		} else {
			err = png.Encode(&b, img)
		}
		if err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	tests := map[string]struct {
		content []byte
		icon    bool
		want    string
	}{
		"a PNG logo":           {content: encode(400, 100, "png")},
		"a JPEG logo":          {content: encode(400, 100, "jpeg")},
		"too wide":             {content: encode(4001, 1, "png"), want: "at most 4000 pixels"},
		"not an image":         {content: []byte("<svg/>"), want: "not a PNG or JPEG"},
		"empty":                {content: nil, want: "1 byte to 512 KB"},
		"too large":            {content: make([]byte, logoMaxBytes+1), want: "1 byte to 512 KB"},
		"a square PNG icon":    {content: encode(64, 64, "png"), icon: true},
		"an icon not square":   {content: encode(64, 32, "png"), icon: true, want: "square PNG"},
		"an icon too small":    {content: encode(16, 16, "png"), icon: true, want: "square PNG"},
		"an icon that is JPEG": {content: encode(64, 64, "jpeg"), icon: true, want: "square PNG"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := checkLogo(tc.content, tc.icon)
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("checkLogo = %v, want nil", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("checkLogo = %v, want an error naming %q", err, tc.want)
			}
		})
	}
}
