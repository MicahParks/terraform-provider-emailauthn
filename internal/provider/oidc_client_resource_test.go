package provider

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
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
)

const oidcClientAddress = "emailauthn_oidc_client.test"

func oidcClientConfig(project, body string) string {
	return configf(projectBlock(project)+`
resource "emailauthn_group" "staff" {
  project      = emailauthn_project.test.id
  display_name = "Staff"
}

resource "emailauthn_oidc_client" "test" {
  project = emailauthn_project.test.id
%s
}
`, body)
}

func TestAccOidcClient(t *testing.T) {
	project := unique("oidc")
	dir := t.TempDir()
	logoA, shaA := pngFile(t, dir, "a.png", 64, color.RGBA{R: 200, A: 255})
	logoB, shaB := pngFile(t, dir, "b.png", 64, color.RGBA{B: 200, A: 255})
	logoC, shaC := pngFile(t, dir, "c.png", 64, color.RGBA{G: 200, A: 255})
	notImage := filepath.Join(dir, "logo.svg")
	if err := os.WriteFile(notImage, []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := fmt.Sprintf(`
  display_name   = "Acme Web"
  kind           = "confidential"
  redirect_uris  = ["https://app.example.com/callback"]
  allowed_groups = [emailauthn_group.staff.id]
  logo_path      = %q
`, logoA)
	second := `
  display_name              = "Acme Portal"
  kind                      = "confidential"
  redirect_uris             = ["https://app.example.com/callback", "https://app.example.com/other"]
  post_logout_redirect_uris = ["https://app.example.com/"]
  always_reauthenticate     = true
  introspection_allowed     = true
`
	withLogo := func(body, file string) string { return body + fmt.Sprintf("\n  logo_path = %q\n", file) }
	rotated := withLogo(second+"\n  secret_version = 2\n", "")
	secrets := statecheck.CompareValue(compare.ValuesDiffer())
	clientID := statecheck.CompareValue(compare.ValuesSame())
	logoURI := regexp.MustCompile(`/clients/[^/]+/logo`)
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:      oidcClientConfig(project, `display_name = "x"`+"\n  kind = \"public\"\n  introspection_allowed = true"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`introspection_allowed is for confidential clients only`),
		},
		resource.TestStep{
			Config:      oidcClientConfig(project, withLogo(`display_name = "x"`+"\n  kind = \"public\"", notImage)),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`not\s+a\s+PNG\s+or\s+JPEG\s+image`),
		},
		resource.TestStep{
			Config:           oidcClientConfig(project, first),
			ConfigPlanChecks: planned(oidcClientAddress, plancheck.ResourceActionCreate, sensitive(oidcClientAddress, "client_secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(oidcClientAddress, "id", knownvalue.StringRegexp(regexp.MustCompile(`^projects/[^/]+/oidcClients/[^/]+$`))),
				has(oidcClientAddress, "client_secret", knownvalue.StringRegexp(regexp.MustCompile(`^ea_cs_`))),
				has(oidcClientAddress, "client_secret_name", knownvalue.StringRegexp(regexp.MustCompile(`/secrets/`))),
				has(oidcClientAddress, "secrets", knownvalue.ListSizeExact(1)),
				has(oidcClientAddress, "allowed_groups", knownvalue.SetSizeExact(1)),
				has(oidcClientAddress, "secret_version", knownvalue.Int64Exact(1)),
				has(oidcClientAddress, "logo_sha256", knownvalue.StringExact(shaA)),
				has(oidcClientAddress, "logo_uri", knownvalue.StringRegexp(logoURI)),
				etagged(oidcClientAddress),
				secrets.AddStateValue(oidcClientAddress, tfjsonpath.New("client_secret")),
				clientID.AddStateValue(oidcClientAddress, tfjsonpath.New("client_id")),
			},
		},
		resource.TestStep{
			Config:           oidcClientConfig(project, withLogo(second, logoB)),
			ConfigPlanChecks: planned(oidcClientAddress, plancheck.ResourceActionUpdate, sensitive(oidcClientAddress, "client_secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(oidcClientAddress, "display_name", knownvalue.StringExact("Acme Portal")),
				has(oidcClientAddress, "redirect_uris", knownvalue.ListSizeExact(2)),
				has(oidcClientAddress, "allowed_groups", knownvalue.SetSizeExact(0)),
				has(oidcClientAddress, "introspection_allowed", knownvalue.Bool(true)),
				has(oidcClientAddress, "client_secret", knownvalue.StringRegexp(regexp.MustCompile(`^ea_cs_`))),
				has(oidcClientAddress, "logo_sha256", knownvalue.StringExact(shaB)),
				clientID.AddStateValue(oidcClientAddress, tfjsonpath.New("client_id")),
			},
		},
		resource.TestStep{
			PreConfig: func() {
				content, err := os.ReadFile(logoC)
				if err == nil {
					err = os.WriteFile(logoB, content, 0o600)
				}
				if err != nil {
					t.Fatal(err)
				}
			},
			Config:            oidcClientConfig(project, withLogo(second, logoB)),
			ConfigPlanChecks:  planned(oidcClientAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(oidcClientAddress, "logo_sha256", knownvalue.StringExact(shaC))},
		},
		staleEtag(t, oidcClientConfig(project, withLogo(second, logoA)), oidcClientAddress, func(ctx context.Context, c *client.Client, name string) error {
			_, err := c.OidcClients.UpdateOidcClient(ctx, adminv1.UpdateOidcClientRequest_builder{
				OidcClient: adminv1.OidcClient_builder{Name: proto.String(name), DisplayName: proto.String("changed after the plan")}.Build(),
				UpdateMask: mask([]string{"display_name"}),
			}.Build())
			return err
		}),
		resource.TestStep{
			Config:           oidcClientConfig(project, rotated),
			ConfigPlanChecks: planned(oidcClientAddress, plancheck.ResourceActionUpdate, sensitive(oidcClientAddress, "client_secret")),
			ConfigStateChecks: []statecheck.StateCheck{
				has(oidcClientAddress, "display_name", knownvalue.StringExact("Acme Portal")),
				has(oidcClientAddress, "client_secret", knownvalue.StringRegexp(regexp.MustCompile(`^ea_cs_`))),
				has(oidcClientAddress, "secrets", knownvalue.ListSizeExact(1)),
				has(oidcClientAddress, "logo_sha256", knownvalue.StringExact("")),
				has(oidcClientAddress, "logo_uri", knownvalue.StringExact("")),
				secrets.AddStateValue(oidcClientAddress, tfjsonpath.New("client_secret")),
				clientID.AddStateValue(oidcClientAddress, tfjsonpath.New("client_id")),
			},
			Check: capture(&state),
		},
		importStep(oidcClientAddress, "client_secret", "client_secret_name", "secret_version", "logo_path"),
		resource.TestStep{
			PreConfig: outside(t, &state, oidcClientAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.OidcClients.UpdateOidcClient(ctx, adminv1.UpdateOidcClientRequest_builder{
					OidcClient: adminv1.OidcClient_builder{Name: proto.String(name), RedirectUris: []string{"https://evil.example.com/callback"}}.Build(),
					UpdateMask: mask([]string{"redirect_uris"}),
				}.Build())
				return err
			}),
			Config:            oidcClientConfig(project, rotated),
			ConfigPlanChecks:  planned(oidcClientAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(oidcClientAddress, "redirect_uris", knownvalue.ListSizeExact(2))},
			Check:             capture(&state),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, oidcClientAddress, func(ctx context.Context, c *client.Client, name string) error {
				content, err := os.ReadFile(logoA)
				if err != nil {
					return err
				}
				_, err = c.OidcClients.UploadOidcClientLogo(ctx, adminv1.UploadOidcClientLogoRequest_builder{Name: proto.String(name), Content: content}.Build())
				return err
			}),
			Config:           oidcClientConfig(project, rotated),
			ConfigPlanChecks: planned(oidcClientAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(oidcClientAddress, "logo_sha256", knownvalue.StringExact("")),
				has(oidcClientAddress, "logo_uri", knownvalue.StringExact("")),
			},
			Check: capture(&state),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, oidcClientAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.OidcClients.DeleteOidcClient(ctx, adminv1.DeleteOidcClientRequest_builder{Name: proto.String(name)}.Build())
				return err
			}),
			Config:           oidcClientConfig(project, rotated),
			ConfigPlanChecks: planned(oidcClientAddress, plancheck.ResourceActionCreate),
		},
		resource.TestStep{
			Config: oidcClientConfig(project, `
  display_name  = "Acme iOS"
  kind          = "public"
  redirect_uris = ["com.example.acme:/callback"]
`),
			ConfigPlanChecks: planned(oidcClientAddress, plancheck.ResourceActionDestroyBeforeCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(oidcClientAddress, "client_secret", knownvalue.Null()),
				has(oidcClientAddress, "secrets", knownvalue.ListSizeExact(0)),
			},
		},
		importStep(oidcClientAddress),
	)
}
