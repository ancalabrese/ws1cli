package cli

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"os"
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
			stored, err := loadConfigOrEmpty(app.deps.Store)
			if err != nil {
				return err
			}

			srv := normalizeServer(cmp.Or(app.flags.server, os.Getenv("WS1_SERVER"), stored.Server))
			if srv == "" {
				return errors.New("server not configured — run 'ws1 config --server <hostname>' first")
			}

			cid := cmp.Or(clientID, os.Getenv("WS1_CLIENT_ID"))
			csec := cmp.Or(secret, os.Getenv("WS1_CLIENT_SECRET"))
			if cid == "" {
				return errors.New("client ID required — pass --client-id or set WS1_CLIENT_ID")
			}
			if csec == "" {
				return errors.New("client secret required — pass --secret or set WS1_CLIENT_SECRET")
			}

			endpoint := cmp.Or(authURL, os.Getenv("WS1_AUTH_URL"))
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

			oauthResp, err := auth.FetchOAuthToken(cmd.Context(), httpClient, endpoint, cid, csec)
			if err != nil {
				return fmt.Errorf("authentication failed: %w", err)
			}

			nowFn := app.deps.Now
			if nowFn == nil {
				nowFn = time.Now
			}

			stored.Token = oauthResp.AccessToken
			stored.ClientID = cid
			stored.ClientSecret = csec
			stored.TokenEndpoint = endpoint
			if oauthResp.ExpiresIn > 0 {
				stored.ExpiresAt = nowFn().Unix() + int64(oauthResp.ExpiresIn)
			} else {
				stored.ExpiresAt = 0
			}
			if err := app.deps.Store.Save(stored); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}

			consoleURL := "https://" + srv
			fmt.Fprintf(out, "\nOpen your WS1 console: %s\n\n", termLink(consoleURL, consoleURL))
			fmt.Fprintf(out, "You're all set!")
			if info := auth.JWTDisplayName(oauthResp.AccessToken); info != "" {
				fmt.Fprintf(out, " Logged in as %s.", info)
			}
			fmt.Fprintln(out)
			return nil
		},
	}

	cmd.Flags().StringVar(&clientID, "client-id", "", "OAuth2 client ID [WS1_CLIENT_ID]")
	cmd.Flags().StringVar(&secret, "secret", "", "OAuth2 client secret [WS1_CLIENT_SECRET]")
	cmd.Flags().StringVar(&region, "region", "na", "Omnissa auth region: na, emea, apac, uat")
	cmd.Flags().StringVar(&authURL, "auth-url", "", "Custom OAuth2 token endpoint URL (overrides --region) [WS1_AUTH_URL]")

	return cmd
}

func termLink(text, href string) string {
	return fmt.Sprintf("\033]8;;%s\033\\%s\033]8;;\033\\", href, text)
}
