package provider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

const (
	emailProviderAddress  = "emailauthn_email_provider.test"
	socialProviderAddress = "emailauthn_social_provider.test"
)

func TestAccEmailProvider(t *testing.T) {
	project := unique("mail")
	smtp := `
  from_address = "auth@acme.example"
  from_name    = "Acme"
  smtp = {
    host     = "smtp.acme.example"
    port     = 587
    username = "mailer"
    password = "smtp-password-1"
  }
`
	smtpChanged := `
  from_address = "auth@acme.example"
  from_name    = "Acme Sign-in"
  smtp = {
    host     = "smtp.acme.example"
    port     = 465
    username = "mailer"
    password = "smtp-password-2"
    security = "tls"
  }
`
	resend := `
  from_address = "auth@acme.example"
  resend = {
    api_key        = "re_test_0123456789"
    webhook_secret = "whsec_test"
  }
`
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:      childConfig(project, "email_provider", `from_address = "auth@acme.example"`),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured`),
		},
		resource.TestStep{
			Config: childConfig(project, "email_provider", `
  from_address = "auth@acme.example"
  smtp = {
    host     = "smtp.acme.example"
    port     = 587
    password = "smtp-password-1"
  }
`),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`smtp\.password\s+belongs\s+to\s+smtp\.username`),
		},
		resource.TestStep{
			Config:           childConfig(project, "email_provider", smtp),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionCreate, sensitive(emailProviderAddress, "smtp", "password")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(emailProviderAddress, "id", knownvalue.StringRegexp(regexp.MustCompile(`^projects/[^/]+/emailProvider$`))),
				has(emailProviderAddress, "smtp", knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"security": knownvalue.StringExact("starttls"),
					"password": knownvalue.StringExact("smtp-password-1"),
				})),
				has(emailProviderAddress, "webhook_uri", knownvalue.StringRegexp(regexp.MustCompile(`^http://localhost:\d+/api/webhooks/email/`))),
			},
		},
		resource.TestStep{
			Config:           childConfig(project, "email_provider", smtpChanged),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionUpdate, sensitive(emailProviderAddress, "smtp", "password")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(emailProviderAddress, "from_name", knownvalue.StringExact("Acme Sign-in")),
				has(emailProviderAddress, "smtp", knownvalue.ObjectPartial(map[string]knownvalue.Check{"port": knownvalue.Int64Exact(465), "security": knownvalue.StringExact("tls")})),
			},
		},
		resource.TestStep{
			Config:           childConfig(project, "email_provider", resend),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionUpdate, sensitive(emailProviderAddress, "resend", "api_key")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(emailProviderAddress, "smtp", knownvalue.Null()),
			},
			Check: capture(&state),
		},
		importStep(emailProviderAddress, "resend.api_key", "resend.webhook_secret"),
		resource.TestStep{
			PreConfig: outside(t, &state, emailProviderAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.EmailProviders.UpdateEmailProvider(ctx, adminv1.UpdateEmailProviderRequest_builder{
					EmailProvider: adminv1.EmailProvider_builder{
						Name:        proto.String(name),
						FromAddress: proto.String("other@acme.example"),
						Resend:      adminv1.ResendConfig_builder{ApiKey: proto.String("re_test_changed_outside")}.Build(),
					}.Build(),
				}.Build())
				return err
			}),
			Config:           childConfig(project, "email_provider", resend),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(emailProviderAddress, "from_address", knownvalue.StringExact("auth@acme.example")),
				has(emailProviderAddress, "resend", knownvalue.ObjectPartial(map[string]knownvalue.Check{"api_key": knownvalue.StringExact("re_test_0123456789")})),
			},
			Check: capture(&state),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, emailProviderAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.EmailProviders.DeleteEmailProvider(ctx, adminv1.DeleteEmailProviderRequest_builder{Name: proto.String(name)}.Build())
				return err
			}),
			Config:           childConfig(project, "email_provider", resend),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionCreate),
		},
	)
}

// atInstance checks the email provider the instance holds, which shows what Terraform sent.
func atInstance(t *testing.T, check func(p *adminv1.EmailProvider) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		name, err := attribute(s, emailProviderAddress, "id")
		if err != nil {
			return err
		}
		got, err := testClient(t).EmailProviders.GetEmailProvider(context.Background(), adminv1.GetEmailProviderRequest_builder{Name: proto.String(name)}.Build())
		if err != nil {
			return err
		}
		return check(got.GetEmailProvider())
	}
}

func TestAccEmailProviderSes(t *testing.T) {
	project := unique("ses")
	ses := func(settings ...string) string {
		return childConfig(project, "email_provider", "\n  from_address = \"auth@acme.example\"\n  ses = {\n    region = \"us-east-1\"\n    "+strings.Join(settings, "\n    ")+"\n  }\n")
	}
	keys := []string{`access_key_id = "tfacc-access-key-id"`, `secret_access_key = "tfacc-ses-secret-access-key"`}
	topic := "arn:aws:sns:us-east-1:123456789012:emailauthn"
	accTest(t,
		resource.TestStep{
			Config:      ses(keys[1]),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`attribute\s+"access_key_id"\s+is\s+required`),
		},
		resource.TestStep{
			Config:      ses(keys[0]),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`attribute\s+"secret_access_key"\s+is\s+required`),
		},
		resource.TestStep{
			Config:      ses(append(keys, `sns_topic_arn = "arn:aws:sqs:us-east-1:123456789012:emailauthn"`)...),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`must\s+be\s+an\s+SNS\s+topic's\s+ARN`),
		},
		resource.TestStep{
			Config:           ses(append(keys, `sns_topic_arn = "`+topic+`"`)...),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionCreate, sensitive(emailProviderAddress, "ses", "secret_access_key")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(emailProviderAddress, "ses", knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"access_key_id":     knownvalue.StringExact("tfacc-access-key-id"),
					"secret_access_key": knownvalue.StringExact("tfacc-ses-secret-access-key"),
					"sns_topic_arn":     knownvalue.StringExact(topic),
				})),
			},
			Check: atInstance(t, func(p *adminv1.EmailProvider) error {
				if p.GetSes().GetSnsTopicArn() != topic || p.GetSes().GetSecretAccessKeyHint() != secretHint("tfacc-ses-secret-access-key") {
					return fmt.Errorf("the instance holds %v", p.GetSes())
				}
				return nil
			}),
		},
		resource.TestStep{
			Config:            ses(append(keys, `sns_topic_arn = "arn:aws:sns:us-east-1:123456789012:emailauthn-events"`)...),
			ConfigPlanChecks:  planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(emailProviderAddress, "ses", knownvalue.ObjectPartial(map[string]knownvalue.Check{"sns_topic_arn": knownvalue.StringExact(topic + "-events")}))},
		},
		importStep(emailProviderAddress, "ses.secret_access_key"),
		resource.TestStep{
			Config:            ses(keys...),
			ConfigPlanChecks:  planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(emailProviderAddress, "ses", knownvalue.ObjectPartial(map[string]knownvalue.Check{"sns_topic_arn": knownvalue.StringExact("")}))},
			Check: atInstance(t, func(p *adminv1.EmailProvider) error {
				if p.GetSes().GetSnsTopicArn() != "" {
					return fmt.Errorf("the instance still holds the topic %q", p.GetSes().GetSnsTopicArn())
				}
				return nil
			}),
		},
	)
}

func TestAccEmailProviderPostmark(t *testing.T) {
	project := unique("postmark")
	postmark := func(settings ...string) string {
		return childConfig(project, "email_provider", "\n  from_address = \"auth@acme.example\"\n  postmark = {\n    server_token = \"tfacc-postmark-server-token\"\n    "+strings.Join(settings, "\n    ")+"\n  }\n")
	}
	credentials := func(username, password string) []string {
		return []string{fmt.Sprintf("webhook_username = %q", username), fmt.Sprintf("webhook_password = %q", password)}
	}
	held := func(username, password string) resource.TestCheckFunc {
		return atInstance(t, func(p *adminv1.EmailProvider) error {
			c := p.GetPostmark()
			if c.GetWebhookUsername() != username || c.GetWebhookPasswordSet() != (password != "") || c.GetWebhookPasswordHint() != secretHint(password) {
				return fmt.Errorf("the instance holds username %q, password set %t, hint %q", c.GetWebhookUsername(), c.GetWebhookPasswordSet(), c.GetWebhookPasswordHint())
			}
			return nil
		})
	}
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:      postmark(`webhook_username = "hooks"`),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`postmark\.webhook_username\s+needs\s+postmark\.webhook_password`),
		},
		resource.TestStep{
			Config:      postmark(`webhook_password = "tfacc-webhook-password-1"`),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`postmark\.webhook_password\s+belongs\s+to\s+postmark\.webhook_username`),
		},
		resource.TestStep{
			Config:      postmark(credentials("hooks", "too-short")...),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`character\s+count\s+must\s+be\s+at\s+least\s+16`),
		},
		resource.TestStep{
			Config:      postmark(credentials("hooks:x", "tfacc-webhook-password-1")...),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`must\s+not\s+contain\s+a\s+colon`),
		},
		resource.TestStep{
			Config:           postmark(),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(emailProviderAddress, "postmark", knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"webhook_username": knownvalue.StringExact(""),
					"webhook_password": knownvalue.Null(),
				})),
			},
			Check: held("", ""),
		},
		resource.TestStep{
			Config:           postmark(credentials("hooks", "tfacc-webhook-password-1")...),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionUpdate, sensitive(emailProviderAddress, "postmark", "webhook_password")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(emailProviderAddress, "postmark", knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"webhook_username": knownvalue.StringExact("hooks"),
					"webhook_password": knownvalue.StringExact("tfacc-webhook-password-1"),
				})),
			},
			Check: held("hooks", "tfacc-webhook-password-1"),
		},
		resource.TestStep{
			Config:           postmark(credentials("hooks", "tfacc-webhook-password-2")...),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			Check:            held("hooks", "tfacc-webhook-password-2"),
		},
		resource.TestStep{
			Config:           postmark(credentials("postmark-hooks", "tfacc-webhook-password-2")...),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			Check:            resource.ComposeTestCheckFunc(held("postmark-hooks", "tfacc-webhook-password-2"), capture(&state)),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, emailProviderAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.EmailProviders.UpdateEmailProvider(ctx, adminv1.UpdateEmailProviderRequest_builder{
					EmailProvider: adminv1.EmailProvider_builder{
						Name:     proto.String(name),
						Postmark: adminv1.PostmarkConfig_builder{WebhookPassword: proto.String("set-outside-terraform-9999")}.Build(),
					}.Build(),
					UpdateMask: mask([]string{"postmark.webhook_password"}),
				}.Build())
				return err
			}),
			Config:            postmark(credentials("postmark-hooks", "tfacc-webhook-password-2")...),
			ConfigPlanChecks:  planned(emailProviderAddress, plancheck.ResourceActionUpdate, sensitive(emailProviderAddress, "postmark", "webhook_password")),
			ConfigStateChecks: []statecheck.StateCheck{has(emailProviderAddress, "postmark", knownvalue.ObjectPartial(map[string]knownvalue.Check{"webhook_password": knownvalue.StringExact("tfacc-webhook-password-2")}))},
			Check:             held("postmark-hooks", "tfacc-webhook-password-2"),
		},
		importStep(emailProviderAddress, "postmark.server_token", "postmark.webhook_password"),
		resource.TestStep{
			Config:           postmark(),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(emailProviderAddress, "postmark", knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"webhook_username": knownvalue.StringExact(""),
					"webhook_password": knownvalue.Null(),
				})),
			},
			Check: held("", ""),
		},
	)
}

func TestAccEmailProviderSmtpPassword(t *testing.T) {
	project := unique("smtppw")
	smtp := func(settings ...string) string {
		return childConfig(project, "email_provider", "\n  from_address = \"auth@acme.example\"\n  smtp = {\n    "+strings.Join(settings, "\n    ")+"\n  }\n")
	}
	held := func(host string, password bool) resource.TestCheckFunc {
		return atInstance(t, func(p *adminv1.EmailProvider) error {
			if p.GetSmtp().GetHost() != host || p.GetSmtp().GetPasswordSet() != password {
				return fmt.Errorf("the instance holds host %q, password set %t", p.GetSmtp().GetHost(), p.GetSmtp().GetPasswordSet())
			}
			return nil
		})
	}
	const (
		login    = `username = "mailer"`
		password = `password = "smtp-password-1"`
	)
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:           smtp(`host = "smtp1.acme.example"`, `port = 587`, login, password),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionCreate),
			Check:            held("smtp1.acme.example", true),
		},
		resource.TestStep{
			Config:            smtp(`host = "smtp2.acme.example"`, `port = 587`, login, password),
			ConfigPlanChecks:  planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(emailProviderAddress, "smtp", knownvalue.ObjectPartial(map[string]knownvalue.Check{"host": knownvalue.StringExact("smtp2.acme.example")}))},
			Check:             held("smtp2.acme.example", true),
		},
		resource.TestStep{
			Config:           smtp(`host = "smtp2.acme.example"`, `port = 465`, `security = "tls"`, login, password),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(emailProviderAddress, "smtp", knownvalue.ObjectPartial(map[string]knownvalue.Check{"port": knownvalue.Int64Exact(465), "security": knownvalue.StringExact("tls")})),
			},
			Check: held("smtp2.acme.example", true),
		},
		resource.TestStep{
			Config:            smtp(`host = "smtp2.acme.example"`, `port = 465`, `security = "tls"`, login),
			ConfigPlanChecks:  planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(emailProviderAddress, "smtp", knownvalue.ObjectPartial(map[string]knownvalue.Check{"password": knownvalue.Null()}))},
			Check:             resource.ComposeTestCheckFunc(held("smtp2.acme.example", false), capture(&state)),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, emailProviderAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.EmailProviders.UpdateEmailProvider(ctx, adminv1.UpdateEmailProviderRequest_builder{
					EmailProvider: adminv1.EmailProvider_builder{
						Name: proto.String(name),
						Smtp: adminv1.SmtpConfig_builder{Password: proto.String("smtp-password-set-outside")}.Build(),
					}.Build(),
					UpdateMask: mask([]string{"smtp.password"}),
				}.Build())
				return err
			}),
			Config:      smtp(`host = "smtp3.acme.example"`, `port = 465`, `security = "tls"`, login),
			ExpectError: regexp.MustCompile(`(?s)SMTP password required.*Set\s+smtp\.password\s+in\s+the\s+configuration`),
		},
		resource.TestStep{
			Config:           smtp(`host = "smtp3.acme.example"`, `port = 465`, `security = "tls"`, `username = ""`),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			Check:            held("smtp3.acme.example", false),
		},
		resource.TestStep{
			Config:           smtp(`host = "smtp1.acme.example"`, `port = 587`, login, password),
			ConfigPlanChecks: planned(emailProviderAddress, plancheck.ResourceActionUpdate),
			Check:            held("smtp1.acme.example", true),
		},
	)
}

func TestAccEmailProviderBelowAdmin(t *testing.T) {
	project := unique("belowadmin")
	email := unique("dev") + "@example.com"
	body := projectBlock(project) + `
resource "emailauthn_email_provider" "test" {
  project      = emailauthn_project.test.id
  from_address = "auth@acme.example"
  resend = {
    api_key = "re_test_0123456789"
  }
}

output "webhook_uri" {
  value = emailauthn_email_provider.test.webhook_uri
}
`
	tokenFile := filepath.Join(t.TempDir(), "token")
	asDeveloper := strings.Replace(providerBlock, `provider "emailauthn" {}`, fmt.Sprintf("provider \"emailauthn\" {\n  token = trimspace(file(%q))\n}", tokenFile), 1) + body
	webhookURI := knownvalue.StringRegexp(regexp.MustCompile(`^http://localhost:\d+/api/webhooks/email/.+`))
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:            config(body),
			ConfigStateChecks: []statecheck.StateCheck{has(emailProviderAddress, "webhook_uri", webhookURI)},
			Check:             capture(&state),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, emailProviderAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.Members.CreateInvitation(ctx, adminv1.CreateInvitationRequest_builder{
					Parent:     proto.String(projectOf(name)),
					Invitation: adminv1.Invitation_builder{Email: proto.String(email), Role: adminv1.MemberRole_MEMBER_ROLE_DEVELOPER.Enum()}.Build(),
					RequestId:  requestID(),
				}.Build())
				if err != nil {
					return err
				}
				token := accept(t, email).personalAccessToken()
				developer, err := client.New(os.Getenv(EnvEndpoint), token, "terraform-provider-emailauthn-test")
				if err != nil {
					return err
				}
				got, err := developer.EmailProviders.GetEmailProvider(ctx, adminv1.GetEmailProviderRequest_builder{Name: proto.String(name)}.Build())
				if err != nil {
					return err
				}
				if uri := got.GetEmailProvider().GetWebhookUri(); uri != "" {
					return fmt.Errorf("a developer reads the webhook URI %q, which the instance hides below Admin", uri)
				}
				return os.WriteFile(tokenFile, []byte(token), 0o600)
			}),
			Config:   asDeveloper,
			PlanOnly: true,
			ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{
				plancheck.ExpectEmptyPlan(),
				plancheck.ExpectKnownValue(emailProviderAddress, tfjsonpath.New("webhook_uri"), webhookURI),
			}},
		},
		resource.TestStep{
			Config:   config(body),
			PlanOnly: true,
		},
	)
}

func TestAccSocialProvider(t *testing.T) {
	project := unique("social")
	google := `
  slug          = "google"
  kind          = "google"
  client_id     = "client-1.apps.googleusercontent.com"
  client_secret = "google-secret-1"
`
	googleChanged := `
  slug          = "google"
  kind          = "google"
  display_name  = "Google Workspace"
  allow_sign_up = false
  client_id     = "client-2.apps.googleusercontent.com"
  client_secret = "google-secret-2"
`
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:      childConfig(project, "social_provider", google+"\n  oidc = { issuer = \"https://idp.example.com\" }"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`oidc settings do not fit a google provider`),
		},
		resource.TestStep{
			Config:           childConfig(project, "social_provider", google),
			ConfigPlanChecks: planned(socialProviderAddress, plancheck.ResourceActionCreate, sensitive(socialProviderAddress, "client_secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(socialProviderAddress, "id", knownvalue.StringRegexp(regexp.MustCompile(`^projects/[^/]+/socialProviders/google$`))),
				has(socialProviderAddress, "display_name", knownvalue.StringExact("Google")),
				has(socialProviderAddress, "enabled", knownvalue.Bool(true)),
				has(socialProviderAddress, "callback_uri", knownvalue.StringRegexp(regexp.MustCompile(`/google`))),
				etagged(socialProviderAddress),
			},
		},
		resource.TestStep{
			Config:           childConfig(project, "social_provider", googleChanged),
			ConfigPlanChecks: planned(socialProviderAddress, plancheck.ResourceActionUpdate, sensitive(socialProviderAddress, "client_secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(socialProviderAddress, "display_name", knownvalue.StringExact("Google Workspace")),
				has(socialProviderAddress, "allow_sign_up", knownvalue.Bool(false)),
				has(socialProviderAddress, "client_id", knownvalue.StringExact("client-2.apps.googleusercontent.com")),
			},
			Check: capture(&state),
		},
		importStep(socialProviderAddress, "client_secret"),
		resource.TestStep{
			PreConfig: outside(t, &state, socialProviderAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.SocialProviders.UpdateSocialProvider(ctx, adminv1.UpdateSocialProviderRequest_builder{
					SocialProvider: adminv1.SocialProvider_builder{Name: proto.String(name), Enabled: proto.Bool(false)}.Build(),
					UpdateMask:     mask([]string{"enabled"}),
				}.Build())
				return err
			}),
			Config:            childConfig(project, "social_provider", googleChanged),
			ConfigPlanChecks:  planned(socialProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(socialProviderAddress, "enabled", knownvalue.Bool(true))},
			Check:             capture(&state),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, socialProviderAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.SocialProviders.UpdateSocialProvider(ctx, adminv1.UpdateSocialProviderRequest_builder{
					SocialProvider: adminv1.SocialProvider_builder{Name: proto.String(name), ClientSecret: proto.String("google-secret-set-outside")}.Build(),
					UpdateMask:     mask([]string{"client_secret"}),
				}.Build())
				return err
			}),
			Config:            childConfig(project, "social_provider", googleChanged),
			ConfigPlanChecks:  planned(socialProviderAddress, plancheck.ResourceActionUpdate, sensitive(socialProviderAddress, "client_secret")),
			ConfigStateChecks: []statecheck.StateCheck{has(socialProviderAddress, "client_secret", knownvalue.StringExact("google-secret-2"))},
			Check:             capture(&state),
		},
		staleEtag(t, childConfig(project, "social_provider", strings.Replace(googleChanged, "Google Workspace", "Google SSO", 1)), socialProviderAddress, func(ctx context.Context, c *client.Client, name string) error {
			_, err := c.SocialProviders.UpdateSocialProvider(ctx, adminv1.UpdateSocialProviderRequest_builder{
				SocialProvider: adminv1.SocialProvider_builder{Name: proto.String(name), AllowSignUp: proto.Bool(true)}.Build(),
				UpdateMask:     mask([]string{"allow_sign_up"}),
			}.Build())
			return err
		}),
		resource.TestStep{
			Config:           childConfig(project, "social_provider", googleChanged),
			ConfigPlanChecks: planned(socialProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(socialProviderAddress, "display_name", knownvalue.StringExact("Google Workspace")),
				has(socialProviderAddress, "allow_sign_up", knownvalue.Bool(false)),
			},
		},
		resource.TestStep{
			PreConfig: outside(t, &state, socialProviderAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.SocialProviders.DeleteSocialProvider(ctx, adminv1.DeleteSocialProviderRequest_builder{Name: proto.String(name), Force: proto.Bool(true)}.Build())
				return err
			}),
			Config:           childConfig(project, "social_provider", googleChanged),
			ConfigPlanChecks: planned(socialProviderAddress, plancheck.ResourceActionCreate),
		},
		resource.TestStep{
			Config: childConfig(project, "social_provider", `
  slug          = "microsoft"
  kind          = "microsoft"
  client_id     = "00000000-0000-0000-0000-000000000000"
  client_secret = "microsoft-secret"
`),
			ConfigPlanChecks: planned(socialProviderAddress, plancheck.ResourceActionDestroyBeforeCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(socialProviderAddress, "microsoft", knownvalue.ObjectExact(map[string]knownvalue.Check{"tenant": knownvalue.StringExact("common")})),
			},
		},
		resource.TestStep{
			Config: childConfig(project, "social_provider", `
  slug          = "microsoft"
  kind          = "microsoft"
  client_id     = "00000000-0000-0000-0000-000000000000"
  client_secret = "microsoft-secret"
  microsoft = {
    tenant = "organizations"
  }
`),
			ConfigPlanChecks:  planned(socialProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(socialProviderAddress, "microsoft", knownvalue.ObjectExact(map[string]knownvalue.Check{"tenant": knownvalue.StringExact("organizations")}))},
		},
	)
}

func TestAccSocialProviderOidc(t *testing.T) {
	project := unique("oidcsocial")
	const gitlabAddress = "emailauthn_social_provider.gitlab"
	issuerConfig := func(idp, scopes, secret string) string {
		return configf(projectBlock(project)+`
resource "emailauthn_project" "idp" {
  display_name = "%[1]s-idp"
}

resource "emailauthn_project" "idp2" {
  display_name = "%[1]s-idp2"
}

resource "emailauthn_social_provider" "test" {
  project      = emailauthn_project.test.id
  slug         = "corp"
  kind         = "oidc"
  display_name = "Corp SSO"
  client_id    = "corp-client"
  %[4]s
  oidc = {
    issuer = emailauthn_project.%[2]s.issuer
    scopes = %[3]s
  }
}

resource "emailauthn_social_provider" "gitlab" {
  project       = emailauthn_project.test.id
  slug          = "gitlab"
  kind          = "gitlab"
  client_id     = "gitlab-client"
  client_secret = "gitlab-secret"
  gitlab = {
    base_uri = emailauthn_project.%[2]s.issuer
  }
}
`, project, idp, scopes, secret)
	}
	secret := `client_secret = "corp-secret"`
	accTest(t,
		resource.TestStep{
			Config:      issuerConfig("idp", `["profile"]`, ""),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`The argument "client_secret" is required`),
		},
		resource.TestStep{
			Config:           issuerConfig("idp", `["profile"]`, secret),
			ConfigPlanChecks: planned(socialProviderAddress, plancheck.ResourceActionCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(socialProviderAddress, "oidc", knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"scopes":                 knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("profile")}),
					"trust_unverified_email": knownvalue.Bool(false),
				})),
			},
		},
		resource.TestStep{
			Config:            issuerConfig("idp", `["profile", "groups"]`, secret),
			ConfigPlanChecks:  planned(socialProviderAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(socialProviderAddress, "oidc", knownvalue.ObjectPartial(map[string]knownvalue.Check{"scopes": knownvalue.SetSizeExact(2)}))},
		},
		importStep(socialProviderAddress, "client_secret"),
		resource.TestStep{
			Config: issuerConfig("idp2", `["profile", "groups"]`, secret),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(socialProviderAddress, plancheck.ResourceActionUpdate),
				plancheck.ExpectResourceAction(gitlabAddress, plancheck.ResourceActionUpdate),
			}},
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrPair(socialProviderAddress, "oidc.issuer", "emailauthn_project.idp2", "issuer"),
				resource.TestCheckResourceAttrPair(gitlabAddress, "gitlab.base_uri", "emailauthn_project.idp2", "issuer"),
				resource.TestCheckResourceAttr(socialProviderAddress, "client_secret", "corp-secret"),
				resource.TestCheckResourceAttr(gitlabAddress, "client_secret", "gitlab-secret"),
			),
		},
	)
}
