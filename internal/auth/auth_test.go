package auth

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTokenEndpointForRegion(t *testing.T) {
	tests := []struct {
		name   string
		region string
		want   string
	}{
		{name: "na_region", region: "na", want: "https://na.uemauth.workspaceone.com/connect/token"},
		{name: "emea_region", region: "emea", want: "https://emea.uemauth.workspaceone.com/connect/token"},
		{name: "apac_region", region: "apac", want: "https://apac.uemauth.workspaceone.com/connect/token"},
		{name: "uat_region", region: "uat", want: "https://uat.uemauth.workspaceone.com/connect/token"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := TokenEndpointForRegion(tc.region); got != tc.want {
				t.Fatalf("TokenEndpointForRegion(%q) = %q, want %q", tc.region, got, tc.want)
			}
		})
	}
}

func TestFetchOAuthToken(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		wantToken  string
		wantErr    bool
	}{
		{
			name:       "success",
			statusCode: http.StatusOK,
			body:       `{"access_token":"abc123","token_type":"Bearer","expires_in":3600}`,
			wantToken:  "abc123",
		},
		{
			name:       "oauth_error",
			statusCode: http.StatusBadRequest,
			body:       `{"error":"invalid_client","error_description":"bad secret"}`,
			wantErr:    true,
		},
		{
			name:       "empty_token_error",
			statusCode: http.StatusOK,
			body:       `{"token_type":"Bearer"}`,
			wantErr:    true,
		},
		{
			name:       "invalid_json_error",
			statusCode: http.StatusInternalServerError,
			body:       `not json`,
			wantErr:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					t.Errorf("ParseForm failed: %v", err)
				}
				if got := r.Form.Get("grant_type"); got != "client_credentials" {
					t.Errorf("grant_type = %q, want client_credentials", got)
				}
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))

			client := srv.Client()
			resp, err := FetchOAuthToken(context.Background(), client, srv.URL, "cid", "csec")
			if (err != nil) != tc.wantErr {
				t.Fatalf("FetchOAuthToken() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if resp.AccessToken != tc.wantToken {
				t.Fatalf("AccessToken = %q, want %q", resp.AccessToken, tc.wantToken)
			}
		})
	}
}

func TestTransport_RoundTrip(t *testing.T) {
	fixedNow := time.Unix(1_700_000_000, 0)

	tests := []struct {
		name           string
		reqAccept      string
		expiresAt      int64
		refreshStatus  int
		refreshBody    string
		wantAuthHeader string
		wantAccept     string
		wantRefreshed  bool
		wantExpiresAt  int64
		wantErr        bool
	}{
		{
			name:           "success",
			expiresAt:      fixedNow.Unix() + 3600,
			wantAuthHeader: "Bearer initial-tok",
			wantAccept:     "application/json",
		},
		{
			name:           "zero_expiry_skips_refresh",
			expiresAt:      0,
			wantAuthHeader: "Bearer initial-tok",
			wantAccept:     "application/json",
		},
		{
			name:           "explicit_accept_version_preserved",
			reqAccept:      "application/json;version=2",
			expiresAt:      fixedNow.Unix() + 3600,
			wantAuthHeader: "Bearer initial-tok",
			wantAccept:     "application/json;version=2",
		},
		{
			name:           "expiring_token_refreshed",
			expiresAt:      fixedNow.Unix() + 30,
			refreshStatus:  http.StatusOK,
			refreshBody:    `{"access_token":"refreshed-tok","expires_in":3600}`,
			wantAuthHeader: "Bearer refreshed-tok",
			wantAccept:     "application/json",
			wantRefreshed:  true,
			wantExpiresAt:  fixedNow.Unix() + 3600,
		},
		{
			name:           "zero_expires_in_disables_refresh_loop",
			expiresAt:      fixedNow.Unix() + 30,
			refreshStatus:  http.StatusOK,
			refreshBody:    `{"access_token":"refreshed-no-exp","expires_in":0}`,
			wantAuthHeader: "Bearer refreshed-no-exp",
			wantAccept:     "application/json",
			wantRefreshed:  true,
			wantExpiresAt:  0,
		},
		{
			name:           "refresh_failure_before_expiry_uses_current_token",
			expiresAt:      fixedNow.Unix() + 30,
			refreshStatus:  http.StatusUnauthorized,
			refreshBody:    `{"error":"invalid_client","error_description":"transient"}`,
			wantAuthHeader: "Bearer initial-tok",
			wantAccept:     "application/json",
		},
		{
			name:          "refresh_failure_after_expiry_error",
			expiresAt:     fixedNow.Unix() - 5,
			refreshStatus: http.StatusUnauthorized,
			refreshBody:   `{"error":"invalid_client","error_description":"revoked"}`,
			wantErr:       true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tokenSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.refreshStatus == 0 {
					t.Errorf("unexpected token refresh call")
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				w.WriteHeader(tc.refreshStatus)
				_, _ = w.Write([]byte(tc.refreshBody))
			}))

			var gotAuth, gotTenant, gotAccept string
			apiSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotAuth = r.Header.Get("Authorization")
				gotTenant = r.Header.Get("aw-tenant-code")
				gotAccept = r.Header.Get("Accept")
				w.WriteHeader(http.StatusOK)
			}))

			tokenClient := tokenSrv.Client()
			apiClient := apiSrv.Client()

			var (
				refreshedTok string
				refreshedExp int64
				refreshed    bool
			)
			tr := NewTransport(TransportOptions{
				Token:         "initial-tok",
				Tenant:        "tenant-xyz",
				ClientID:      "cid",
				ClientSecret:  "csec",
				TokenEndpoint: tokenSrv.URL,
				ExpiresAt:     tc.expiresAt,
				Base:          apiClient.Transport,
				TokenClient:   tokenClient,
				Now:           func() time.Time { return fixedNow },
				OnRefresh: func(tok string, exp int64) {
					refreshed = true
					refreshedTok = tok
					refreshedExp = exp
				},
			})

			req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, apiSrv.URL+"/mdm/devices", nil)
			if err != nil {
				t.Fatalf("NewRequest error: %v", err)
			}
			if tc.reqAccept != "" {
				req.Header.Set("Accept", tc.reqAccept)
			}

			resp, err := tr.RoundTrip(req)
			if (err != nil) != tc.wantErr {
				t.Fatalf("RoundTrip() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			_ = resp.Body.Close()

			if gotAuth != tc.wantAuthHeader {
				t.Errorf("Authorization = %q, want %q", gotAuth, tc.wantAuthHeader)
			}
			if gotTenant != "tenant-xyz" {
				t.Errorf("aw-tenant-code = %q, want tenant-xyz", gotTenant)
			}
			if gotAccept != tc.wantAccept {
				t.Errorf("Accept = %q, want %q", gotAccept, tc.wantAccept)
			}
			if refreshed != tc.wantRefreshed {
				t.Errorf("OnRefresh called = %v, want %v", refreshed, tc.wantRefreshed)
			}
			if tc.wantRefreshed && (refreshedTok == "" || refreshedExp != tc.wantExpiresAt) {
				t.Errorf("OnRefresh = (%q, %d), want non-empty token and exp %d", refreshedTok, refreshedExp, tc.wantExpiresAt)
			}
		})
	}
}

func TestTransport_RoundTrip_ConcurrentRefresh(t *testing.T) {
	fixedNow := time.Unix(1_700_000_000, 0)
	var refreshCalls atomic.Int32

	tokenSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"access_token":"concurrent-tok","expires_in":3600}`))
	}))

	apiSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer concurrent-tok" {
			t.Errorf("Authorization = %q, want Bearer concurrent-tok", got)
		}
		w.WriteHeader(http.StatusOK)
	}))

	tokenClient := tokenSrv.Client()
	apiClient := apiSrv.Client()

	tr := NewTransport(TransportOptions{
		Token:         "expired-tok",
		ClientID:      "cid",
		ClientSecret:  "csec",
		TokenEndpoint: tokenSrv.URL,
		ExpiresAt:     fixedNow.Unix() - 10,
		Base:          apiClient.Transport,
		TokenClient:   tokenClient,
		Now:           func() time.Time { return fixedNow },
	})

	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			<-start
			req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, apiSrv.URL+"/mdm/devices", nil)
			if err != nil {
				t.Errorf("NewRequest error: %v", err)
				return
			}
			resp, err := tr.RoundTrip(req)
			if err != nil {
				t.Errorf("RoundTrip error: %v", err)
				return
			}
			_ = resp.Body.Close()
		}()
	}
	close(start)
	wg.Wait()

	if got := refreshCalls.Load(); got != 1 {
		t.Fatalf("refresh calls = %d, want 1", got)
	}
}

func TestJWTDisplayName(t *testing.T) {
	makeJWT := func(payload string) string {
		enc := base64.RawURLEncoding.EncodeToString([]byte(payload))
		return "hdr." + enc + ".sig"
	}

	tests := []struct {
		name  string
		token string
		want  string
	}{
		{name: "name_claim_returned", token: makeJWT(`{"name":"Ada Lovelace","sub":"123"}`), want: "Ada Lovelace"},
		{name: "preferred_username_returned", token: makeJWT(`{"preferred_username":"ada","sub":"123"}`), want: "ada"},
		{name: "email_claim_returned", token: makeJWT(`{"email":"ada@example.com"}`), want: "ada@example.com"},
		{name: "sub_claim_returned", token: makeJWT(`{"sub":"client-42"}`), want: "client-42"},
		{name: "malformed_token_empty", token: "not-a-jwt", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := JWTDisplayName(tc.token); got != tc.want {
				t.Fatalf("JWTDisplayName() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestApplyHeaders(t *testing.T) {
	tests := []struct {
		name          string
		token         string
		tenant        string
		initialAccept string
		wantAuth      string
		wantTenant    string
		wantAccept    string
	}{
		{
			name:       "success",
			token:      "tok-1",
			tenant:     "t1",
			wantAuth:   "Bearer tok-1",
			wantTenant: "t1",
			wantAccept: "application/json",
		},
		{
			name:          "preserves_existing_accept",
			token:         "tok-1",
			initialAccept: "application/json;version=3",
			wantAuth:      "Bearer tok-1",
			wantAccept:    "application/json;version=3",
		},
		{
			name:       "empty_credentials_omit_auth_headers",
			wantAccept: "application/json",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, "https://example.com/API/mdm/devices", nil)
			if err != nil {
				t.Fatalf("NewRequest error: %v", err)
			}
			if tc.initialAccept != "" {
				req.Header.Set("Accept", tc.initialAccept)
			}

			ApplyHeaders(req, tc.token, tc.tenant)

			if got := req.Header.Get("Authorization"); got != tc.wantAuth {
				t.Errorf("Authorization = %q, want %q", got, tc.wantAuth)
			}
			if got := req.Header.Get("aw-tenant-code"); got != tc.wantTenant {
				t.Errorf("aw-tenant-code = %q, want %q", got, tc.wantTenant)
			}
			if got := req.Header.Get("Accept"); got != tc.wantAccept {
				t.Errorf("Accept = %q, want %q", got, tc.wantAccept)
			}
		})
	}
}
