package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/genproto/googleapis/rpc/errdetails"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1/adminv1connect"
)

const (
	PersonalTokenPrefix  = "ea_pat_"
	BootstrapTokenPrefix = "ea_bt_"
	requestTimeout       = 30 * time.Second
	attempts             = 4
	firstBackoff         = 500 * time.Millisecond
)

var (
	// ErrMayHaveApplied marks an etag mismatch on a retry: the attempt that got no answer may be the
	// change that moved the etag.
	ErrMayHaveApplied = errors.New("an attempt that got no answer may have been applied")
	errRedirected     = errors.New("the endpoint redirects")
)

// EtagMismatch is the instance's reason for refusing a write whose etag is stale.
const EtagMismatch = "ETAG_MISMATCH"

type Client struct {
	Projects        adminv1connect.ProjectServiceClient
	Members         adminv1connect.MemberServiceClient
	ApiKeys         adminv1connect.ApiKeyServiceClient
	EmailProviders  adminv1connect.EmailProviderServiceClient
	Branding        adminv1connect.BrandingServiceClient
	AbuseRules      adminv1connect.AbuseRulesServiceClient
	SignInPolicies  adminv1connect.SignInPolicyServiceClient
	SocialProviders adminv1connect.SocialProviderServiceClient
	Groups          adminv1connect.ProjectGroupServiceClient
	Webhooks        adminv1connect.WebhookServiceClient
	OidcClients     adminv1connect.OidcClientServiceClient
	SecurityEvents  adminv1connect.SecurityEventServiceClient
}

func ValidateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("endpoint %q is not an http or https URL", endpoint)
	}
	if strings.Trim(u.Path, "/") == "" {
		return fmt.Errorf("endpoint %q has no path: it is the instance's API base URL, its public URL followed by /api, such as https://auth.example.com/api", endpoint)
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("endpoint %q must not carry credentials, a query, or a fragment", endpoint)
	}
	return nil
}

func ValidateToken(token string) error {
	if !strings.HasPrefix(token, PersonalTokenPrefix) && !strings.HasPrefix(token, BootstrapTokenPrefix) {
		return fmt.Errorf("the token is neither a personal access token (%s…) nor the bootstrap token (%s…)", PersonalTokenPrefix, BootstrapTokenPrefix)
	}
	return nil
}

func New(endpoint, token, userAgent string) (*Client, error) {
	if err := ValidateEndpoint(endpoint); err != nil {
		return nil, err
	}
	if err := ValidateToken(token); err != nil {
		return nil, err
	}
	httpClient := &http.Client{
		Timeout:   requestTimeout,
		Transport: &bearer{token: token, userAgent: userAgent, next: http.DefaultTransport},
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			return fmt.Errorf("%w to %s://%s, and the token is not sent on: set endpoint to the URL the instance itself answers on", errRedirected, req.URL.Scheme, req.URL.Host)
		},
	}
	c := connect.NewClient(connecthttp.NewTransport(httpClient, strings.TrimRight(endpoint, "/")))
	return &Client{
		Projects:        adminv1connect.NewProjectServiceClient(c),
		Members:         adminv1connect.NewMemberServiceClient(c),
		ApiKeys:         adminv1connect.NewApiKeyServiceClient(c),
		EmailProviders:  adminv1connect.NewEmailProviderServiceClient(c),
		Branding:        adminv1connect.NewBrandingServiceClient(c),
		AbuseRules:      adminv1connect.NewAbuseRulesServiceClient(c),
		SignInPolicies:  adminv1connect.NewSignInPolicyServiceClient(c),
		SocialProviders: adminv1connect.NewSocialProviderServiceClient(c),
		Groups:          adminv1connect.NewProjectGroupServiceClient(c),
		Webhooks:        adminv1connect.NewWebhookServiceClient(c),
		OidcClients:     adminv1connect.NewOidcClientServiceClient(c),
		SecurityEvents:  adminv1connect.NewSecurityEventServiceClient(c),
	}, nil
}

type bearer struct {
	token     string
	userAgent string
	next      http.RoundTripper
}

func (b *bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)
	req.Header.Set("User-Agent", b.userAgent)
	return b.next.RoundTrip(req)
}

// Call retries an unreachable instance with the same request: reads have no side effects, creates
// carry a request_id the instance replays, and a repeated delete is not found. A repeated update is
// refused when the attempt before it was applied, since that moved the etag: ErrMayHaveApplied.
func Call[Req, Resp any](ctx context.Context, rpc func(context.Context, Req) (Resp, error), req Req) (Resp, error) {
	return callWith(ctx, rpc, req, firstBackoff)
}

func callWith[Req, Resp any](ctx context.Context, rpc func(context.Context, Req) (Resp, error), req Req, backoff time.Duration) (Resp, error) {
	for attempt := 1; ; attempt++ {
		resp, err := rpc(ctx, req)
		if attempt > 1 {
			if reason, _ := Reason(err); reason == EtagMismatch {
				return resp, fmt.Errorf("%w: %w", ErrMayHaveApplied, err)
			}
		}
		if err == nil || attempt == attempts || !retryable(ctx, err) {
			return resp, err
		}
		select {
		case <-ctx.Done():
			return resp, errors.Join(err, ctx.Err())
		case <-time.After(backoff):
		}
		backoff *= 2
	}
}

func retryable(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, errRedirected) {
		return false
	}
	switch connect.CodeOf(err) {
	case connect.CodeUnavailable, connect.CodeDeadlineExceeded:
		return true
	}
	return false
}

func IsNotFound(err error) bool {
	return connect.CodeOf(err) == connect.CodeNotFound
}

// Reason is the reason the instance names in an error's ErrorInfo, such as ETAG_MISMATCH, and the
// metadata beside it; empty when there is none.
func Reason(err error) (string, map[string]string) {
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		return "", nil
	}
	for _, detail := range connectErr.Details() {
		msg, detailErr := connectproto.UnmarshalErrorDetail(detail)
		if info, ok := msg.(*errdetails.ErrorInfo); detailErr == nil && ok {
			return info.GetReason(), info.GetMetadata()
		}
	}
	return "", nil
}
