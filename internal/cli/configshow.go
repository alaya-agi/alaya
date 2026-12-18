package cli

import (
	"fmt"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func newConfigCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect ALAYA configuration",
	}
	show := &cobra.Command{
		Use:   "show",
		Short: "Show the effective configuration after defaults, file and overrides are resolved",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			loaded, err := e.loadConfig()
			if err != nil {
				return err
			}
			state := "not found; built-in defaults in use"
			if loaded.ConfigFileExists {
				state = "loaded"
			}
			out := e.out()
			if _, err := fmt.Fprintf(out, "# config file: %s (%s; source: %s)\n", loaded.ConfigFile, state, loaded.ConfigFileSource); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(out, "# data directory source: %s\n", loaded.DataDirSource); err != nil {
				return err
			}
			data, err := yaml.Marshal(loaded.Config)
			if err != nil {
				return fmt.Errorf("encode effective config: %w", err)
			}
			_, err = out.Write(data)
			return err
		},
	}
	cmd.AddCommand(show)
	return cmd
}
