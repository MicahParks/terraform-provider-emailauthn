package client

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/proto"

	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

func TestValidateEndpoint(t *testing.T) {
	tests := map[string]struct {
		endpoint string
		ok       bool
	}{
		"https with /api":       {endpoint: "https://auth.example.com/api", ok: true},
		"http on localhost":     {endpoint: "http://localhost:8080/api", ok: true},
		"trailing slash":        {endpoint: "https://auth.example.com/api/", ok: true},
		"a deeper path":         {endpoint: "https://example.com/auth/api", ok: true},
		"no path":               {endpoint: "https://auth.example.com"},
		"root path":             {endpoint: "https://auth.example.com/"},
		"another scheme":        {endpoint: "ftp://auth.example.com/api"},
		"no scheme":             {endpoint: "auth.example.com/api"},
		"credentials":           {endpoint: "https://user:pass@auth.example.com/api"},
		"query":                 {endpoint: "https://auth.example.com/api?x=1"},
		"fragment":              {endpoint: "https://auth.example.com/api#x"},
		"not a URL":             {endpoint: "://"},
		"empty":                 {endpoint: ""},
		"whitespace in the URL": {endpoint: "https://auth example.com/api"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if err := ValidateEndpoint(tc.endpoint); (err == nil) != tc.ok {
				t.Fatalf("ValidateEndpoint(%q) = %v, want ok %t", tc.endpoint, err, tc.ok)
			}
		})
	}
}

func TestValidateToken(t *testing.T) {
	tests := map[string]struct {
		token string
		ok    bool
	}{
		"personal access token": {token: "ea_pat_abc", ok: true},
		"bootstrap token":       {token: "ea_bt_abc", ok: true},
		"secret key":            {token: "ea_sk_abc"},
		"publishable key":       {token: "ea_pk_abc"},
		"empty":                 {token: ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if err := ValidateToken(tc.token); (err == nil) != tc.ok {
				t.Fatalf("ValidateToken(%q) = %v, want ok %t", tc.token, err, tc.ok)
			}
		})
	}
}

func TestBearer(t *testing.T) {
	var authorization, userAgent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization, userAgent = r.Header.Get("Authorization"), r.Header.Get("User-Agent")
	}))
	defer server.Close()
	rt := &bearer{token: "ea_bt_x", userAgent: "test/1", next: http.DefaultTransport}
	req, err := http.NewRequest(http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if authorization != "Bearer ea_bt_x" || userAgent != "test/1" {
		t.Fatalf("sent Authorization %q and User-Agent %q", authorization, userAgent)
	}
	if req.Header.Get("Authorization") != "" {
		t.Fatal("RoundTrip changed the caller's request")
	}
}

func TestRedirectKeepsTheToken(t *testing.T) {
	received := make(chan string, 1)
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		received <- r.Header.Get("Authorization")
	}))
	defer other.Close()
	requests := 0
	instance := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer instance.Close()
	c, err := New(instance.URL+"/api", "ea_pat_example", "test/1")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Call(t.Context(), c.Projects.GetProject, adminv1.GetProjectRequest_builder{Name: proto.String("projects/p")}.Build())
	if err == nil || !strings.Contains(err.Error(), "redirects to "+other.URL) {
		t.Fatalf("err = %v, want it to name %s", err, other.URL)
	}
	if requests != 1 {
		t.Fatalf("asked the instance %d times, want 1", requests)
	}
	select {
	case authorization := <-received:
		t.Fatalf("the redirect's target received Authorization %q", authorization)
	default:
	}
}

func TestCall(t *testing.T) {
	unavailable := connect.NewError(connect.CodeUnavailable, "down")
	stale := withInfo(t, EtagMismatch, nil)
	tests := map[string]struct {
		errs           []error
		wantErr        connect.Code
		wantRuns       int
		mayHaveApplied bool
	}{
		"a stale etag":                 {errs: []error{stale}, wantErr: connect.CodeAborted, wantRuns: 1},
		"a stale etag on a retry":      {errs: []error{unavailable, stale}, wantErr: connect.CodeAborted, wantRuns: 2, mayHaveApplied: true},
		"succeeds at once":             {errs: []error{nil}, wantRuns: 1},
		"retries an unavailable":       {errs: []error{unavailable, nil}, wantRuns: 2},
		"gives up after four attempts": {errs: []error{unavailable, unavailable, unavailable, unavailable, nil}, wantErr: connect.CodeUnavailable, wantRuns: 4},
		"does not retry not found":     {errs: []error{connect.NewError(connect.CodeNotFound, "gone"), nil}, wantErr: connect.CodeNotFound, wantRuns: 1},
		"does not retry invalid":       {errs: []error{connect.NewError(connect.CodeInvalidArgument, "bad"), nil}, wantErr: connect.CodeInvalidArgument, wantRuns: 1},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runs := 0
			rpc := func(context.Context, string) (string, error) {
				err := tc.errs[runs]
				runs++
				return "ok", err
			}
			_, err := callWith(context.Background(), rpc, "req", 0)
			if got := connect.CodeOf(err); (err == nil) != (tc.wantErr == 0) || (err != nil && got != tc.wantErr) {
				t.Fatalf("err = %v, want code %v", err, tc.wantErr)
			}
			if errors.Is(err, ErrMayHaveApplied) != tc.mayHaveApplied {
				t.Fatalf("err = %v, want ErrMayHaveApplied: %t", err, tc.mayHaveApplied)
			}
			if runs != tc.wantRuns {
				t.Fatalf("ran %d times, want %d", runs, tc.wantRuns)
			}
		})
	}
}

func withInfo(t *testing.T, reason string, metadata map[string]string) error {
	t.Helper()
	detail, err := connectproto.NewErrorDetail(&errdetails.ErrorInfo{Reason: reason, Domain: "emailauthn.com", Metadata: metadata})
	if err != nil {
		t.Fatal(err)
	}
	return connect.NewError(connect.CodeAborted, "stale").WithDetail(detail)
}

func TestReason(t *testing.T) {
	tests := map[string]struct {
		err      error
		reason   string
		metadata map[string]string
	}{
		"etag mismatch":       {err: withInfo(t, "ETAG_MISMATCH", nil), reason: "ETAG_MISMATCH"},
		"with metadata":       {err: withInfo(t, "NOT_FOUND", map[string]string{"missing": "account"}), reason: "NOT_FOUND", metadata: map[string]string{"missing": "account"}},
		"wrapped":             {err: fmt.Errorf("calling: %w", withInfo(t, "LAST_OWNER", nil)), reason: "LAST_OWNER"},
		"no detail":           {err: connect.NewError(connect.CodeAborted, "stale")},
		"not a connect error": {err: errors.New("plain")},
		"nil":                 {},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			reason, metadata := Reason(tc.err)
			if reason != tc.reason || !maps.Equal(metadata, tc.metadata) {
				t.Fatalf("Reason = %q, %v; want %q, %v", reason, metadata, tc.reason, tc.metadata)
			}
		})
	}
}
