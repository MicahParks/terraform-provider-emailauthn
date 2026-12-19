package provider

import (
	"os"
	"regexp"
	"testing"

	tfconfig "github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
)

var starterPreamble = regexp.MustCompile(`(?s)terraform \{.*?\n\}\n\nprovider "emailauthn" \{\}\n`)

func TestAccStarter(t *testing.T) {
	raw, err := os.ReadFile("../../examples/starter/main.tf")
	if err != nil {
		t.Fatal(err)
	}
	body := starterPreamble.ReplaceAllString(string(raw), "")
	if body == string(raw) {
		t.Fatal("the starter's terraform and provider blocks were not found")
	}
	accTest(t, resource.TestStep{
		Config: config(body),
		ConfigVariables: tfconfig.Variables{
			"project_name":   tfconfig.StringVariable(unique("starter")),
			"app_url":        tfconfig.StringVariable("https://app.example.com"),
			"resend_api_key": tfconfig.StringVariable("re_test_starter"),
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownOutputValue("secret_key", knownvalue.StringRegexp(regexp.MustCompile(`^ea_sk_`))),
			statecheck.ExpectKnownOutputValue("oidc_client_secret", knownvalue.StringRegexp(regexp.MustCompile(`^ea_cs_`))),
			statecheck.ExpectKnownOutputValue("webhook_secret", knownvalue.StringRegexp(regexp.MustCompile(`^whsec_`))),
			statecheck.ExpectKnownOutputValue("issuer", knownvalue.StringRegexp(regexp.MustCompile(`/api/projects/`))),
			has("emailauthn_sign_in_policy.app", "mfa", knownvalue.StringExact("optional")),
		},
	})
}
