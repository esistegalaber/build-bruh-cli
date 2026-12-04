// Package cli holds the bruh command tree.
package cli

import (
	"time"

	"github.com/spf13/cobra"
)

// Environment variables that stand in for flags. A flag beats its variable.
const (
	envURL    = "BRUH_URL"
	envCACert = "BRUH_CA_CERT"
	envToken  = "BRUH_TOKEN"
)

const defaultTimeout = 30 * time.Second

// NewRootCommand returns the root command of bruh with all its subcommands. It builds a fresh tree on every
// call, so tests can run it with SetArgs and SetOut.
func NewRootCommand() *cobra.Command {
	o := &options{}
	root := &cobra.Command{
		Use:   "bruh",
		Short: "bruh is the command-line client for Build Bruh",
		Long: "bruh is the command-line client for Build Bruh, the data lake for your CI artefacts.\n" +
			"CI pipelines use it to talk to a Build Bruh server.\n\n" +
			"A result is printed on stdout, nothing else, so a pipeline can capture it: N=$(bruh build-number next ...).\n" +
			"An error is one line on stderr. The exit code tells a pipeline what to do:\n" +
			"  0  success\n" +
			"  1  refused: the API answered 4xx (or something bruh can't parse); retrying won't help\n" +
			"  2  usage or configuration: bad flags, no or a bad instance URL, no token, a rejected TLS certificate\n" +
			"  3  unavailable: no connection, a timeout or a 5xx; retrying may help",
		Version: Version(),
		// Errors are printed by Run, as one line, and a failing command doesn't print its usage
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          noArgs,
		// Without a run, cobra leaves the usage out of the help; plain `bruh` prints the help
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	o.addFlags(root)
	root.AddCommand(newBuildNumberCommand(o))
	root.AddCommand(newBuildCommand(o))
	root.AddCommand(newBuildSetCommand(o))
	root.AddCommand(newDeploymentCommand(o))
	return root
}
