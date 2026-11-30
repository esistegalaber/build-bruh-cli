package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

// numberResponse is what the three build-number operations return.
type numberResponse interface {
	response
	GetJSON200() *api.IBuildNumber
}

func newBuildNumberCommand(o *options) *cobra.Command {
	group := &cobra.Command{
		Use:   "build-number",
		Short: "Draw, read and set the build number of a project and branch",
		Long: "Draw, read and set the build number of a project and branch.\n" +
			"Every project and branch has its own counter. A pipeline draws a number before it registers a build.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	var project, branch string
	var number int64
	// run validates the flags, calls the API and prints the number (or, with -o json, the API's answer)
	run := func(call func(in *instance, cmd *cobra.Command) (numberResponse, error)) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, _ []string) error {
			if project == "" || branch == "" {
				return usageError(cmd.CommandPath(), "--project and --branch must not be empty")
			}
			in, err := o.connect(cmd)
			if err != nil {
				return err
			}
			resp, err := call(in, cmd)
			if err != nil {
				return in.check(nil, err)
			}
			if err := in.check(resp, nil); err != nil {
				return err
			}
			result := resp.GetJSON200()
			if result == nil {
				return refused("unexpected response from %s: %s, not JSON", in.url, statusLine(resp.StatusCode()))
			}
			if result.Number == nil {
				return refused("unexpected response from %s: no build number in it", in.url)
			}
			if in.output == outputJSON {
				return printJSON(cmd.OutOrStdout(), resp.GetBody())
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), strconv.FormatInt(*result.Number, 10))
			return err
		}
	}

	next := &cobra.Command{
		Use:   "next",
		Short: "Draw the next build number",
		Long: "Draw the next build number of a project and branch: it increments the counter and prints the new value.\n" +
			"The first call for a new project and branch prints 1. The number is printed alone, so\n" +
			"N=$(bruh build-number next --project backend --branch main) sets N to it.",
		Example: "  bruh build-number next --project backend --branch \"$CI_COMMIT_BRANCH\"",
		Args:    noArgs,
		RunE: run(func(in *instance, cmd *cobra.Command) (numberResponse, error) {
			return in.client.NextBuildNumberWithResponse(cmd.Context(), api.IBranchedProject{Project: &project, Branch: &branch})
		}),
	}
	current := &cobra.Command{
		Use:     "current",
		Short:   "Print the current build number",
		Long:    "Print the last build number handed out for a project and branch, without changing it. It prints 0 if none has been.",
		Example: "  bruh build-number current --project backend --branch main",
		Args:    noArgs,
		RunE: run(func(in *instance, cmd *cobra.Command) (numberResponse, error) {
			return in.client.CurrentBuildNumberWithResponse(cmd.Context(), project, branch)
		}),
	}
	set := &cobra.Command{
		Use:   "set",
		Short: "Set the build number",
		Long: "Set the build number of a project and branch, e.g. to continue an existing numbering.\n" +
			"The next call to 'bruh build-number next' prints this number + 1.",
		Example: "  bruh build-number set --project backend --branch main --number 41",
		Args:    noArgs,
		RunE: run(func(in *instance, cmd *cobra.Command) (numberResponse, error) {
			return in.client.SetBuildNumberWithResponse(cmd.Context(),
				api.IBuildNumber{Project: &project, Branch: &branch, Number: &number})
		}),
	}
	set.Flags().Int64Var(&number, "number", 0, "the build number to set (required)")
	_ = set.MarkFlagRequired("number")

	for _, cmd := range []*cobra.Command{next, current, set} {
		cmd.Flags().StringVar(&project, "project", "", "project name (required)")
		cmd.Flags().StringVar(&branch, "branch", "", "branch name, e.g. \"$CI_COMMIT_BRANCH\" (required)")
		_ = cmd.MarkFlagRequired("project")
		_ = cmd.MarkFlagRequired("branch")
		group.AddCommand(cmd)
	}
	return group
}
