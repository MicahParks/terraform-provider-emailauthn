package provider

import (
	"context"
	"regexp"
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

const projectAddress = "emailauthn_project.test"

func projectConfig(name, settings string) string {
	return configf(`
resource "emailauthn_project" "test" {
  display_name = %q
%s
}
`, name, settings)
}

func TestAccProject(t *testing.T) {
	name := unique("project")
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config: projectConfig(name, `
  redirect_uris      = ["https://app.example.com/callback"]
  allowed_origins    = ["https://app.example.com"]
  challenge_lifetime = "15m"
  code_length        = 8
`),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(projectAddress, plancheck.ResourceActionCreate),
				plancheck.ExpectSensitiveValue(projectAddress, tfjsonpath.New("default_secret_key")),
			}},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^projects/[^/]+$`))),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("display_name"), knownvalue.StringExact(name)),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("challenge_lifetime"), knownvalue.StringExact("15m")),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("code_length"), knownvalue.Int64Exact(8)),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("max_attempts"), knownvalue.Int64Exact(5)),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("access_token_lifetime"), knownvalue.StringExact("10m0s")),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("default_secret_key"), knownvalue.StringRegexp(regexp.MustCompile(`^ea_sk_`))),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("default_publishable_key"), knownvalue.StringRegexp(regexp.MustCompile(`^ea_pk_`))),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("issuer"), knownvalue.StringRegexp(regexp.MustCompile(`/api/projects/`))),
			},
		},
		resource.TestStep{
			Config: projectConfig(name+"-renamed", `
  redirect_uris         = ["https://app.example.com/callback", "https://app.example.com/other"]
  allowed_origins       = []
  challenge_lifetime    = "20m0s"
  code_length           = 6
  max_attempts          = 3
  session_idle_lifetime = "168h0m0s"
`),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(projectAddress, plancheck.ResourceActionUpdate),
			}},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("display_name"), knownvalue.StringExact(name+"-renamed")),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("allowed_origins"), knownvalue.ListSizeExact(0)),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("max_attempts"), knownvalue.Int64Exact(3)),
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("default_secret_key"), knownvalue.StringRegexp(regexp.MustCompile(`^ea_sk_`))),
			},
			Check: capture(&state),
		},
		resource.TestStep{
			ResourceName:                         projectAddress,
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "id",
			ImportStateVerifyIgnore:              []string{"default_secret_key", "default_publishable_key"},
		},
		resource.TestStep{
			PreConfig: outside(t, &state, projectAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.Projects.UpdateProject(ctx, adminv1.UpdateProjectRequest_builder{
					Project:    adminv1.Project_builder{Name: proto.String(name), DisplayName: proto.String("changed outside"), CodeLength: proto.Int32(9)}.Build(),
					UpdateMask: mask([]string{"display_name", "code_length"}),
				}.Build())
				return err
			}),
			Config: projectConfig(name+"-renamed", `
  redirect_uris         = ["https://app.example.com/callback", "https://app.example.com/other"]
  allowed_origins       = []
  challenge_lifetime    = "20m0s"
  code_length           = 6
  max_attempts          = 3
  session_idle_lifetime = "168h0m0s"
`),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(projectAddress, plancheck.ResourceActionUpdate),
				plancheck.ExpectKnownValue(projectAddress, tfjsonpath.New("display_name"), knownvalue.StringExact(name+"-renamed")),
			}},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(projectAddress, tfjsonpath.New("code_length"), knownvalue.Int64Exact(6)),
			},
			Check: capture(&state),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, projectAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.Projects.DeleteProject(ctx, adminv1.DeleteProjectRequest_builder{Name: proto.String(name)}.Build())
				return err
			}),
			Config: projectConfig(name, ""),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(projectAddress, plancheck.ResourceActionCreate),
			}},
		},
	)
}
