package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccProjectDataSources(t *testing.T) {
	name := unique("lookup")
	body := projectBlock(name) + fmt.Sprintf(`
data "emailauthn_project" "by_id" {
  id = emailauthn_project.test.id
}

data "emailauthn_project" "by_name" {
  display_name = %q
  depends_on   = [emailauthn_project.test]
}

data "emailauthn_projects" "all" {
  depends_on = [emailauthn_project.test]
}
`, name)
	accTest(t,
		resource.TestStep{
			Config:      configf(`data "emailauthn_project" "nope" { display_name = "%s-missing" }`, name),
			ExpectError: regexp.MustCompile(`No project the token can see is named`),
		},
		resource.TestStep{
			Config: config(body),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.CompareValuePairs("data.emailauthn_project.by_id", tfjsonpath.New("id"), projectAddress, tfjsonpath.New("id"), compare.ValuesSame()),
				statecheck.CompareValuePairs("data.emailauthn_project.by_name", tfjsonpath.New("id"), projectAddress, tfjsonpath.New("id"), compare.ValuesSame()),
				statecheck.CompareValuePairs("data.emailauthn_project.by_name", tfjsonpath.New("issuer"), projectAddress, tfjsonpath.New("issuer"), compare.ValuesSame()),
				has("data.emailauthn_project.by_id", "role", knownvalue.StringExact("owner")),
				has("data.emailauthn_project.by_id", "captures_email", knownvalue.Bool(true)),
				has("data.emailauthn_project.by_id", "code_length", knownvalue.Int64Exact(6)),
				has("data.emailauthn_project.by_id", "challenge_lifetime", knownvalue.StringExact("10m0s")),
				has("data.emailauthn_projects.all", "projects", knownvalue.ListPartial(map[int]knownvalue.Check{})),
			},
		},
	)
}
