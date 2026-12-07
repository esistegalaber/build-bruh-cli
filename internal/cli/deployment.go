package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

// deploymentResponse is what the three deployment operations return.
type deploymentResponse interface {
	response
	GetJSON200() *api.IDeployment
}

func newDeploymentCommand(o *options) *cobra.Command {
	group := &cobra.Command{
		Use:   "deployment",
		Short: "Record deployments, read a server's current one and merge data into the deployed builds",
		Long: "Record which builds were deployed to which server, read what a server runs now, and merge data into the deployed builds.\n" +
			"A pipeline records a deployment after it deploys, then merges data into the deployed builds (e.g. qa=passed) after its tests.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	group.AddCommand(newDeploymentRecordCommand(o), newDeploymentCurrentCommand(o), newDeploymentMergeDataCommand(o))
	return group
}

// deploymentResult checks the answer and returns the deployment in it, which always has an id.
func (in *instance) deploymentResult(resp deploymentResponse, err error) (*api.IDeployment, error) {
	if err != nil {
		return nil, in.check(nil, err)
	}
	if err := in.check(resp, nil); err != nil {
		return nil, err
	}
	deployment := resp.GetJSON200()
	if deployment == nil {
		return nil, refused("unexpected response from %s: %s, not JSON", in.url, statusLine(resp.StatusCode()))
	}
	if deployment.Id == nil {
		return nil, refused("unexpected response from %s: no deployment id in it", in.url)
	}
	return deployment, nil
}

// printDeploymentID prints the deployment id alone, or with -o json the API's answer.
func (in *instance) printDeploymentID(cmd *cobra.Command, resp deploymentResponse, deployment *api.IDeployment) error {
	if in.output == outputJSON {
		return printJSON(cmd.OutOrStdout(), resp.GetBody())
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), *deployment.Id)
	return err
}

func newDeploymentRecordCommand(o *options) *cobra.Command {
	var server, buildsFrom, file string
	var ids []int64
	var data dataFlags
	var requireAll bool

	cmd := &cobra.Command{
		Use:   "record",
		Short: "Record that builds were deployed to a server",
		Long: "Record that builds were deployed to a server now, and print the deployment's id, so that\n" +
			"D=$(bruh deployment record ...) sets D to it. The server is created if it isn't known yet.\n\n" +
			"The builds are given by their ids: --build-id (repeatable) and --builds-from, which reads a JSON array of builds\n" +
			"(the -o json output of 'bruh build search' or 'bruh build-set resolve') or an object with \"builds\" (the -o json\n" +
			"output of 'bruh deployment current'), from a file or from stdin with -. Both are combined, without duplicates.\n" +
			"The data of the deployment itself (e.g. who triggered it) is given one way: --data key=value (repeatable, string\n" +
			"values; a dot in the key nests, git.sha=x is {\"git\":{\"sha\":\"x\"}}), --data-json with one JSON object, or --data-file with a JSON object (- for standard input).\n" +
			"'bruh deployment merge-data' puts data into its builds.\n" +
			"--file takes a whole deployment as JSON (serverName, builds, data) instead of those flags.\n\n" +
			"The API skips a build id it doesn't know. The deployment is recorded either way; bruh names each skipped id\n" +
			"on stderr (bruh: warning: build <id> not found, not recorded) and still exits 0.\n" +
			"With --require-all it prints bruh: build <id> not found, not recorded for each and exits 1.",
		Example: "  bruh deployment record --server prod-01 --build-id 12 --build-id 13 --data triggered-by=release\n" +
			"  bruh build-set resolve --name staging -o json | bruh deployment record --server staging-01 --builds-from -\n" +
			"  bruh deployment current --server staging-01 -o json | bruh deployment record --server prod-01 --builds-from -",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			deployment, err := deploymentToRecord(cmd, server, ids, buildsFrom, &data, file)
			if err != nil {
				return err
			}
			in, err := o.connect(cmd)
			if err != nil {
				return err
			}
			resp, err := in.client.CreateDeploymentWithResponse(cmd.Context(), *deployment)
			recorded, err := in.deploymentResult(resp, err)
			if err != nil {
				return err
			}
			var missing []string
			for _, id := range missingBuildIDs(buildIDs(*deployment.Builds), derefBuilds(recorded.Builds)) {
				missing = append(missing, fmt.Sprintf("build %d not found, not recorded", id))
			}
			if len(missing) > 0 {
				if requireAll {
					return &ExitError{Code: ExitRefused, message: "bruh: " + strings.Join(missing, "\nbruh: ")}
				}
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "bruh: warning: "+strings.Join(missing, "\nbruh: warning: "))
			}
			return in.printDeploymentID(cmd, resp, recorded)
		},
	}
	cmd.Flags().StringVar(&server, "server", "", "name of the server deployed to (required, unless --file)")
	cmd.Flags().Int64SliceVar(&ids, "build-id", nil, "id of a deployed build, repeatable")
	cmd.Flags().StringVar(&buildsFrom, "builds-from", "", "JSON file (or - for stdin) with the deployed builds: an array of builds, or an object with \"builds\"")
	data.add(cmd, "of the deployment")
	cmd.Flags().StringVar(&file, "file", "", "JSON file (or - for stdin) with the whole deployment, instead of the flags above")
	cmd.Flags().BoolVar(&requireAll, "require-all", false, "exit 1 if the API skipped a build id (the deployment is recorded either way)")
	return cmd
}

func derefBuilds(builds *[]api.IBuild) []api.IBuild {
	if builds == nil {
		return nil
	}
	return *builds
}

// deploymentToRecord is the deployment to send: from --file, or from the other flags (exactly one of them).
func deploymentToRecord(cmd *cobra.Command, server string, ids []int64, buildsFrom string, data *dataFlags, file string) (*api.IDeployment, error) {
	flags := cmd.Flags()
	if flags.Changed("file") {
		if err := fileExcludes(cmd, append([]string{"server", "build-id", "builds-from"}, dataFlagNames...)...); err != nil {
			return nil, err
		}
		var deployment api.IDeployment
		if err := decodeFileFlag(cmd, file, &deployment); err != nil {
			return nil, err
		}
		if deployment.ServerName == nil || *deployment.ServerName == "" {
			return nil, usageError(cmd.CommandPath(), "--file has no serverName")
		}
		builds := uniqueBuilds(derefBuilds(deployment.Builds))
		for i, b := range builds {
			if b.Id == nil {
				return nil, usageError(cmd.CommandPath(), "build %d in --file has no id", i+1)
			}
		}
		deployment.Builds = &builds
		if len(builds) == 0 {
			return nil, usageError(cmd.CommandPath(), "--file has no builds to record")
		}
		return &deployment, nil
	}

	if server == "" {
		return nil, usageError(cmd.CommandPath(), "--server is required (or --file)")
	}
	builds := make([]api.IBuild, 0, len(ids))
	for _, id := range ids {
		builds = append(builds, api.IBuild{Id: &id})
	}
	if flags.Changed("builds-from") {
		more, err := buildsFromInput(cmd, buildsFrom)
		if err != nil {
			return nil, err
		}
		builds = append(builds, more...)
	}
	builds = uniqueBuilds(builds)
	if len(builds) == 0 {
		return nil, usageError(cmd.CommandPath(), "no builds to record: pass --build-id or --builds-from")
	}
	given, err := data.parse(cmd)
	if err != nil {
		return nil, err
	}
	deployment := &api.IDeployment{ServerName: &server, Builds: &builds}
	if given != nil {
		deployment.Data = &given
	}
	return deployment, nil
}

func newDeploymentCurrentCommand(o *options) *cobra.Command {
	var server string
	cmd := &cobra.Command{
		Use:   "current",
		Short: "Print the builds a server runs now",
		Long: "Print the builds of the latest deployment to a server, one line each, sorted by project:\n" +
			"project, branch, build number and build id, separated by tabs. With -o json it prints the whole\n" +
			"deployment (id, deployedAt, builds, data), which 'bruh deployment record --builds-from -' reads.\n" +
			"A server without a deployment makes it exit 1 with the API's message.",
		Example: "  bruh deployment current --server staging-01\n" +
			"  bruh deployment current --server staging-01 -o json | bruh deployment record --server prod-01 --builds-from -",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if server == "" {
				return usageError(cmd.CommandPath(), "--server must not be empty")
			}
			in, err := o.connect(cmd)
			if err != nil {
				return err
			}
			resp, err := in.client.CurrentDeploymentWithResponse(cmd.Context(), server)
			deployment, err := in.deploymentResult(resp, err)
			if err != nil {
				return err
			}
			if in.output == outputJSON {
				return printJSON(cmd.OutOrStdout(), resp.GetBody())
			}
			return printBuilds(cmd.OutOrStdout(), outputText, listedByProject(derefBuilds(deployment.Builds)))
		},
	}
	cmd.Flags().StringVar(&server, "server", "", "name of the server (required)")
	_ = cmd.MarkFlagRequired("server")
	return cmd
}

func newDeploymentMergeDataCommand(o *options) *cobra.Command {
	var id int64
	var server string
	var data dataFlags
	cmd := &cobra.Command{
		Use:   "merge-data",
		Short: "Merge data into every build of a deployment",
		Long: "Merge data into every build of a deployment, e.g. qa=passed once the tests ran against it, and print\n" +
			"the deployment's id. Keys sent overwrite, nested objects merge, other keys stay.\n" +
			"The deployment is chosen by --id, or by --server for that server's current deployment; give exactly one\n" +
			"of the two. The data is given one way: --data key=value (repeatable, string values, each key once; a dot in the\n" +
			"key nests, git.sha=x is {\"git\":{\"sha\":\"x\"}}), --data-json with one JSON object, or --data-file with a JSON object (- for standard input).\n" +
			"It changes the builds; 'bruh deployment record --data' sets the data of the deployment itself.",
		Example: "  bruh deployment merge-data --server staging-01 --data qa=passed\n" +
			"  bruh deployment merge-data --id \"$D\" --data qa=passed --data suite=smoke\n" +
			"  bruh deployment merge-data --id \"$D\" --data-json '{\"tests\":{\"passed\":120}}'",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			flags := cmd.Flags()
			if flags.Changed("id") == flags.Changed("server") {
				return usageError(cmd.CommandPath(), "pass exactly one of --id and --server")
			}
			if flags.Changed("server") && server == "" {
				return usageError(cmd.CommandPath(), "--server must not be empty")
			}
			toMerge, err := data.dataToMerge(cmd)
			if err != nil {
				return err
			}
			in, err := o.connect(cmd)
			if err != nil {
				return err
			}
			if flags.Changed("server") {
				resp, err := in.client.CurrentDeploymentWithResponse(cmd.Context(), server)
				current, err := in.deploymentResult(resp, err)
				if err != nil {
					return err
				}
				id = *current.Id
			}
			resp, err := in.client.MergeDataToDeployedBuildsWithResponse(cmd.Context(), id, toMerge)
			merged, err := in.deploymentResult(resp, err)
			if err != nil {
				return err
			}
			return in.printDeploymentID(cmd, resp, merged)
		},
	}
	cmd.Flags().Int64Var(&id, "id", 0, "id of the deployment (or --server)")
	cmd.Flags().StringVar(&server, "server", "", "name of the server whose current deployment to merge into (or --id)")
	data.add(cmd, "to merge into every build")
	return cmd
}
