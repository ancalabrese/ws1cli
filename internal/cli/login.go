package cli

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ancalabrese/ws1cli/internal/auth"
	"github.com/spf13/cobra"
)

func newLoginCmd(app *appContext) *cobra.Command {
	var (
		clientID string
		secret   string
		region   string
		authURL  string
	)

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with Workspace ONE UEM.",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := app.effectiveConfig()
			if cfg.Server == "" {
				return errors.New("server not configured — run 'ws1 config --server <hostname>' first")
			}

			endpoint := authURL
			if endpoint == "" {
				endpointFn := app.deps.TokenEndpointFunc
				if endpointFn == nil {
					endpointFn = auth.TokenEndpointForRegion
				}
				endpoint = endpointFn(region)
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Authenticating with %s...\n", endpoint)

			httpClient := app.deps.TokenClient
			if httpClient == nil {
				timeout := app.flags.timeout
				if timeout <= 0 {
					timeout = 30 * time.Second
				}
				httpClient = &http.Client{
					Timeout:   timeout,
					Transport: app.deps.BaseTransport,
				}
			}

			oauthResp, err := auth.FetchOAuthToken(cmd.Context(), httpClient, endpoint, clientID, secret)
			if err != nil {
				return fmt.Errorf("authentication failed: %w", err)
			}

			nowFn := app.deps.Now
			if nowFn == nil {
				nowFn = time.Now
			}

			cfg.Token = oauthResp.AccessToken
			cfg.ClientID = clientID
			cfg.ClientSecret = secret
			cfg.TokenEndpoint = endpoint
			cfg.ExpiresAt = nowFn().Unix() + int64(oauthResp.ExpiresIn)
			if err := app.deps.Store.Save(cfg); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}

			consoleURL := "https://" + cfg.Server
			fmt.Fprintf(out, "\nOpen your WS1 console: %s\n\n", termLink(consoleURL, consoleURL))
			fmt.Fprintf(out, "You're all set!")
			if info := auth.JWTDisplayName(oauthResp.AccessToken); info != "" {
				fmt.Fprintf(out, " Logged in as %s.", info)
			}
			fmt.Fprintln(out)
			return nil
		},
	}

	cmd.Flags().StringVar(&clientID, "client-id", "", "OAuth2 client ID (required)")
	cmd.Flags().StringVar(&secret, "secret", "", "OAuth2 client secret (required)")
	cmd.Flags().StringVar(&region, "region", "na", "Omnissa auth region: na, emea, apac, uat")
	cmd.Flags().StringVar(&authURL, "auth-url", "", "Custom OAuth2 token endpoint URL (overrides --region)")
	_ = cmd.MarkFlagRequired("client-id")
	_ = cmd.MarkFlagRequired("secret")

	return cmd
}

func termLink(text, href string) string {
	return fmt.Sprintf("\033]8;;%s\033\\%s\033]8;;\033\\", href, text)
}
