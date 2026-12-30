package cli

import (
	"fmt"

	"github.com/ancalabrese/ws1cli/internal/config"
	"github.com/spf13/cobra"
)

func newLogoutCmd(store config.Store) *cobra.Command {
	var all bool

	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Clear saved authentication credentials (keeps server config unless --all is set).",
		RunE: func(cmd *cobra.Command, args []string) error {
			if all {
				if err := store.Delete(); err != nil {
					return fmt.Errorf("deleting config: %w", err)
				}
				return nil
			}
			cfg, err := store.Load()
			if err != nil {
				// Nothing to clear if no config exists yet.
				return nil
			}
			cfg.ClearAuth()
			if err := store.Save(cfg); err != nil {
				return fmt.Errorf("clearing credentials: %w", err)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&all, "all", false, "Delete the entire config file, including server and tenant")
	return cmd
}
