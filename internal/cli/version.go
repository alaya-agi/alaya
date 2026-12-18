package cli

import (
	"fmt"

	"github.com/alaya-agi/alaya/internal/buildinfo"
	"github.com/spf13/cobra"
)

func newVersionCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print ALAYA version and build information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			info := buildinfo.Get()
			_, err := fmt.Fprintf(e.out(), "alaya %s\ncommit: %s\nbuilt: %s\ngo: %s\n",
				info.Version, info.Commit, info.Date, info.GoVersion)
			return err
		},
	}
}
