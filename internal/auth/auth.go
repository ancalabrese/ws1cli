package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// OAuthTokenResponse represents an OAuth2 token endpoint payload.
type OAuthTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	Error       string `json:"error"`
	Description string `json:"error_description"`
}

// TokenEndpointForRegion returns the regional Omnissa/WS1 OAuth2 token URL.
func TokenEndpointForRegion(region string) string {
	return fmt.Sprintf("https://%s.uemauth.vmwservices.com/connect/token", region)
}

// FetchOAuthToken exchanges client credentials for a bearer access token.
func FetchOAuthToken(ctx context.Context, client *http.Client, endpoint, clientID, secret string) (*OAuthTokenResponse, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {clientID},
		"client_secret": {secret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var tr OAuthTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return nil, fmt.Errorf("decoding token response (HTTP %d): %w", resp.StatusCode, err)
	}
	if tr.Error != "" {
		return nil, fmt.Errorf("%s: %s", tr.Error, tr.Description)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("token endpoint returned HTTP %d", resp.StatusCode)
	}
	if tr.AccessToken == "" {
		return nil, fmt.Errorf("empty access token in response (HTTP %d)", resp.StatusCode)
	}
	return &tr, nil
}

// TransportOptions configures an authenticated HTTP RoundTripper.
type TransportOptions struct {
	Token         string
	Tenant        string
	ClientID      string
	ClientSecret  string
	TokenEndpoint string
	ExpiresAt     int64
	Base          http.RoundTripper
	TokenClient   *http.Client
	Now           func() time.Time
	OnRefresh     func(token string, expiresAt int64)
}

// Transport injects WS1 authentication headers and refreshes expiring OAuth2 tokens.
type Transport struct {
	mu            sync.Mutex
	token         string
	tenant        string
	clientID      string
	clientSecret  string
	tokenEndpoint string
	expiresAt     int64
	base          http.RoundTripper
	tokenClient   *http.Client
	now           func() time.Time
	onRefresh     func(token string, expiresAt int64)
}

// NewTransport constructs a Transport from opts.
func NewTransport(opts TransportOptions) *Transport {
	base := opts.Base
	if base == nil {
		base = http.DefaultTransport
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Transport{
		token:         opts.Token,
		tenant:        opts.Tenant,
		clientID:      opts.ClientID,
		clientSecret:  opts.ClientSecret,
		tokenEndpoint: opts.TokenEndpoint,
		expiresAt:     opts.ExpiresAt,
		base:          base,
		tokenClient:   opts.TokenClient,
		now:           nowFn,
		onRefresh:     opts.OnRefresh,
	}
}

// RoundTrip refreshes the token if within 60 seconds of expiry, attaches auth headers,
// and forwards the request to the underlying RoundTripper.
func (t *Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.mu.Lock()
	if t.clientID != "" && t.clientSecret != "" && t.tokenEndpoint != "" &&
		t.expiresAt > 0 && t.now().Unix() >= t.expiresAt-60 {
		resp, err := FetchOAuthToken(r.Context(), t.tokenClient, t.tokenEndpoint, t.clientID, t.clientSecret)
		if err != nil {
			t.mu.Unlock()
			return nil, fmt.Errorf("refreshing access token: %w", err)
		}
		t.token = resp.AccessToken
		t.expiresAt = t.now().Unix() + int64(resp.ExpiresIn)
		if t.onRefresh != nil {
			t.onRefresh(t.token, t.expiresAt)
		}
	}
	tok := t.token
	ten := t.tenant
	t.mu.Unlock()

	clone := r.Clone(r.Context())
	if tok != "" {
		clone.Header.Set("Authorization", "Bearer "+tok)
	}
	if ten != "" {
		clone.Header.Set("aw-tenant-code", ten)
	}
	if clone.Header.Get("Accept") == "" {
		clone.Header.Set("Accept", "application/json")
	}
	return t.base.RoundTrip(clone)
}

// JWTDisplayName extracts a human-readable identifier from a JWT's payload claims.
// Returns an empty string if the token is not a valid JWT or has no useful claims.
func JWTDisplayName(jwtToken string) string {
	parts := strings.SplitN(jwtToken, ".", 3)
	if len(parts) != 3 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Name              string `json:"name"`
		Email             string `json:"email"`
		PreferredUsername string `json:"preferred_username"`
		Sub               string `json:"sub"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return ""
	}
	switch {
	case claims.Name != "":
		return claims.Name
	case claims.PreferredUsername != "":
		return claims.PreferredUsername
	case claims.Email != "":
		return claims.Email
	case claims.Sub != "":
		return claims.Sub
	}
	return ""
}
