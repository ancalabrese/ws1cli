package cli_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ancalabrese/ws1cli/internal/api"
	"github.com/ancalabrese/ws1cli/internal/cli"
	"github.com/ancalabrese/ws1cli/internal/cli/gen"
	"github.com/ancalabrese/ws1cli/internal/config"
)

func TestHelp_DoesNotLeakTokenEnv(t *testing.T) {
	t.Setenv("WS1_TOKEN", "supersecrettoken123")
	store := config.NewFileStore(filepath.Join(t.TempDir(), "config.json"))
	root := cli.NewRootCmd(cli.Dependencies{Store: store})

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("--help failed: %v", err)
	}
	if strings.Contains(out.String(), "supersecrettoken123") {
		t.Fatalf("--help leaked WS1_TOKEN: %s", out.String())
	}
}

func TestConfigCmd(t *testing.T) {
	tests := []struct {
		name        string
		seedRaw     string
		seedCfg     *config.Config
		args        []string
		wantOutSub  string
		wantServer  string
		wantTenant  string
		wantVersion config.Version
		wantErr     bool
	}{
		{
			name:        "success",
			args:        []string{"config", "--server", "https://as1831.awmdm.com/", "--version", "2607", "--tenant", "t1"},
			wantOutSub:  "as1831.awmdm.com",
			wantServer:  "as1831.awmdm.com",
			wantTenant:  "t1",
			wantVersion: config.V2607,
		},
		{
			name:        "partial_update_preserves_fields",
			seedCfg:     &config.Config{Server: "as1831.awmdm.com", Version: config.V2607, Tenant: "t1", Token: "secret-tok"},
			args:        []string{"config", "--tenant", "t2"},
			wantOutSub:  "token:   (set)",
			wantServer:  "as1831.awmdm.com",
			wantTenant:  "t2",
			wantVersion: config.V2607,
		},
		{
			name:    "unsupported_version_error",
			args:    []string{"config", "--version", "9999"},
			wantErr: true,
		},
		{
			name:    "corrupt_config_error",
			seedRaw: "{not valid json",
			args:    []string{"config", "--tenant", "t2"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			store := config.NewFileStore(cfgPath)
			if tc.seedCfg != nil {
				if err := store.Save(*tc.seedCfg); err != nil {
					t.Fatalf("Save error: %v", err)
				}
			}
			if tc.seedRaw != "" {
				if err := os.WriteFile(cfgPath, []byte(tc.seedRaw), 0o600); err != nil {
					t.Fatalf("WriteFile error: %v", err)
				}
			}

			root := cli.NewRootCmd(cli.Dependencies{Store: store})
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs(tc.args)
			err := root.Execute()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Execute() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if tc.wantOutSub != "" && !strings.Contains(out.String(), tc.wantOutSub) {
				t.Errorf("output = %q, want substring %q", out.String(), tc.wantOutSub)
			}
			got, err := store.Load()
			if err != nil {
				t.Fatalf("Load() error: %v", err)
			}
			if got.Server != tc.wantServer || got.Tenant != tc.wantTenant || got.Version != tc.wantVersion {
				t.Fatalf("saved config = %+v, want server=%q tenant=%q version=%v", got, tc.wantServer, tc.wantTenant, tc.wantVersion)
			}
		})
	}
}

func TestLoginCmd(t *testing.T) {
	fixedNow := time.Unix(1_700_000_000, 0)

	tests := []struct {
		name          string
		seedCfg       *config.Config
		env           map[string]string
		args          []string
		tokenBody     string
		wantServer    string
		wantToken     string
		wantExpiresAt int64
		wantErr       bool
	}{
		{
			name:          "success",
			seedCfg:       &config.Config{Server: "as1831.awmdm.com", Version: config.V2607, Tenant: "t1"},
			args:          []string{"login", "--client-id", "cid", "--secret", "csec"},
			tokenBody:     `{"access_token":"tok-fresh","expires_in":3600}`,
			wantServer:    "as1831.awmdm.com",
			wantToken:     "tok-fresh",
			wantExpiresAt: fixedNow.Unix() + 3600,
		},
		{
			name:          "env_credentials_and_override_not_persisted",
			seedCfg:       &config.Config{Server: "stored.awmdm.com", Tenant: "stored-tenant"},
			env:           map[string]string{"WS1_CLIENT_ID": "env-cid", "WS1_CLIENT_SECRET": "env-sec"},
			args:          []string{"login", "--server", "override.awmdm.com", "--tenant", "override-tenant"},
			tokenBody:     `{"access_token":"tok-env","expires_in":0}`,
			wantServer:    "stored.awmdm.com",
			wantToken:     "tok-env",
			wantExpiresAt: 0,
		},
		{
			name:    "missing_server_error",
			args:    []string{"login", "--client-id", "cid", "--secret", "csec"},
			wantErr: true,
		},
		{
			name:    "missing_secret_error",
			seedCfg: &config.Config{Server: "as1831.awmdm.com"},
			args:    []string{"login", "--client-id", "cid"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			store := config.NewFileStore(filepath.Join(t.TempDir(), "config.json"))
			if tc.seedCfg != nil {
				if err := store.Save(*tc.seedCfg); err != nil {
					t.Fatalf("Save error: %v", err)
				}
			}

			tokenSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(tc.tokenBody))
			}))

			tokenClient := tokenSrv.Client()
			root := cli.NewRootCmd(cli.Dependencies{
				Store:             store,
				TokenClient:       tokenClient,
				Now:               func() time.Time { return fixedNow },
				TokenEndpointFunc: func(string) string { return tokenSrv.URL },
			})
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs(tc.args)

			err := root.Execute()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Execute() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			cfg, err := store.Load()
			if err != nil {
				t.Fatalf("Load() error: %v", err)
			}
			if cfg.Server != tc.wantServer || cfg.Token != tc.wantToken || cfg.ExpiresAt != tc.wantExpiresAt {
				t.Fatalf("saved config = %+v, want server=%q token=%q exp=%d", cfg, tc.wantServer, tc.wantToken, tc.wantExpiresAt)
			}
		})
	}
}

func TestLoginCmd_AuthURL(t *testing.T) {
	var gotPath string
	tokenSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"access_token":"tok-1","expires_in":3600}`))
	}))
	tokenClient := tokenSrv.Client()

	tests := []struct {
		name     string
		env      map[string]string
		args     []string
		wantPath string
	}{
		{
			name:     "region_default",
			args:     []string{"login", "--client-id", "cid", "--secret", "csec"},
			wantPath: "/from-region",
		},
		{
			name:     "env_auth_url_overrides_region",
			env:      map[string]string{"WS1_AUTH_URL": tokenSrv.URL + "/from-env"},
			args:     []string{"login", "--client-id", "cid", "--secret", "csec"},
			wantPath: "/from-env",
		},
		{
			name:     "flag_auth_url_overrides_env",
			env:      map[string]string{"WS1_AUTH_URL": tokenSrv.URL + "/from-env"},
			args:     []string{"login", "--client-id", "cid", "--secret", "csec", "--auth-url", tokenSrv.URL + "/from-flag"},
			wantPath: "/from-flag",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotPath = ""
			t.Setenv("WS1_AUTH_URL", "")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			store := config.NewFileStore(filepath.Join(t.TempDir(), "config.json"))
			if err := store.Save(config.Config{Server: "as1831.awmdm.com"}); err != nil {
				t.Fatalf("Save error: %v", err)
			}

			root := cli.NewRootCmd(cli.Dependencies{
				Store:             store,
				TokenClient:       tokenClient,
				TokenEndpointFunc: func(string) string { return tokenSrv.URL + "/from-region" },
			})
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs(tc.args)

			if err := root.Execute(); err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			if gotPath != tc.wantPath {
				t.Errorf("token request path = %q, want %q", gotPath, tc.wantPath)
			}
			cfg, err := store.Load()
			if err != nil {
				t.Fatalf("Load() error: %v", err)
			}
			wantEndpoint := tokenSrv.URL + tc.wantPath
			if cfg.TokenEndpoint != wantEndpoint {
				t.Errorf("saved TokenEndpoint = %q, want %q", cfg.TokenEndpoint, wantEndpoint)
			}
		})
	}
}

func TestLogoutCmd(t *testing.T) {
	tests := []struct {
		name           string
		seedCfg        *config.Config
		args           []string
		wantDeleted    bool
		wantServerKept string
	}{
		{
			name:           "success",
			seedCfg:        &config.Config{Server: "as1831.awmdm.com", Tenant: "t1", Token: "tok", ClientSecret: "sec"},
			args:           []string{"logout"},
			wantServerKept: "as1831.awmdm.com",
		},
		{
			name:        "all_flag_deletes_file",
			seedCfg:     &config.Config{Server: "as1831.awmdm.com", Token: "tok"},
			args:        []string{"logout", "--all"},
			wantDeleted: true,
		},
		{
			name:        "missing_config_succeeds",
			args:        []string{"logout"},
			wantDeleted: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := config.NewFileStore(filepath.Join(t.TempDir(), "config.json"))
			if tc.seedCfg != nil {
				if err := store.Save(*tc.seedCfg); err != nil {
					t.Fatalf("Save error: %v", err)
				}
			}

			root := cli.NewRootCmd(cli.Dependencies{Store: store})
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs(tc.args)
			if err := root.Execute(); err != nil {
				t.Fatalf("logout failed: %v", err)
			}

			cfg, err := store.Load()
			if tc.wantDeleted {
				if err == nil {
					t.Fatalf("expected config to not exist, got %+v", cfg)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error: %v", err)
			}
			if cfg.Token != "" || cfg.ClientSecret != "" {
				t.Fatalf("auth fields not cleared: %+v", cfg)
			}
			if cfg.Server != tc.wantServerKept {
				t.Fatalf("server = %q, want %q", cfg.Server, tc.wantServerKept)
			}
		})
	}
}

func TestOperationExecution(t *testing.T) {
	fixedNow := time.Unix(1_700_000_000, 0)

	ops := []api.Operation{
		{
			Group:        "mdm",
			Subgroup:     "devices",
			Use:          "get-search-v2",
			Short:        "Search devices",
			Method:       http.MethodGet,
			PathTemplate: "/mdm/devices/search",
			Accept:       "application/json;version=2",
			Params: []api.ParamSpec{
				{Name: "platform", Flag: "platform", Location: api.InQuery, Type: api.TypeString},
				{Name: "page", Flag: "page", Location: api.InQuery, Type: api.TypeInt},
			},
		},
		{
			Group:        "mdm",
			Subgroup:     "devices",
			Use:          "post-uuid-commands",
			Short:        "Send device command",
			Method:       http.MethodPost,
			PathTemplate: "/mdm/devices/{uuid}/commands",
			Accept:       "application/json;version=2",
			ContentType:  "application/json",
			HasBody:      true,
			Params: []api.ParamSpec{
				{Name: "uuid", Flag: "uuid", Location: api.InPath, Type: api.TypeString, Required: true},
			},
		},
	}

	tests := []struct {
		name           string
		seedCfg        config.Config
		args           []string
		apiStatus      int
		apiBody        string
		wantPath       string
		wantQuery      string
		wantAccept     string
		wantAuth       string
		wantReqBody    string
		wantSavedToken string
		wantErr        bool
	}{
		{
			name:        "unset_int_query_flag_omitted",
			seedCfg:     config.Config{Server: "as1831.awmdm.com", Token: "tok-1"},
			args:        []string{"mdm", "devices", "get-search-v2", "--platform", "Android"},
			apiStatus:   http.StatusOK,
			apiBody:     `{"Devices":[]}`,
			wantPath:    "/API/mdm/devices/search",
			wantQuery:   "platform=Android",
			wantAccept:  "application/json;version=2",
			wantAuth:    "Bearer tok-1",
		},
		{
			name:        "path_param_and_body_sent",
			seedCfg:     config.Config{Server: "as1831.awmdm.com", Token: "tok-1"},
			args:        []string{"mdm", "devices", "post-uuid-commands", "--uuid", "dev-9", "--body", `{"cmd":"lock"}`},
			apiStatus:   http.StatusOK,
			apiBody:     `{"ok":true}`,
			wantPath:    "/API/mdm/devices/dev-9/commands",
			wantAccept:  "application/json;version=2",
			wantAuth:    "Bearer tok-1",
			wantReqBody: `{"cmd":"lock"}`,
		},
		{
			name:      "missing_required_path_flag_error",
			seedCfg:   config.Config{Server: "as1831.awmdm.com", Token: "tok-1"},
			args:      []string{"mdm", "devices", "post-uuid-commands"},
			apiStatus: http.StatusOK,
			wantErr:   true,
		},
		{
			name:      "non_2xx_response_error",
			seedCfg:   config.Config{Server: "as1831.awmdm.com", Token: "tok-1"},
			args:      []string{"mdm", "devices", "get-search-v2"},
			apiStatus: http.StatusForbidden,
			apiBody:   `{"message":"denied"}`,
			wantErr:   true,
		},
		{
			name: "token_override_skips_refresh",
			seedCfg: config.Config{
				Server:       "as1831.awmdm.com",
				Token:        "expired-tok",
				ClientID:     "cid",
				ClientSecret: "csec",
				ExpiresAt:    fixedNow.Unix() - 10,
			},
			args:       []string{"mdm", "devices", "get-search-v2", "--token", "override-tok"},
			apiStatus:  http.StatusOK,
			apiBody:    `{}`,
			wantPath:   "/API/mdm/devices/search",
			wantAccept: "application/json;version=2",
			wantAuth:   "Bearer override-tok",
		},
		{
			name: "expiring_token_refreshed_and_saved",
			seedCfg: config.Config{
				Server:       "as1831.awmdm.com",
				Token:        "old-tok",
				ClientID:     "cid",
				ClientSecret: "csec",
				ExpiresAt:    fixedNow.Unix() - 10,
			},
			args:           []string{"mdm", "devices", "get-search-v2"},
			apiStatus:      http.StatusOK,
			apiBody:        `{}`,
			wantPath:       "/API/mdm/devices/search",
			wantAccept:     "application/json;version=2",
			wantAuth:       "Bearer new-tok",
			wantSavedToken: "new-tok",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tokenSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"access_token":"new-tok","expires_in":3600}`))
			}))

			tokenClient := tokenSrv.Client()

			seed := tc.seedCfg
			if seed.ClientID != "" {
				seed.TokenEndpoint = tokenSrv.URL
			}
			store := config.NewFileStore(filepath.Join(t.TempDir(), "config.json"))
			if err := store.Save(seed); err != nil {
				t.Fatalf("Save error: %v", err)
			}

			var gotPath, gotQuery, gotAccept, gotAuth, gotBody string
			apiSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotQuery = r.URL.RawQuery
				gotAccept = r.Header.Get("Accept")
				gotAuth = r.Header.Get("Authorization")
				b, _ := io.ReadAll(r.Body)
				gotBody = string(b)
				w.WriteHeader(tc.apiStatus)
				_, _ = w.Write([]byte(tc.apiBody))
			}))
			apiClient := apiSrv.Client()

			root := cli.NewRootCmd(cli.Dependencies{
				Store:         store,
				Operations:    ops,
				BaseTransport: apiClient.Transport,
				TokenClient:   tokenClient,
				Now:           func() time.Time { return fixedNow },
				BaseURLFunc:   func(string) string { return apiSrv.URL + "/API" },
			})
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs(tc.args)

			err := root.Execute()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Execute() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if gotPath != tc.wantPath {
				t.Errorf("path = %q, want %q", gotPath, tc.wantPath)
			}
			if gotQuery != tc.wantQuery {
				t.Errorf("query = %q, want %q", gotQuery, tc.wantQuery)
			}
			if gotAccept != tc.wantAccept {
				t.Errorf("Accept = %q, want %q", gotAccept, tc.wantAccept)
			}
			if gotAuth != tc.wantAuth {
				t.Errorf("Authorization = %q, want %q", gotAuth, tc.wantAuth)
			}
			if gotBody != tc.wantReqBody {
				t.Errorf("body = %q, want %q", gotBody, tc.wantReqBody)
			}
			if tc.wantSavedToken != "" {
				saved, err := store.Load()
				if err != nil {
					t.Fatalf("Load() error: %v", err)
				}
				if saved.Token != tc.wantSavedToken {
					t.Errorf("saved token = %q, want %q", saved.Token, tc.wantSavedToken)
				}
			}
		})
	}
}

func TestDryRun(t *testing.T) {
	fixedNow := time.Unix(1_700_000_000, 0)

	ops := []api.Operation{
		{
			Group:        "mdm",
			Subgroup:     "devices",
			Use:          "get-search-v2",
			Short:        "Search devices",
			Method:       http.MethodGet,
			PathTemplate: "/mdm/devices/search",
			Accept:       "application/json;version=2",
			Params: []api.ParamSpec{
				{Name: "platform", Flag: "platform", Location: api.InQuery, Type: api.TypeString},
			},
		},
		{
			Group:        "mdm",
			Subgroup:     "profiles",
			Use:          "put-profileuuid",
			Short:        "Update profile",
			Method:       http.MethodPut,
			PathTemplate: "/mdm/profiles/{profileUuid}",
			Accept:       "application/json;version=3",
			ContentType:  "application/json",
			HasBody:      true,
			Params: []api.ParamSpec{
				{Name: "profileUuid", Flag: "profileuuid", Location: api.InPath, Type: api.TypeString, Required: true},
			},
		},
		{
			Group:        "system",
			Subgroup:     "info",
			Use:          "get-info",
			Short:        "Get system info",
			Method:       http.MethodGet,
			PathTemplate: "/system/info",
		},
	}

	bodyFile := filepath.Join(t.TempDir(), "profile.json")
	if err := os.WriteFile(bodyFile, []byte(`{"Name":"CorpWiFi"}`), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}

	tests := []struct {
		name           string
		seedCfg        *config.Config
		args           []string
		stdin          string
		wantSubstrings []string
		wantAbsent     []string
		wantConfigKept bool
		wantErr        bool
	}{
		{
			name:    "success",
			seedCfg: &config.Config{Server: "as1831.awmdm.com", Tenant: "t1", Token: "super-secret-tok"},
			args:    []string{"mdm", "profiles", "put-profileuuid", "--profileuuid", "abc-123", "--body", "@" + bodyFile, "--dry-run"},
			wantSubstrings: []string{
				"DRY RUN (no request sent)",
				"PUT https://as1831.awmdm.com/API/mdm/profiles/abc-123",
				"Accept: application/json;version=3",
				"Authorization: Bearer <redacted>",
				"Aw-Tenant-Code: t1",
				"Content-Type: application/json",
				`"Name": "CorpWiFi"`,
			},
			wantAbsent: []string{"super-secret-tok"},
		},
		{
			name: "works_without_auth_token",
			args: []string{"mdm", "devices", "get-search-v2", "--server", "as1831.awmdm.com", "--platform", "Android", "--dry-run"},
			wantSubstrings: []string{
				"DRY RUN (no request sent)",
				"GET https://as1831.awmdm.com/API/mdm/devices/search?platform=Android",
				"Accept: application/json;version=2",
			},
			wantAbsent: []string{"Authorization:"},
		},
		{
			name: "expired_token_skips_refresh",
			seedCfg: &config.Config{
				Server:       "as1831.awmdm.com",
				Token:        "expired-secret",
				ClientID:     "cid",
				ClientSecret: "csec",
				ExpiresAt:    fixedNow.Unix() - 60,
			},
			args: []string{"mdm", "devices", "get-search-v2", "--dry-run"},
			wantSubstrings: []string{
				"DRY RUN (no request sent)",
				"Authorization: Bearer <redacted>",
			},
			wantAbsent: []string{"expired-secret"},
		},
		{
			name:    "stdin_body_with_raw_flag",
			seedCfg: &config.Config{Server: "as1831.awmdm.com"},
			args:    []string{"mdm", "profiles", "put-profileuuid", "--profileuuid", "p-1", "--body", "-", "--raw", "--dry-run"},
			stdin:   `{"a":1}`,
			wantSubstrings: []string{
				"PUT https://as1831.awmdm.com/API/mdm/profiles/p-1",
				`{"a":1}`,
			},
		},
		{
			name:    "empty_accept_defaults_to_application_json",
			seedCfg: &config.Config{Server: "as1831.awmdm.com"},
			args:    []string{"system", "info", "get-info", "--dry-run"},
			wantSubstrings: []string{
				"GET https://as1831.awmdm.com/API/system/info",
				"Accept: application/json",
			},
		},
		{
			name:           "logout_rejects_dry_run_error",
			seedCfg:        &config.Config{Server: "as1831.awmdm.com", Token: "keep-me"},
			args:           []string{"logout", "--all", "--dry-run"},
			wantConfigKept: true,
			wantErr:        true,
		},
		{
			name:    "missing_server_error",
			args:    []string{"mdm", "devices", "get-search-v2", "--dry-run"},
			wantErr: true,
		},
		{
			name:    "missing_required_flag_error",
			seedCfg: &config.Config{Server: "as1831.awmdm.com"},
			args:    []string{"mdm", "profiles", "put-profileuuid", "--dry-run"},
			wantErr: true,
		},
		{
			name:    "missing_body_file_error",
			seedCfg: &config.Config{Server: "as1831.awmdm.com"},
			args:    []string{"mdm", "profiles", "put-profileuuid", "--profileuuid", "p-1", "--body", "@/nonexistent/file.json", "--dry-run"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			apiHits := 0
			apiSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				apiHits++
				w.WriteHeader(http.StatusInternalServerError)
			}))
			apiClient := apiSrv.Client()

			tokenHits := 0
			tokenSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tokenHits++
				w.WriteHeader(http.StatusInternalServerError)
			}))
			tokenClient := tokenSrv.Client()

			store := config.NewFileStore(filepath.Join(t.TempDir(), "config.json"))
			if tc.seedCfg != nil {
				seed := *tc.seedCfg
				if seed.ClientID != "" {
					seed.TokenEndpoint = tokenSrv.URL
				}
				if err := store.Save(seed); err != nil {
					t.Fatalf("Save error: %v", err)
				}
			}

			root := cli.NewRootCmd(cli.Dependencies{
				Store:         store,
				Operations:    ops,
				BaseTransport: apiClient.Transport,
				TokenClient:   tokenClient,
				Now:           func() time.Time { return fixedNow },
			})
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			if tc.stdin != "" {
				root.SetIn(strings.NewReader(tc.stdin))
			}
			root.SetArgs(tc.args)

			err := root.Execute()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Execute() error = %v, wantErr %v", err, tc.wantErr)
			}
			if apiHits != 0 {
				t.Errorf("dry-run made %d API HTTP calls, want 0", apiHits)
			}
			if tokenHits != 0 {
				t.Errorf("dry-run made %d OAuth token calls, want 0", tokenHits)
			}
			if tc.wantConfigKept {
				if _, loadErr := store.Load(); loadErr != nil {
					t.Errorf("expected config to remain intact, Load() error = %v", loadErr)
				}
			}
			if tc.wantErr {
				return
			}
			got := out.String()
			for _, sub := range tc.wantSubstrings {
				if !strings.Contains(got, sub) {
					t.Errorf("output missing %q:\n%s", sub, got)
				}
			}
			for _, bad := range tc.wantAbsent {
				if strings.Contains(got, bad) {
					t.Errorf("output unexpectedly contains %q:\n%s", bad, got)
				}
			}
		})
	}
}

func TestGeneratedOperationsRegistry(t *testing.T) {
	ops := gen.Operations()
	if len(ops) < 1000 {
		t.Fatalf("expected >=1000 generated operations, got %d", len(ops))
	}

	store := config.NewFileStore(filepath.Join(t.TempDir(), "config.json"))
	root := cli.NewRootCmd(cli.Dependencies{
		Store:      store,
		Operations: ops,
	})

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"mdm", "devices", "--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("mdm devices --help failed: %v", err)
	}
	for _, want := range []string{"get-search", "get-search-v2", "get-search-v3"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("mdm devices --help missing %q", want)
		}
	}
}
