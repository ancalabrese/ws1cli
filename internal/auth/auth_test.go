package auth

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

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
			name:       "empty_token",
			statusCode: http.StatusOK,
			body:       `{"token_type":"Bearer"}`,
			wantErr:    true,
		},
		{
			name:       "invalid_json",
			statusCode: http.StatusInternalServerError,
			body:       `not json`,
			wantErr:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					t.Errorf("ParseForm failed: %v", err)
				}
				if got := r.Form.Get("grant_type"); got != "client_credentials" {
					t.Errorf("grant_type = %q, want client_credentials", got)
				}
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			resp, err := FetchOAuthToken(context.Background(), srv.Client(), srv.URL, "cid", "csec")
			if tc.wantErr {
				if err == nil {
					t.Fatalf("FetchOAuthToken expected error, got %+v", resp)
				}
				return
			}
			if err != nil {
				t.Fatalf("FetchOAuthToken unexpected error: %v", err)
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
		wantErr        bool
	}{
		{
			name:           "attaches_default_headers",
			expiresAt:      fixedNow.Unix() + 3600,
			wantAuthHeader: "Bearer initial-tok",
			wantAccept:     "application/json",
		},
		{
			name:           "preserves_explicit_accept_version",
			reqAccept:      "application/json;version=2",
			expiresAt:      fixedNow.Unix() + 3600,
			wantAuthHeader: "Bearer initial-tok",
			wantAccept:     "application/json;version=2",
		},
		{
			name:           "refreshes_expiring_token",
			expiresAt:      fixedNow.Unix() + 30,
			refreshStatus:  http.StatusOK,
			refreshBody:    `{"access_token":"refreshed-tok","expires_in":3600}`,
			wantAuthHeader: "Bearer refreshed-tok",
			wantAccept:     "application/json",
			wantRefreshed:  true,
		},
		{
			name:          "refresh_error_propagates",
			expiresAt:     fixedNow.Unix() + 30,
			refreshStatus: http.StatusUnauthorized,
			refreshBody:   `{"error":"invalid_client","error_description":"revoked"}`,
			wantErr:       true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.refreshStatus)
				_, _ = w.Write([]byte(tc.refreshBody))
			}))
			defer tokenSrv.Close()

			var gotAuth, gotTenant, gotAccept string
			apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotAuth = r.Header.Get("Authorization")
				gotTenant = r.Header.Get("aw-tenant-code")
				gotAccept = r.Header.Get("Accept")
				w.WriteHeader(http.StatusOK)
			}))
			defer apiSrv.Close()

			var refreshedTok string
			tr := NewTransport(TransportOptions{
				Token:         "initial-tok",
				Tenant:        "tenant-xyz",
				ClientID:      "cid",
				ClientSecret:  "csec",
				TokenEndpoint: tokenSrv.URL,
				ExpiresAt:     tc.expiresAt,
				Base:          apiSrv.Client().Transport,
				TokenClient:   tokenSrv.Client(),
				Now:           func() time.Time { return fixedNow },
				OnRefresh: func(tok string, exp int64) {
					refreshedTok = tok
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
			if tc.wantErr {
				if err == nil {
					t.Fatalf("RoundTrip expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("RoundTrip unexpected error: %v", err)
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
			if tc.wantRefreshed && refreshedTok != "refreshed-tok" {
				t.Errorf("OnRefresh token = %q, want refreshed-tok", refreshedTok)
			}
		})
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
		{name: "name_claim", token: makeJWT(`{"name":"Ada Lovelace","sub":"123"}`), want: "Ada Lovelace"},
		{name: "preferred_username_claim", token: makeJWT(`{"preferred_username":"ada","sub":"123"}`), want: "ada"},
		{name: "email_claim", token: makeJWT(`{"email":"ada@example.com"}`), want: "ada@example.com"},
		{name: "sub_claim", token: makeJWT(`{"sub":"client-42"}`), want: "client-42"},
		{name: "malformed_token", token: "not-a-jwt", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := JWTDisplayName(tc.token); got != tc.want {
				t.Fatalf("JWTDisplayName() = %q, want %q", got, tc.want)
			}
		})
	}
}
