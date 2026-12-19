package provider

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"uuid"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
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

var protoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"emailauthn": providerserver.NewProtocol6WithError(New("test")()),
}

const providerBlock = `
terraform {
  required_providers {
    emailauthn = {
      source = "registry.terraform.io/MicahParks/emailauthn"
    }
  }
}

provider "emailauthn" {}
`

func config(body string) string {
	return providerBlock + body
}

func configf(format string, args ...any) string {
	return providerBlock + fmt.Sprintf(format, args...)
}

func preCheck(t *testing.T) {
	t.Helper()
	for _, name := range []string{EnvEndpoint, EnvToken} {
		if os.Getenv(name) == "" {
			t.Fatalf("%s must be set for acceptance tests; run them with just testacc", name)
		}
	}
}

func testClient(t *testing.T) *client.Client {
	t.Helper()
	c, err := client.New(os.Getenv(EnvEndpoint), os.Getenv(EnvToken), "terraform-provider-emailauthn-test")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func accTest(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps:                    steps,
	})
}

func unique(label string) string {
	return "tfacc-" + label + "-" + strings.ReplaceAll(uuid.New().String(), "-", "")[:10]
}

func attribute(s *terraform.State, address, key string) (string, error) {
	rs, ok := s.RootModule().Resources[address]
	if !ok {
		return "", fmt.Errorf("%s is not in state", address)
	}
	value, ok := rs.Primary.Attributes[key]
	if !ok {
		return "", fmt.Errorf("%s has no %s", address, key)
	}
	return value, nil
}

// outside runs fn against the instance directly, between two steps, as a change made outside
// Terraform; it reads the resource's id from the state the previous step left.
func outside(t *testing.T, state **terraform.State, address string, fn func(ctx context.Context, c *client.Client, name string) error) func() {
	return func() {
		t.Helper()
		name, err := attribute(*state, address, "id")
		if err != nil {
			t.Fatal(err)
		}
		if err := fn(context.Background(), testClient(t), name); err != nil {
			t.Fatal(err)
		}
	}
}

func capture(state **terraform.State) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		*state = s
		return nil
	}
}

func planned(address string, action plancheck.ResourceActionType, more ...plancheck.PlanCheck) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: append([]plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)}, more...)}
}

func sensitive(address string, attribute ...string) plancheck.PlanCheck {
	p := tfjsonpath.New(attribute[0])
	for _, step := range attribute[1:] {
		p = p.AtMapKey(step)
	}
	return plancheck.ExpectSensitiveValue(address, p)
}

func has(address, attribute string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, tfjsonpath.New(attribute), value)
}

// etagged checks the resource holds an etag, the quoted version the instance gives it.
func etagged(address string) statecheck.StateCheck {
	return has(address, "etag", knownvalue.StringRegexp(regexp.MustCompile(`^"[0-9a-z]+"$`)))
}

// changedAfterPlan is a plan check that changes the planned resource outside Terraform after the
// plan and before the apply, as someone working while a saved plan waits would.
type changedAfterPlan struct {
	t       *testing.T
	address string
	change  func(ctx context.Context, c *client.Client, name string) error
}

func (p changedAfterPlan) CheckPlan(ctx context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Address != p.address {
			continue
		}
		before, _ := rc.Change.Before.(map[string]any)
		name, _ := before["id"].(string)
		if name == "" {
			resp.Error = fmt.Errorf("%s has no id before the plan", p.address)
			return
		}
		resp.Error = p.change(ctx, testClient(p.t), name)
		return
	}
	resp.Error = fmt.Errorf("%s is not in the plan", p.address)
}

// staleEtag plans body, changes the resource outside Terraform before the apply, and expects the
// apply to be refused because the etag it sends is stale. The state keeps the stale etag, so the
// step after it must apply a configuration, which refreshes it.
func staleEtag(t *testing.T, body, address string, change func(ctx context.Context, c *client.Client, name string) error) resource.TestStep {
	return resource.TestStep{
		Config: body,
		ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
			changedAfterPlan{t: t, address: address, change: change},
		}},
		ExpectError: regexp.MustCompile(`changed\s+outside\s+Terraform\s+since\s+the\s+last\s+refresh`),
	}
}

// pngFile writes a size×size PNG of one color and returns its path and SHA-256.
func pngFile(t *testing.T, dir, name string, size int, c color.Color) (string, string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for x := range size {
		for y := range size {
			img.Set(x, y, c)
		}
	}
	file := filepath.Join(dir, name)
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	sum, _, err := fileSHA256(file)
	if err != nil {
		t.Fatal(err)
	}
	return file, sum
}

func importStep(address string, ignore ...string) resource.TestStep {
	return resource.TestStep{
		ResourceName:                         address,
		ImportState:                          true,
		ImportStateVerify:                    true,
		ImportStateVerifyIdentifierAttribute: "id",
		ImportStateVerifyIgnore:              ignore,
	}
}

func projectBlock(name string) string {
	return fmt.Sprintf(`
resource "emailauthn_project" "test" {
  display_name = %q
}
`, name)
}

func deleteProject(ctx context.Context, c *client.Client, name string) error {
	_, err := c.Projects.DeleteProject(ctx, adminv1.DeleteProjectRequest_builder{Name: proto.String(projectOf(name))}.Build())
	return err
}
