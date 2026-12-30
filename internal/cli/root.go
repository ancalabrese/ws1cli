package cli

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ancalabrese/ws1cli/internal/api"
	"github.com/ancalabrese/ws1cli/internal/auth"
	"github.com/ancalabrese/ws1cli/internal/config"
	"github.com/spf13/cobra"
)

// Dependencies holds injectable collaborators for constructing the root CLI command.
type Dependencies struct {
	// Store persists CLI configuration and OAuth2 credentials.
	Store config.Store
	// Operations lists the generated API operations to register as subcommands.
	Operations []api.Operation
	// BaseTransport overrides http.DefaultTransport when non-nil.
	BaseTransport http.RoundTripper
	// TokenClient overrides the HTTP client used for OAuth2 token requests.
	TokenClient *http.Client
	// Now returns the current time; defaults to time.Now when nil.
	Now func() time.Time
	// TokenEndpointFunc maps a region name to an OAuth2 token URL.
	TokenEndpointFunc func(region string) string
	// BaseURLFunc maps a configured server hostname to the API base URL.
	BaseURLFunc func(server string) string
}

type globalFlags struct {
	server  string
	token   string
	tenant  string
	raw     bool
	verbose bool
	timeout time.Duration
}

type appContext struct {
	deps  Dependencies
	flags globalFlags
}

func loadConfigOrEmpty(store config.Store) (config.Config, error) {
	cfg, err := store.Load()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return config.Config{}, nil
		}
		return config.Config{}, fmt.Errorf("loading config: %w", err)
	}
	return cfg, nil
}

func normalizeServer(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	return strings.TrimRight(s, "/")
}

func (a *appContext) effectiveConfig() (config.Config, error) {
	cfg, err := loadConfigOrEmpty(a.deps.Store)
	if err != nil {
		return config.Config{}, err
	}
	if srv := cmp.Or(a.flags.server, os.Getenv("WS1_SERVER")); srv != "" {
		cfg.Server = srv
	}
	cfg.Server = normalizeServer(cfg.Server)

	if ten := cmp.Or(a.flags.tenant, os.Getenv("WS1_TENANT")); ten != "" {
		cfg.Tenant = ten
	}
	if tok := cmp.Or(a.flags.token, os.Getenv("WS1_TOKEN")); tok != "" {
		cfg.Token = tok
		cfg.ExpiresAt = 0
		cfg.ClientID = ""
		cfg.ClientSecret = ""
		cfg.TokenEndpoint = ""
	}
	return cfg, nil
}

func (a *appContext) apiBaseURL(server string) string {
	if a.deps.BaseURLFunc != nil {
		return a.deps.BaseURLFunc(server)
	}
	return "https://" + server + "/API"
}

func (a *appContext) requireServer() (config.Config, error) {
	cfg, err := a.effectiveConfig()
	if err != nil {
		return config.Config{}, err
	}
	if cfg.Server == "" {
		return config.Config{}, errors.New("server not configured — run 'ws1 config --server <hostname>' first")
	}
	return cfg, nil
}

func (a *appContext) dryRunClient() (*api.Client, config.Config, error) {
	cfg, err := a.requireServer()
	if err != nil {
		return nil, config.Config{}, err
	}
	return &api.Client{
		BaseURL: a.apiBaseURL(cfg.Server),
	}, cfg, nil
}

func (a *appContext) newAPIClient(cmd *cobra.Command) (*api.Client, error) {
	cfg, err := a.requireServer()
	if err != nil {
		return nil, err
	}
	if cfg.Token == "" {
		return nil, errors.New("not authenticated — run 'ws1 login'")
	}

	timeout := a.flags.timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	tokenClient := a.deps.TokenClient
	if tokenClient == nil {
		tokenClient = &http.Client{
			Timeout:   timeout,
			Transport: a.deps.BaseTransport,
		}
	}

	transport := auth.NewTransport(auth.TransportOptions{
		Token:         cfg.Token,
		Tenant:        cfg.Tenant,
		ClientID:      cfg.ClientID,
		ClientSecret:  cfg.ClientSecret,
		TokenEndpoint: cfg.TokenEndpoint,
		ExpiresAt:     cfg.ExpiresAt,
		Base:          a.deps.BaseTransport,
		TokenClient:   tokenClient,
		Now:           a.deps.Now,
		OnRefresh: func(token string, expiresAt int64) {
			if saved, err := a.deps.Store.Load(); err == nil {
				saved.Token = token
				saved.ExpiresAt = expiresAt
				_ = a.deps.Store.Save(saved)
			}
		},
	})

	httpClient := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	return &api.Client{
		BaseURL:    a.apiBaseURL(cfg.Server),
		HTTPClient: httpClient,
		Verbose:    a.flags.verbose,
		ErrOut:     cmd.ErrOrStderr(),
	}, nil
}

// NewRootCmd builds a fully isolated Cobra command tree using deps.
func NewRootCmd(deps Dependencies) *cobra.Command {
	app := &appContext{deps: deps}

	root := &cobra.Command{
		Use:          "ws1",
		Short:        "Command-line interface for Workspace ONE UEM.",
		SilenceUsage: true,
	}

	root.PersistentFlags().StringVar(&app.flags.server, "server", "", "Server hostname override [WS1_SERVER]")
	root.PersistentFlags().StringVar(&app.flags.token, "token", "", "Bearer token override [WS1_TOKEN]")
	root.PersistentFlags().StringVar(&app.flags.tenant, "tenant", "", "aw-tenant-code override [WS1_TENANT]")
	root.PersistentFlags().BoolVar(&app.flags.raw, "raw", false, "Print raw body without JSON pretty-printing")
	root.PersistentFlags().BoolVarP(&app.flags.verbose, "verbose", "v", false, "Log HTTP request and response metadata to stderr")
	root.PersistentFlags().DurationVar(&app.flags.timeout, "timeout", 30*time.Second, "HTTP request timeout")

	root.AddCommand(
		newConfigCmd(deps.Store),
		newLoginCmd(app),
		newLogoutCmd(deps.Store),
	)
	registerOperations(root, app, deps.Operations)

	return root
}

// Execute runs the CLI with default filesystem storage and the supplied operations.
func Execute(ops []api.Operation) {
	store, err := config.DefaultFileStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	root := NewRootCmd(Dependencies{
		Store:      store,
		Operations: ops,
	})
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
