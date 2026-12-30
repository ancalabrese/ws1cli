package cli_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ancalabrese/ws1cli/internal/api"
	"github.com/ancalabrese/ws1cli/internal/cli"
	"github.com/ancalabrese/ws1cli/internal/cli/gen"
	"github.com/ancalabrese/ws1cli/internal/config"
)

func TestConfigCmd(t *testing.T) {
	store := config.NewFileStore(filepath.Join(t.TempDir(), "config.json"))

	run := func(args ...string) (string, error) {
		root := cli.NewRootCmd(cli.Dependencies{Store: store})
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(args)
		err := root.Execute()
		return out.String(), err
	}

	out, err := run("config", "--server", "as1831.awmdm.com", "--version", "2607", "--tenant", "t1")
	if err != nil {
		t.Fatalf("config set failed: %v", err)
	}
	if !strings.Contains(out, "as1831.awmdm.com") || !strings.Contains(out, "2607") {
		t.Fatalf("unexpected output: %s", out)
	}

	// Partial update preserves previously configured fields.
	if _, err := run("config", "--tenant", "t2"); err != nil {
		t.Fatalf("config partial update failed: %v", err)
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Server != "as1831.awmdm.com" || cfg.Version != config.V2607 || cfg.Tenant != "t2" {
		t.Fatalf("unexpected saved config: %+v", cfg)
	}

	if _, err := run("config", "--version", "9999"); err == nil {
		t.Fatal("expected error for unsupported version, got nil")
	}
}

func newTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func TestLoginAndLogoutCmd(t *testing.T) {
	store := config.NewFileStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{Server: "as1831.awmdm.com", Version: config.V2607, Tenant: "t1"}); err != nil {
		t.Fatalf("Save error: %v", err)
	}

	tokenSrv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"access_token":"tok-fresh","expires_in":3600}`))
	})

	fixedNow := time.Unix(1_700_000_000, 0)
	deps := cli.Dependencies{
		Store:             store,
		TokenClient:       tokenSrv.Client(),
		Now:               func() time.Time { return fixedNow },
		TokenEndpointFunc: func(region string) string { return tokenSrv.URL },
	}

	root := cli.NewRootCmd(deps)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"login", "--client-id", "cid", "--secret", "csec"})
	if err := root.Execute(); err != nil {
		t.Fatalf("login failed: %v", err)
	}

	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Token != "tok-fresh" || cfg.ExpiresAt != fixedNow.Unix()+3600 {
		t.Fatalf("unexpected config after login: %+v", cfg)
	}

	// Default logout clears auth but keeps server & tenant.
	root = cli.NewRootCmd(deps)
	root.SetOut(&out)
	root.SetArgs([]string{"logout"})
	if err := root.Execute(); err != nil {
		t.Fatalf("logout failed: %v", err)
	}
	cfg, err = store.Load()
	if err != nil {
		t.Fatalf("Load() after logout error: %v", err)
	}
	if cfg.Token != "" || cfg.ClientSecret != "" {
		t.Fatalf("logout did not clear auth: %+v", cfg)
	}
	if cfg.Server != "as1831.awmdm.com" || cfg.Tenant != "t1" {
		t.Fatalf("logout wiped server/tenant: %+v", cfg)
	}

	// logout --all deletes config file completely.
	root = cli.NewRootCmd(deps)
	root.SetOut(&out)
	root.SetArgs([]string{"logout", "--all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("logout --all failed: %v", err)
	}
	if _, err := store.Load(); err == nil {
		t.Fatal("expected Load() error after logout --all")
	}
}

func TestOperationExecution_OmitsUnsetNonStringQueryFlags(t *testing.T) {
	store := config.NewFileStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{
		Server: "as1831.awmdm.com",
		Token:  "tok-1",
		Tenant: "t1",
	}); err != nil {
		t.Fatalf("Save error: %v", err)
	}

	var gotQuery, gotAccept string
	apiSrv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		gotAccept = r.Header.Get("Accept")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"Devices":[]}`))
	})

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
				{Name: "pagesize", Flag: "pagesize", Location: api.InQuery, Type: api.TypeInt},
			},
		},
	}

	root := cli.NewRootCmd(cli.Dependencies{
		Store:         store,
		Operations:    ops,
		BaseTransport: apiSrv.Client().Transport,
		BaseURLFunc:   func(string) string { return apiSrv.URL + "/API" },
	})
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"mdm", "devices", "get-search-v2", "--platform", "Android"})

	if err := root.Execute(); err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if gotQuery != "platform=Android" {
		t.Fatalf("query = %q, want platform=Android (unset int flags must be omitted)", gotQuery)
	}
	if gotAccept != "application/json;version=2" {
		t.Fatalf("Accept = %q, want application/json;version=2", gotAccept)
	}
}

func TestGeneratedOperationsRegistry(t *testing.T) {
	ops := gen.Operations()
	if len(ops) < 1000 {
		t.Fatalf("expected >=1000 generated operations, got %d", len(ops))
	}

	// Verify all generated commands register cleanly without duplicate flag/command panics.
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
