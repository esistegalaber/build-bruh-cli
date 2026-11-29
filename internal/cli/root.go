// Package cli holds the bruh command tree.
package cli

import (
	"github.com/spf13/cobra"
)

// NewRootCommand returns the root command of bruh. It has no Build Bruh commands yet.
func NewRootCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "bruh",
		Short: "bruh is the command-line client for Build Bruh",
		Long: "bruh is the command-line client for Build Bruh, the data lake for your CI artefacts.\n" +
			"CI pipelines use it to talk to a Build Bruh server.",
		Version: Version(),
		// Print the error, not the whole usage text, when a command fails
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		// Without a run, cobra leaves the usage out of the help; plain `bruh` prints the help
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
}
