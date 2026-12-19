package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
	"uuid"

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
	invitationAddress = "emailauthn_invitation.test"
	memberAddress     = "emailauthn_member.test"
)

var loggedCode = regexp.MustCompile(`msg="local mode: email logged, not sent" to=(\S+) subject=(?:"(?:[^"\\]|\\.)*"|\S+) code=(\d+)`)

type dashboardSession struct {
	t       *testing.T
	origin  string
	cookies map[string]string
}

func (d *dashboardSession) call(method string, body, out any) {
	d.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		d.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, d.origin+"/api/emailauthn.dashboard.v1."+method, bytes.NewReader(raw))
	if err != nil {
		d.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", d.origin)
	for name, value := range d.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		d.t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, c := range resp.Cookies() {
		d.cookies[c.Name] = c.Value
	}
	if resp.StatusCode != http.StatusOK {
		var problem bytes.Buffer
		_, _ = problem.ReadFrom(resp.Body)
		d.t.Fatalf("%s: %d %s", method, resp.StatusCode, problem.String())
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			d.t.Fatal(err)
		}
	}
}

func loggedCodeFor(t *testing.T, email string, offset int) string {
	t.Helper()
	for range 100 {
		raw, err := os.ReadFile(os.Getenv("TESTACC_LOG"))
		if err != nil {
			t.Fatal(err)
		}
		var code string
		for _, m := range loggedCode.FindAllStringSubmatch(string(raw[min(offset, len(raw)):]), -1) {
			if m[1] == email {
				code = m[2]
			}
		}
		if code != "" {
			return code
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("no code was logged for %s", email)
	return ""
}

// signIn signs in to the dashboard as email, reading the code from the instance's log.
func signIn(t *testing.T, email string) *dashboardSession {
	t.Helper()
	d := &dashboardSession{t: t, origin: os.Getenv("TESTACC_PUBLIC_URL"), cookies: map[string]string{}}
	info, err := os.Stat(os.Getenv("TESTACC_LOG"))
	if err != nil {
		t.Fatal(err)
	}
	var created struct {
		SignIn struct {
			Name string `json:"name"`
		} `json:"signIn"`
	}
	d.call("SignInService/CreateSignIn", map[string]any{"intent": "FLOW_INTENT_SIGN_IN", "email": email, "locale": "en"}, &created)
	code := loggedCodeFor(t, email, int(info.Size()))
	d.call("SignInService/AdvanceSignIn", map[string]any{"name": created.SignIn.Name, "input": map[string]any{"emailCode": code}}, nil)
	return d
}

type dashboardAccount struct {
	Account struct {
		Name string `json:"name"`
	} `json:"account"`
	Invitations []struct {
		Name string `json:"name"`
	} `json:"invitations"`
}

// accept signs in to the dashboard as email and accepts every invitation the account holds.
func accept(t *testing.T, email string) *dashboardSession {
	t.Helper()
	d := signIn(t, email)
	var account dashboardAccount
	d.call("AccountService/GetAccount", map[string]any{}, &account)
	if len(account.Invitations) == 0 {
		t.Fatalf("%s holds no invitations", email)
	}
	for _, i := range account.Invitations {
		d.call("InvitationService/AcceptInvitation", map[string]any{"name": i.Name}, nil)
	}
	return d
}

// personalAccessToken creates a token for the session's account, which acts with its role in each
// project.
func (d *dashboardSession) personalAccessToken() string {
	d.t.Helper()
	var account dashboardAccount
	d.call("AccountService/GetAccount", map[string]any{}, &account)
	var created struct {
		PersonalAccessToken struct {
			Secret string `json:"secret"`
		} `json:"personalAccessToken"`
	}
	d.call("PersonalAccessTokenService/CreatePersonalAccessToken", map[string]any{
		"parent":              account.Account.Name,
		"personalAccessToken": map[string]any{"displayName": "tfacc"},
	}, &created)
	if created.PersonalAccessToken.Secret == "" {
		d.t.Fatal("the personal access token came back without its secret")
	}
	return created.PersonalAccessToken.Secret
}

// membershipConfig is a project with an invitation when invited names a role, and a member when
// role does.
func membershipConfig(project, email, invited, role string) string {
	body := projectBlock(project)
	if invited != "" {
		body += fmt.Sprintf(`
resource "emailauthn_invitation" "test" {
  project = emailauthn_project.test.id
  email   = %q
  role    = %q
}
`, email, invited)
	}
	if role != "" {
		body += fmt.Sprintf(`
resource "emailauthn_member" "test" {
  project = emailauthn_project.test.id
  email   = %q
  role    = %q
}
`, email, role)
	}
	return config(body)
}

// expireInvitation moves an invitation's expiry an hour into the past in the instance's database,
// which no API does.
func expireInvitation(ctx context.Context, _ *client.Client, name string) error {
	id, err := uuid.Parse(name[strings.LastIndex(name, "/")+1:])
	if err != nil {
		return fmt.Errorf("%s does not end in a UUID: %w", name, err)
	}
	container := os.Getenv("TESTACC_POSTGRES_CONTAINER")
	if container == "" {
		return errors.New("TESTACC_POSTGRES_CONTAINER is not set; run the acceptance tests with just testacc")
	}
	out, err := exec.CommandContext(ctx, "docker", "exec", container, "psql", "-U", "postgres", "-d", "emailauthn", "-v", "ON_ERROR_STOP=1",
		"-c", "UPDATE invitation SET expires_at = NOW() - INTERVAL '1 hour' WHERE id = '"+id.String()+"'").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "UPDATE 1") {
		return fmt.Errorf("expiring %s: %v: %s", name, err, out)
	}
	return nil
}

func TestAccInvitationAndMember(t *testing.T) {
	project := unique("members")
	email := unique("dev") + "@example.com"
	invitationName := knownvalue.StringRegexp(regexp.MustCompile(`^projects/[^/]+/invitations/[^/]+$`))
	setRole := func(role adminv1.MemberRole) func(ctx context.Context, c *client.Client, name string) error {
		return func(ctx context.Context, c *client.Client, name string) error {
			_, err := c.Members.UpdateMember(ctx, adminv1.UpdateMemberRequest_builder{
				Member:     adminv1.Member_builder{Name: proto.String(name), Role: role.Enum()}.Build(),
				UpdateMask: mask([]string{"role"}),
			}.Build())
			return err
		}
	}
	var state *terraform.State
	accTest(t,
		resource.TestStep{
			Config:           membershipConfig(project, email, "developer", ""),
			ConfigPlanChecks: planned(invitationAddress, plancheck.ResourceActionCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(invitationAddress, "id", invitationName),
				has(invitationAddress, "accepted", knownvalue.Bool(false)),
				has(invitationAddress, "expired", knownvalue.Bool(false)),
			},
			Check: capture(&state),
		},
		importStep(invitationAddress),
		resource.TestStep{
			PreConfig: outside(t, &state, invitationAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.Members.DeleteInvitation(ctx, adminv1.DeleteInvitationRequest_builder{Name: proto.String(name)}.Build())
				return err
			}),
			Config:           membershipConfig(project, email, "developer", ""),
			ConfigPlanChecks: planned(invitationAddress, plancheck.ResourceActionCreate),
		},
		resource.TestStep{
			Config:            membershipConfig(project, email, "viewer", ""),
			ConfigPlanChecks:  planned(invitationAddress, plancheck.ResourceActionDestroyBeforeCreate),
			ConfigStateChecks: []statecheck.StateCheck{has(invitationAddress, "role", knownvalue.StringExact("viewer"))},
			Check:             capture(&state),
		},
		resource.TestStep{
			PreConfig:          outside(t, &state, invitationAddress, expireInvitation),
			RefreshState:       true,
			Check:              resource.TestCheckResourceAttr(invitationAddress, "expired", "true"),
			RefreshPlanChecks:  resource.RefreshPlanChecks{PostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(invitationAddress, plancheck.ResourceActionDestroyBeforeCreate)}},
			ExpectNonEmptyPlan: true,
		},
		resource.TestStep{
			Config:           membershipConfig(project, email, "viewer", ""),
			ConfigPlanChecks: planned(invitationAddress, plancheck.ResourceActionDestroyBeforeCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(invitationAddress, "id", invitationName),
				has(invitationAddress, "expired", knownvalue.Bool(false)),
			},
			Check: capture(&state),
		},
		resource.TestStep{
			PreConfig:        outside(t, &state, invitationAddress, expireInvitation),
			Config:           membershipConfig(project, email, "", ""),
			ConfigPlanChecks: planned(invitationAddress, plancheck.ResourceActionDestroy),
		},
		resource.TestStep{
			Config:           membershipConfig(project, email, "viewer", ""),
			ConfigPlanChecks: planned(invitationAddress, plancheck.ResourceActionCreate),
		},
		resource.TestStep{
			Config:      membershipConfig(project, email, "viewer", "viewer"),
			ExpectError: regexp.MustCompile(`Invite\s+the\s+address\s+with\s+emailauthn_invitation`),
		},
		resource.TestStep{
			PreConfig: func() { accept(t, email) },
			Config:    membershipConfig(project, email, "viewer", "viewer"),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(memberAddress, plancheck.ResourceActionCreate),
				plancheck.ExpectResourceAction(invitationAddress, plancheck.ResourceActionNoop),
			}},
			ConfigStateChecks: []statecheck.StateCheck{
				has(invitationAddress, "accepted", knownvalue.Bool(true)),
				has(memberAddress, "id", knownvalue.StringRegexp(regexp.MustCompile(`^projects/[^/]+/members/[^/]+$`))),
				has(memberAddress, "role", knownvalue.StringExact("viewer")),
				etagged(memberAddress),
			},
		},
		resource.TestStep{
			Config:            membershipConfig(project, email, "viewer", "admin"),
			ConfigPlanChecks:  planned(memberAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(memberAddress, "role", knownvalue.StringExact("admin"))},
			Check:             capture(&state),
		},
		importStep(memberAddress),
		resource.TestStep{
			PreConfig:         outside(t, &state, memberAddress, setRole(adminv1.MemberRole_MEMBER_ROLE_DEVELOPER)),
			Config:            membershipConfig(project, email, "viewer", "admin"),
			ConfigPlanChecks:  planned(memberAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(memberAddress, "role", knownvalue.StringExact("admin"))},
			Check:             capture(&state),
		},
		staleEtag(t, membershipConfig(project, email, "viewer", "developer"), memberAddress, setRole(adminv1.MemberRole_MEMBER_ROLE_VIEWER)),
		resource.TestStep{
			Config:            membershipConfig(project, email, "viewer", "admin"),
			ConfigPlanChecks:  planned(memberAddress, plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{has(memberAddress, "role", knownvalue.StringExact("admin"))},
			Check:             capture(&state),
		},
		resource.TestStep{
			PreConfig: outside(t, &state, memberAddress, func(ctx context.Context, c *client.Client, name string) error {
				_, err := c.Members.DeleteMember(ctx, adminv1.DeleteMemberRequest_builder{Name: proto.String(name)}.Build())
				return err
			}),
			Config:           membershipConfig(project, email, "", "developer"),
			ConfigPlanChecks: planned(memberAddress, plancheck.ResourceActionCreate),
			ConfigStateChecks: []statecheck.StateCheck{
				has(memberAddress, "role", knownvalue.StringExact("developer")),
				etagged(memberAddress),
			},
		},
	)
}
