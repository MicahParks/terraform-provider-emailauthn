package provider

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

const (
	policyAddress   = "emailauthn_sign_in_policy.test"
	brandingAddress = "emailauthn_branding.test"
	abuseAddress    = "emailauthn_abuse_rules.test"
)

func singletonConfig(project, kind, body string) string {
	return configf(projectBlock(project)+`
resource "emailauthn_%s" "test" {
  project = emailauthn_project.test.id
%s
}
`, kind, body)
}

func TestAccSignInPolicy(t *testing.T) {
	project := unique("policy")
	first := `
  password_enabled        = true
  password_min_length     = 12
  mfa                     = "optional"
  mfa_totp                = true
  reauthentication_window = "15m"
`
	second := `
  password_enabled        = true
  password_min_length     = 20
  mfa                     = "off"
  sign_ups_enabled        = false
  one_email_per_user      = false
  email_preset            = "code_only"
  reauthentication_window = "1h0m0s"
`
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:           singletonConfig(project, "sign_in_policy", first),
			ConfigPlanChecks: planned(policyAddress, plancheck.ResourceActionCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(policyAddress, "password_enabled", knownvalue.Bool(true)),
				has(policyAddress, "password_min_length", knownvalue.Int64Exact(12)),
				has(policyAddress, "mfa", knownvalue.StringExact("optional")),
				has(policyAddress, "email_enabled", knownvalue.Bool(true)),
				has(policyAddress, "one_email_per_user", knownvalue.Bool(true)),
				has(policyAddress, "email_preset", knownvalue.StringExact("code_and_link")),
				has(policyAddress, "reauthentication_window", knownvalue.StringExact("15m")),
			},
		},
		resource.TestStep{
			Config:           singletonConfig(project, "sign_in_policy", second),
			ConfigPlanChecks: planned(policyAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(policyAddress, "password_min_length", knownvalue.Int64Exact(20)),
				has(policyAddress, "mfa", knownvalue.StringExact("off")),
				has(policyAddress, "mfa_totp", knownvalue.Bool(true)),
				has(policyAddress, "sign_ups_enabled", knownvalue.Bool(false)),
				has(policyAddress, "one_email_per_user", knownvalue.Bool(false)),
				has(policyAddress, "email_preset", knownvalue.StringExact("code_only")),
			},
			Check: capture(&state),
		},
		importStep(policyAddress),
		resource.TestStep{
			PreConfig: outside(t, &state, policyAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.SignInPolicies.UpdateSignInPolicy(ctx, adminv1.UpdateSignInPolicyRequest_builder{
					SignInPolicy: adminv1.SignInPolicy_builder{Name: proto.String(name), PasswordMinLength: proto.Int32(30)}.Build(),
					UpdateMask:   mask([]string{"password_min_length"}),
				}.Build())
				return err
			}),
			Config:            singletonConfig(project, "sign_in_policy", second),
			ConfigPlanChecks:  planned(policyAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(policyAddress, "password_min_length", knownvalue.Int64Exact(20))},
			Check:             capture(&state),
		},
		resource.TestStep{
			PreConfig:        outside(t, &state, policyAddress, deleteProject),
			Config:           singletonConfig(project, "sign_in_policy", second),
			ConfigPlanChecks: planned(policyAddress, plancheck.ResourceActionCreate, plancheck.ExpectResourceAction(projectAddress, plancheck.ResourceActionCreate)),
		},
	)
}

func TestAccBranding(t *testing.T) {
	project := unique("branding")
	first := `
  product_name = "Acme"
  brand_color  = "#1d4ed8"
  terms_uri    = "https://acme.example.com/terms"
`
	second := `
  product_name = "Acme Cloud"
  brand_color  = "#0f766e"
  terms_uri    = ""
  footer_text  = "Acme, Inc."
`
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:           singletonConfig(project, "branding", first),
			ConfigPlanChecks: planned(brandingAddress, plancheck.ResourceActionCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(brandingAddress, "product_name", knownvalue.StringExact("Acme")),
				has(brandingAddress, "terms_uri", knownvalue.StringExact("https://acme.example.com/terms")),
				has(brandingAddress, "logo_uri", knownvalue.StringExact("")),
			},
		},
		resource.TestStep{
			Config:           singletonConfig(project, "branding", second),
			ConfigPlanChecks: planned(brandingAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(brandingAddress, "product_name", knownvalue.StringExact("Acme Cloud")),
				has(brandingAddress, "terms_uri", knownvalue.StringExact("")),
				has(brandingAddress, "footer_text", knownvalue.StringExact("Acme, Inc.")),
			},
			Check: capture(&state),
		},
		importStep(brandingAddress),
		resource.TestStep{
			PreConfig: outside(t, &state, brandingAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.Branding.UpdateBranding(ctx, adminv1.UpdateBrandingRequest_builder{
					Branding:   adminv1.Branding_builder{Name: proto.String(name), BrandColor: proto.String("#b91c1c")}.Build(),
					UpdateMask: mask([]string{"brand_color"}),
				}.Build())
				return err
			}),
			Config:            singletonConfig(project, "branding", second),
			ConfigPlanChecks:  planned(brandingAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(brandingAddress, "brand_color", knownvalue.StringExact("#0f766e"))},
			Check:             capture(&state),
		},
		resource.TestStep{
			PreConfig:        outside(t, &state, brandingAddress, deleteProject),
			Config:           singletonConfig(project, "branding", second),
			ConfigPlanChecks: planned(brandingAddress, plancheck.ResourceActionCreate),
		},
	)
}

func TestAccAbuseRules(t *testing.T) {
	project := unique("abuse")
	first := `
  challenges_per_email_per_hour = 3
  blocked_email_domains         = ["spam.example"]
  block_disposable_emails       = true
  captcha_provider              = "turnstile"
  captcha_site_key              = "1x00000000000000000000AA"
  captcha_secret                = "1x0000000000000000000000000000000AA"
`
	second := `
  challenges_per_email_per_hour   = 4
  failed_sign_ins_per_ip_per_hour = 0
  blocked_email_domains           = []
  allowed_email_domains           = ["acme.example"]
  block_disposable_emails         = true
  captcha_provider                = "turnstile"
  captcha_site_key                = "1x00000000000000000000AA"
  captcha_secret                  = "2x0000000000000000000000000000000AA"
`
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:      singletonConfig(project, "abuse_rules", "  captcha_provider = \"none\"\n  captcha_secret = \"unused\""),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`captcha_secret belongs to captcha_provider`),
		},
		resource.TestStep{
			Config:           singletonConfig(project, "abuse_rules", first),
			ConfigPlanChecks: planned(abuseAddress, plancheck.ResourceActionCreate, sensitive(abuseAddress, "captcha_secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(abuseAddress, "challenges_per_email_per_hour", knownvalue.Int64Exact(3)),
				has(abuseAddress, "challenges_per_ip_per_hour", knownvalue.Int64Exact(30)),
				has(abuseAddress, "captcha_provider", knownvalue.StringExact("turnstile")),
			},
		},
		resource.TestStep{
			Config:           singletonConfig(project, "abuse_rules", second),
			ConfigPlanChecks: planned(abuseAddress, plancheck.ResourceActionUpdate, sensitive(abuseAddress, "captcha_secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(abuseAddress, "challenges_per_email_per_hour", knownvalue.Int64Exact(4)),
				has(abuseAddress, "failed_sign_ins_per_ip_per_hour", knownvalue.Int64Exact(0)),
				has(abuseAddress, "blocked_email_domains", knownvalue.SetSizeExact(0)),
				has(abuseAddress, "allowed_email_domains", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("acme.example")})),
			},
			Check: capture(&state),
		},
		resource.TestStep{
			Config:            singletonConfig(project, "abuse_rules", strings.Replace(second, "turnstile", "hcaptcha", 1)),
			ConfigPlanChecks:  planned(abuseAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(abuseAddress, "captcha_provider", knownvalue.StringExact("hcaptcha"))},
		},
		resource.TestStep{
			Config:           singletonConfig(project, "abuse_rules", second),
			ConfigPlanChecks: planned(abuseAddress, plancheck.ResourceActionUpdate),
			Check:            capture(&state),
		},
		importStep(abuseAddress, "captcha_secret"),
		resource.TestStep{
			PreConfig: outside(t, &state, abuseAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.AbuseRules.UpdateAbuseRules(ctx, adminv1.UpdateAbuseRulesRequest_builder{
					AbuseRules: adminv1.AbuseRules_builder{Name: proto.String(name), ChallengesPerEmailPerHour: proto.Int32(9)}.Build(),
					UpdateMask: mask([]string{"challenges_per_email_per_hour"}),
				}.Build())
				return err
			}),
			Config:            singletonConfig(project, "abuse_rules", second),
			ConfigPlanChecks:  planned(abuseAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(abuseAddress, "challenges_per_email_per_hour", knownvalue.Int64Exact(4))},
			Check:             capture(&state),
		},
		resource.TestStep{
			PreConfig:        outside(t, &state, abuseAddress, deleteProject),
			Config:           singletonConfig(project, "abuse_rules", second),
			ConfigPlanChecks: planned(abuseAddress, plancheck.ResourceActionCreate),
		},
	)
}
