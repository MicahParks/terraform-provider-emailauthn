package provider

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
	emailauthnv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/v1"
)

const (
	apiKeyAddress  = "emailauthn_api_key.test"
	webhookAddress = "emailauthn_webhook_endpoint.test"
	groupAddress   = "emailauthn_group.test"
)

func childConfig(project, kind, body string) string {
	return singletonConfig(project, kind, body)
}

func TestAccApiKey(t *testing.T) {
	project := unique("apikey")
	secret := `
  display_name = "backend"
  kind         = "secret"
  expire_time  = "2040-01-01T00:00:00+01:00"
`
	renamed := `
  display_name = "backend-2"
  kind         = "secret"
  expire_time  = "2040-01-01T00:00:00+01:00"
`
	sameKey := statecheck.CompareValue(compare.ValuesSame())
	sameSecret := statecheck.CompareValue(compare.ValuesSame())
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:           childConfig(project, "api_key", secret),
			ConfigPlanChecks: planned(apiKeyAddress, plancheck.ResourceActionCreate, sensitive(apiKeyAddress, "secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(apiKeyAddress, "id", knownvalue.StringRegexp(regexp.MustCompile(`^projects/[^/]+/apiKeys/[^/]+$`))),
				has(apiKeyAddress, "secret", knownvalue.StringRegexp(regexp.MustCompile(`^ea_sk_`))),
				has(apiKeyAddress, "expire_time", knownvalue.StringExact("2040-01-01T00:00:00+01:00")),
				has(apiKeyAddress, "creator", knownvalue.StringExact("bootstrap")),
				sameKey.AddStateValue(apiKeyAddress, tfjsonpath.New("id")),
				sameSecret.AddStateValue(apiKeyAddress, tfjsonpath.New("secret")),
			},
		},
		resource.TestStep{
			Config:           childConfig(project, "api_key", renamed),
			ConfigPlanChecks: planned(apiKeyAddress, plancheck.ResourceActionUpdate, sensitive(apiKeyAddress, "secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(apiKeyAddress, "display_name", knownvalue.StringExact("backend-2")),
				has(apiKeyAddress, "expire_time", knownvalue.StringExact("2040-01-01T00:00:00+01:00")),
				sameKey.AddStateValue(apiKeyAddress, tfjsonpath.New("id")),
				sameSecret.AddStateValue(apiKeyAddress, tfjsonpath.New("secret")),
			},
			Check: capture(&state),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, apiKeyAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.ApiKeys.UpdateApiKey(ctx, adminv1.UpdateApiKeyRequest_builder{
					ApiKey:     adminv1.ApiKey_builder{Name: proto.String(name), DisplayName: proto.String("renamed outside")}.Build(),
					UpdateMask: mask([]string{"display_name"}),
				}.Build())
				return err
			}),
			Config:           childConfig(project, "api_key", renamed),
			ConfigPlanChecks: planned(apiKeyAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(apiKeyAddress, "display_name", knownvalue.StringExact("backend-2")),
				sameKey.AddStateValue(apiKeyAddress, tfjsonpath.New("id")),
			},
			Check: capture(&state),
		},
		importStep(apiKeyAddress, "secret", "expire_time"),
		resource.TestStep{
			PreConfig: outside(t, &state, apiKeyAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.ApiKeys.RevokeApiKey(ctx, adminv1.RevokeApiKeyRequest_builder{Name: proto.String(name)}.Build())
				return err
			}),
			Config:           childConfig(project, "api_key", renamed),
			ConfigPlanChecks: planned(apiKeyAddress, plancheck.ResourceActionCreate),
		},
		resource.TestStep{
			Config: childConfig(project, "api_key", `
  display_name = "browser"
  kind         = "publishable"
`),
			ConfigPlanChecks: planned(apiKeyAddress, plancheck.ResourceActionDestroyBeforeCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(apiKeyAddress, "secret", knownvalue.StringRegexp(regexp.MustCompile(`^ea_pk_`))),
				has(apiKeyAddress, "expire_time", knownvalue.Null()),
			},
		},
		importStep(apiKeyAddress),
	)
}

func TestAccWebhookEndpoint(t *testing.T) {
	project := unique("webhook")
	first := `
  uri         = "https://hooks.example.com/emailauthn"
  event_types = ["user.created", "sign_in_policy.updated"]
`
	second := `
  uri      = "https://hooks.example.com/v2"
  disabled = true
`
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:           childConfig(project, "webhook_endpoint", first),
			ConfigPlanChecks: planned(webhookAddress, plancheck.ResourceActionCreate, sensitive(webhookAddress, "secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(webhookAddress, "secret", knownvalue.StringRegexp(regexp.MustCompile(`^whsec_`))),
				has(webhookAddress, "event_types", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("user.created"), knownvalue.StringExact("sign_in_policy.updated")})),
				has(webhookAddress, "disabled", knownvalue.Bool(false)),
			},
		},
		resource.TestStep{
			Config:           childConfig(project, "webhook_endpoint", second),
			ConfigPlanChecks: planned(webhookAddress, plancheck.ResourceActionUpdate, sensitive(webhookAddress, "secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(webhookAddress, "uri", knownvalue.StringExact("https://hooks.example.com/v2")),
				has(webhookAddress, "event_types", knownvalue.SetSizeExact(0)),
				has(webhookAddress, "disabled", knownvalue.Bool(true)),
				has(webhookAddress, "secret", knownvalue.StringRegexp(regexp.MustCompile(`^whsec_`))),
			},
			Check: capture(&state),
		},
		importStep(webhookAddress, "secret"),
		resource.TestStep{
			PreConfig: outside(t, &state, webhookAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.Webhooks.UpdateWebhookEndpoint(ctx, adminv1.UpdateWebhookEndpointRequest_builder{
					WebhookEndpoint: adminv1.WebhookEndpoint_builder{Name: proto.String(name), EventTypes: []emailauthnv1.EventType{emailauthnv1.EventType_EVENT_TYPE_USER_DELETED}}.Build(),
					UpdateMask:      mask([]string{"event_types"}),
				}.Build())
				return err
			}),
			Config:            childConfig(project, "webhook_endpoint", second),
			ConfigPlanChecks:  planned(webhookAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(webhookAddress, "event_types", knownvalue.SetSizeExact(0))},
			Check:             capture(&state),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, webhookAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.Webhooks.DeleteWebhookEndpoint(ctx, adminv1.DeleteWebhookEndpointRequest_builder{Name: proto.String(name)}.Build())
				return err
			}),
			Config:           childConfig(project, "webhook_endpoint", second),
			ConfigPlanChecks: planned(webhookAddress, plancheck.ResourceActionCreate),
		},
	)
}

func TestAccGroup(t *testing.T) {
	project := unique("group")
	first := `
  display_name      = "Staff"
  description       = "Everyone at Acme"
  auto_join         = "domains"
  auto_join_domains = ["acme.example"]
`
	second := `
  display_name = "Employees"
  auto_join    = "everyone"
`
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:      childConfig(project, "group", `display_name = "x"`+"\n  auto_join = \"domains\""),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`needs at least one domain`),
		},
		resource.TestStep{
			Config:           childConfig(project, "group", first),
			ConfigPlanChecks: planned(groupAddress, plancheck.ResourceActionCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(groupAddress, "id", knownvalue.StringRegexp(regexp.MustCompile(`^projects/[^/]+/groups/[^/]+$`))),
				has(groupAddress, "auto_join", knownvalue.StringExact("domains")),
				has(groupAddress, "member_count", knownvalue.Int64Exact(0)),
				etagged(groupAddress),
			},
		},
		resource.TestStep{
			Config:           childConfig(project, "group", second),
			ConfigPlanChecks: planned(groupAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(groupAddress, "display_name", knownvalue.StringExact("Employees")),
				has(groupAddress, "description", knownvalue.StringExact("")),
				has(groupAddress, "auto_join", knownvalue.StringExact("everyone")),
				has(groupAddress, "auto_join_domains", knownvalue.SetSizeExact(0)),
			},
			Check: capture(&state),
		},
		importStep(groupAddress),
		resource.TestStep{
			PreConfig: outside(t, &state, groupAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.Groups.UpdateProjectGroup(ctx, adminv1.UpdateProjectGroupRequest_builder{
					Group:      emailauthnv1.Group_builder{Name: proto.String(name), Description: proto.String("changed outside")}.Build(),
					UpdateMask: mask([]string{"description"}),
				}.Build())
				return err
			}),
			Config:            childConfig(project, "group", second),
			ConfigPlanChecks:  planned(groupAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(groupAddress, "description", knownvalue.StringExact(""))},
			Check:             capture(&state),
		},
		staleEtag(t, childConfig(project, "group", strings.Replace(second, "Employees", "Workers", 1)), groupAddress, func(ctx context.Context, c *client.Client, name string) error {
			_, err := c.Groups.UpdateProjectGroup(ctx, adminv1.UpdateProjectGroupRequest_builder{
				Group:      emailauthnv1.Group_builder{Name: proto.String(name), Description: proto.String("changed after the plan")}.Build(),
				UpdateMask: mask([]string{"description"}),
			}.Build())
			return err
		}),
		resource.TestStep{
			Config:           childConfig(project, "group", second),
			ConfigPlanChecks: planned(groupAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(groupAddress, "display_name", knownvalue.StringExact("Employees")),
				has(groupAddress, "description", knownvalue.StringExact("")),
			},
		},
		resource.TestStep{
			PreConfig: outside(t, &state, groupAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.Groups.DeleteProjectGroup(ctx, adminv1.DeleteProjectGroupRequest_builder{Name: proto.String(name)}.Build())
				return err
			}),
			Config:           childConfig(project, "group", second),
			ConfigPlanChecks: planned(groupAddress, plancheck.ResourceActionCreate),
		},
	)
}
