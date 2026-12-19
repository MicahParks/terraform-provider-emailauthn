package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
	"github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1/adminv1connect"
)

const (
	fakeClientName = "projects/p/oidcClients/c"
	oldSecretName  = fakeClientName + "/secrets/old"
	newSecretName  = fakeClientName + "/secrets/new"
)

type fakeOidcClients struct {
	adminv1connect.UnimplementedOidcClientServiceHandler
	secrets             []string
	failDelete, failGet bool
}

func (f *fakeOidcClients) GetOidcClient(context.Context, *adminv1.GetOidcClientRequest) (*adminv1.GetOidcClientResponse, error) {
	if f.failGet {
		return nil, connect.NewError(connect.CodeInternal, "get failed")
	}
	return adminv1.GetOidcClientResponse_builder{OidcClient: f.client()}.Build(), nil
}

func (f *fakeOidcClients) CreateOidcClientSecret(context.Context, *adminv1.CreateOidcClientSecretRequest) (*adminv1.CreateOidcClientSecretResponse, error) {
	f.secrets = append(f.secrets, newSecretName)
	return adminv1.CreateOidcClientSecretResponse_builder{
		Secret: adminv1.OidcClientSecret_builder{Name: proto.String(newSecretName), Secret: proto.String("new-secret")}.Build(),
	}.Build(), nil
}

func (f *fakeOidcClients) DeleteOidcClientSecret(context.Context, *adminv1.DeleteOidcClientSecretRequest) (*adminv1.DeleteOidcClientSecretResponse, error) {
	if f.failDelete {
		return nil, connect.NewError(connect.CodeInternal, "delete failed")
	}
	f.secrets = []string{newSecretName}
	return &adminv1.DeleteOidcClientSecretResponse{}, nil
}

func (f *fakeOidcClients) client() *adminv1.OidcClient {
	var secrets []*adminv1.OidcClientSecret
	for _, name := range f.secrets {
		secrets = append(secrets, adminv1.OidcClientSecret_builder{Name: proto.String(name), CreateTime: timestamppb.Now()}.Build())
	}
	return adminv1.OidcClient_builder{
		Name:         proto.String(fakeClientName),
		DisplayName:  proto.String("Acme"),
		Kind:         adminv1.OidcClientKind_OIDC_CLIENT_KIND_CONFIDENTIAL.Enum(),
		RedirectUris: []string{"https://app.example.com/callback"},
		ClientId:     proto.String("client"),
		Secrets:      secrets,
		CreateTime:   timestamppb.Now(),
		Etag:         proto.String("1"),
	}.Build()
}

func fakeInstance(t *testing.T, register func(*connect.Server)) *client.Client {
	t.Helper()
	server := connect.NewServer()
	register(server)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	instance := httptest.NewServer(http.StripPrefix("/api", mux))
	t.Cleanup(instance.Close)
	c, err := client.New(instance.URL+"/api", client.PersonalTokenPrefix+"example", "test/1")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func schemaOf(t *testing.T, r resource.Resource) schema.Schema {
	t.Helper()
	var s resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &s)
	if s.Diagnostics.HasError() {
		t.Fatal(s.Diagnostics)
	}
	return s.Schema
}

func TestOidcClientKeepsItsNewSecret(t *testing.T) {
	tests := map[string]struct {
		failDelete, failGet bool
		wantErrors          int
		wantSecrets         int
	}{
		"nothing fails":                {wantSecrets: 1},
		"the old secret stays":         {failDelete: true, wantErrors: 1, wantSecrets: 2},
		"the read back fails":          {failGet: true, wantErrors: 1, wantSecrets: 1},
		"both the delete and the read": {failDelete: true, failGet: true, wantErrors: 2, wantSecrets: 1},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			fake := &fakeOidcClients{secrets: []string{oldSecretName}}
			r := &oidcClientResource{resourceBase{client: fakeInstance(t, func(s *connect.Server) {
				adminv1connect.RegisterOidcClientServiceHandler(s, fake)
			})}}
			prior := oidcClientModel{
				ClientSecret:     types.StringValue("old-secret"),
				ClientSecretName: types.StringValue(oldSecretName),
				SecretVersion:    types.Int64Value(1),
				LogoPath:         types.StringNull(),
			}
			prior.fill(fake.client())
			planned := prior
			planned.SecretVersion = types.Int64Value(2)
			planned.ClientSecret, planned.ClientSecretName = types.StringUnknown(), types.StringUnknown()
			fake.failDelete, fake.failGet = tc.failDelete, tc.failGet

			s := schemaOf(t, r)
			empty := tftypes.NewValue(s.Type().TerraformType(ctx), nil)
			state, plan := tfsdk.State{Schema: s, Raw: empty}, tfsdk.Plan{Schema: s, Raw: empty}
			if diags := append(state.Set(ctx, prior), plan.Set(ctx, planned)...); diags.HasError() {
				t.Fatal(diags)
			}
			resp := resource.UpdateResponse{State: state}
			r.Update(ctx, resource.UpdateRequest{State: state, Plan: plan}, &resp)

			if got := resp.Diagnostics.ErrorsCount(); got != tc.wantErrors {
				t.Fatalf("errors = %v, want %d", resp.Diagnostics, tc.wantErrors)
			}
			var got oidcClientModel
			if diags := resp.State.Get(ctx, &got); diags.HasError() {
				t.Fatal(diags)
			}
			if got.ClientSecret.ValueString() != "new-secret" || got.ClientSecretName.ValueString() != newSecretName || got.SecretVersion.ValueInt64() != 2 {
				t.Fatalf("state holds %v of %v at version %v, want the new secret at version 2", got.ClientSecret, got.ClientSecretName, got.SecretVersion)
			}
			if held := len(got.Secrets.Elements()); held != tc.wantSecrets {
				t.Fatalf("state lists %d secrets, want %d", held, tc.wantSecrets)
			}
		})
	}
}
