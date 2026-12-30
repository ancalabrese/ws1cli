package cli

import (
	"fmt"
	"strings"

	"github.com/ancalabrese/ws1cli/internal/config"
	"github.com/spf13/cobra"
)

func newConfigCmd(store config.Store) *cobra.Command {
	var (
		server  string
		tenant  string
		version config.VersionFlag
	)

	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show or update persistent CLI configuration.",
		Long: `Show or update persistent CLI configuration.

Run without flags to show the current configuration.
Pass flags to update specific fields — unspecified fields are left unchanged.

Example first-time setup:
  ws1 config --server as1831.awmdm.com --version 2607
  ws1 login --client-id <id> --secret <secret>`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfigOrEmpty(store)
			if err != nil {
				return err
			}

			anySet := cmd.Flags().Changed("server") ||
				cmd.Flags().Changed("tenant") ||
				cmd.Flags().Changed("version")

			if !anySet {
				printConfig(cmd, cfg)
				return nil
			}

			if cmd.Flags().Changed("server") {
				cfg.Server = normalizeServer(server)
			}
			if cmd.Flags().Changed("tenant") {
				cfg.Tenant = tenant
			}
			if cmd.Flags().Changed("version") {
				cfg.Version = version.Value
			}

			if err := store.Save(cfg); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}

			printConfig(cmd, cfg)
			return nil
		},
	}

	cmd.Flags().StringVar(&server, "server", "", "WS1 UEM server hostname (e.g. as1831.awmdm.com)")
	cmd.Flags().StringVar(&tenant, "tenant", "", "aw-tenant-code header value")
	cmd.Flags().Var(&version, "version", "WS1 UEM server version (one of: "+version.Type()+")")

	return cmd
}

func printConfig(cmd *cobra.Command, cfg config.Config) {
	out := cmd.OutOrStdout()
	fmt.Fprintln(out, "Current configuration:")
	fmt.Fprintf(out, "  server:  %s\n", orUnset(cfg.Server))
	fmt.Fprintf(out, "  version: %s\n", orUnset(cfg.Version.String()))
	fmt.Fprintf(out, "  tenant:  %s\n", orUnset(cfg.Tenant))
	if cfg.Token != "" {
		fmt.Fprintln(out, "  token:   (set)")
	} else {
		fmt.Fprintf(out, "  token:   %s\n", orUnset(""))
	}
	if cfg.ClientID != "" {
		fmt.Fprintf(out, "  client:  %s / %s\n", cfg.ClientID, strings.Repeat("*", 8))
	}
}

func orUnset(s string) string {
	if s == "" || s == "unknown" {
		return "(not set)"
	}
	return s
}
