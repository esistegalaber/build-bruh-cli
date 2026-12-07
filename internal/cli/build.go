package cli

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/spf13/cobra"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

// allPageSize is the page size `build search --all` fetches with.
const allPageSize = 100

// defaultLimit is how many builds `build search` prints without --limit or --all.
const defaultLimit = 10

// buildResponse is what the calls that answer with one build return.
type buildResponse interface {
	response
	GetJSON200() *api.IBuild
}

func newBuildCommand(o *options) *cobra.Command {
	group := &cobra.Command{
		Use:   "build",
		Short: "Register, add data to and search builds",
		Long: "Register, add data to and search builds.\n" +
			"A pipeline draws a number with 'bruh build-number next', registers the build with it, merges more data into\n" +
			"the build as it passes checks, and looks builds up by project, branch, number or data.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	group.AddCommand(newBuildRegisterCommand(o), newBuildMergeDataCommand(o), newBuildSearchCommand(o))
	return group
}

// printBuild checks the answer to a call that returns one build and prints its id (or, with -o json, the build).
func (in *instance) printBuild(cmd *cobra.Command, resp buildResponse, err error) error {
	if err != nil {
		return in.check(nil, err)
	}
	if err := in.check(resp, nil); err != nil {
		return err
	}
	if resp.GetJSON200() == nil {
		return refused("unexpected response from %s: %s, not JSON", in.url, statusLine(resp.StatusCode()))
	}
	return printBuildID(cmd.OutOrStdout(), in.output, resp.GetBody(), resp.GetJSON200(), in.url)
}

// missingFlags lists the flags of names that weren't given, as "--a, --b".
func missingFlags(cmd *cobra.Command, names ...string) []string {
	var missing []string
	for _, name := range names {
		if !cmd.Flags().Changed(name) {
			missing = append(missing, "--"+name)
		}
	}
	return missing
}

func newBuildRegisterCommand(o *options) *cobra.Command {
	var project, branch, file string
	var buildNumber int64
	var data dataFlags
	register := &cobra.Command{
		Use:   "register",
		Short: "Register a build",
		Long: "Register a finished build of a project and branch under a build number, with optional data.\n" +
			"It prints the id of the new build, which 'bruh build merge-data' and deployments use; with -o json it prints the build.\n" +
			"The build number is drawn beforehand: N=$(bruh build-number next --project backend --branch main).\n" +
			"A build with the same project, branch and number already registered is refused (exit code 1).\n\n" +
			"The data is free-form JSON, e.g. the git commit or the Docker image, given one way: --data key=value (repeatable,\n" +
			"string values; a dot in the key nests, git.sha=x is {\"git\":{\"sha\":\"x\"}}), --data-json with one JSON object\n" +
			"(typed values, keys with a dot), or --data-file with a JSON object (- for standard input).\n" +
			"Instead of the flags, --file takes an IBuild as JSON (- for standard input); the file and the flags can't be combined.",
		Example: "  bruh build register --project backend --branch main --build-number \"$N\" --data git-sha=\"$CI_COMMIT_SHA\"\n" +
			"  bruh build register --project backend --branch main --build-number \"$N\" --data-json '{\"tests\":{\"passed\":120}}'\n" +
			"  bruh build register --file build.json",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var build api.IBuild
			if cmd.Flags().Changed("file") {
				if err := fileExcludes(cmd, append([]string{"project", "branch", "build-number"}, dataFlagNames...)...); err != nil {
					return err
				}
				if err := decodeFileFlag(cmd, file, &build); err != nil {
					return err
				}
			} else {
				if missing := missingFlags(cmd, "project", "branch", "build-number"); len(missing) > 0 {
					return usageError(cmd.CommandPath(), "%s required (or --file)", strings.Join(missing, ", "))
				}
				if project == "" || branch == "" {
					return usageError(cmd.CommandPath(), "--project and --branch must not be empty")
				}
				given, err := data.parse(cmd)
				if err != nil {
					return err
				}
				build = api.IBuild{Project: project, Branch: branch, BuildNumber: buildNumber}
				if given != nil {
					build.Data = &given
				}
			}
			in, err := o.connect(cmd)
			if err != nil {
				return err
			}
			resp, err := in.client.CreateBuildWithResponse(cmd.Context(), build)
			return in.printBuild(cmd, resp, err)
		},
	}
	register.Flags().StringVar(&project, "project", "", "project name (required)")
	register.Flags().StringVar(&branch, "branch", "", "branch name, e.g. \"$CI_COMMIT_BRANCH\" (required)")
	register.Flags().Int64Var(&buildNumber, "build-number", 0, "the build number, e.g. from 'bruh build-number next' (required)")
	data.add(register, "of the build")
	register.Flags().StringVar(&file, "file", "", "an IBuild as JSON, from this file or - for standard input, instead of the flags above")
	return register
}

func newBuildMergeDataCommand(o *options) *cobra.Command {
	var id, buildNumber int64
	var project, branch string
	var data dataFlags
	merge := &cobra.Command{
		Use:   "merge-data",
		Short: "Merge data into a build",
		Long: "Merge data into a registered build, e.g. once it has passed further testing. Keys sent overwrite, nested\n" +
			"objects merge, other keys stay.\n" +
			"Choose the build by --id, or by --project, --branch and --build-number (exactly one of the two); the second\n" +
			"is looked up first and exits with code 1 if there is no such build.\n" +
			"It prints the id of the build; with -o json it prints the updated build.\n\n" +
			"The data is given one way: --data key=value (repeatable, string values, each key once; a dot in\n" +
			"the key nests, git.sha=x is {\"git\":{\"sha\":\"x\"}}), --data-json with one\n" +
			"JSON object, or --data-file with a JSON object (- for standard input).",
		Example: "  bruh build merge-data --project backend --branch main --build-number \"$N\" --data qa=passed\n" +
			"  bruh build merge-data --id 42 --data qa=passed --data docker-image=backend:42\n" +
			"  bruh build merge-data --id 42 --data-file data.json",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			byID := cmd.Flags().Changed("id")
			givenTarget := cmd.Flags().Changed("project") || cmd.Flags().Changed("branch") || cmd.Flags().Changed("build-number")
			switch {
			case byID && givenTarget:
				return usageError(cmd.CommandPath(), "choose the build by --id or by --project, --branch and --build-number, not both")
			case !byID && !givenTarget:
				return usageError(cmd.CommandPath(), "choose the build: --id, or --project, --branch and --build-number")
			case !byID:
				if missing := missingFlags(cmd, "project", "branch", "build-number"); len(missing) > 0 {
					return usageError(cmd.CommandPath(), "%s required to choose the build (or --id)", strings.Join(missing, ", "))
				}
				if project == "" || branch == "" {
					return usageError(cmd.CommandPath(), "--project and --branch must not be empty")
				}
			}
			toMerge, err := data.dataToMerge(cmd)
			if err != nil {
				return err
			}

			in, err := o.connect(cmd)
			if err != nil {
				return err
			}
			if !byID {
				if id, err = in.findBuild(cmd.Context(), project, branch, buildNumber); err != nil {
					return err
				}
			}
			resp, err := in.client.MergeBuildDataWithResponse(cmd.Context(), id, toMerge)
			return in.printBuild(cmd, resp, err)
		},
	}
	merge.Flags().Int64Var(&id, "id", 0, "id of the build, as 'bruh build register' prints it")
	merge.Flags().StringVar(&project, "project", "", "project of the build, with --branch and --build-number")
	merge.Flags().StringVar(&branch, "branch", "", "branch of the build, with --project and --build-number")
	merge.Flags().Int64Var(&buildNumber, "build-number", 0, "build number of the build, with --project and --branch")
	data.add(merge, "to merge")
	return merge
}

// findBuild looks a build up by project, branch and number, with the search's exclusive bounds one either side.
func (in *instance) findBuild(ctx context.Context, project, branch string, buildNumber int64) (int64, error) {
	page, err := in.searchPage(ctx, api.IBuildSearch{
		Project:        &project,
		Branch:         &branch,
		MinBuildNumber: refOf(buildNumber - 1),
		MaxBuildNumber: refOf(buildNumber + 1),
	})
	if err != nil {
		return 0, err
	}
	for _, listed := range page.builds {
		if b := listed.build; b.Id != nil && b.Project == project && b.Branch == branch && b.BuildNumber == buildNumber {
			return *b.Id, nil
		}
	}
	return 0, refused("no build %d of project %q, branch %q", buildNumber, project, branch)
}

type searchFlags struct {
	project, branch, sort, order, file string
	data                               dataFlags
	from, to                           int64
	limit                              int32
	all                                bool
}

func newBuildSearchCommand(o *options) *cobra.Command {
	var f searchFlags
	search := &cobra.Command{
		Use:   "search",
		Short: "Search builds",
		Long: "Search builds, latest first. Every filter is optional. It prints one line per build, without a header:\n" +
			"project, branch, build number and id, separated by tabs; with -o json, a JSON array of the builds.\n" +
			"Nothing found prints nothing (an empty array with -o json) and exits with code 0.\n\n" +
			"The data filter matches builds whose data contains ALL of it, at any depth, with exact values (case-sensitive\n" +
			"strings, types count). Give it one way: --data key=value (repeatable, string values; a dot in the key nests,\n" +
			"git.sha=x matches {\"git\":{\"sha\":\"x\"}}), --data-json with one JSON\n" +
			"object (typed values too), or --data-file with a JSON object (- for standard input).\n" +
			"--from and --to are inclusive. --limit (default 10) caps the number of builds, --all prints every match.\n" +
			"So --limit 1 --data qa=passed finds the latest build with that data.\n\n" +
			"Instead of the flags, --file takes an IBuildSearch as JSON (- for standard input), and its page and\n" +
			"pageSize pick the one page that is fetched; the file and the flags can't be combined.",
		Example: "  bruh build search --project backend --branch main --data qa=passed --limit 1\n" +
			"  bruh build search --project backend --from 40 --to 50 --sort buildNumber --order asc --all\n" +
			"  bruh build search --file search.json",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var criteria api.IBuildSearch
			all := false
			if cmd.Flags().Changed("file") {
				if err := fileExcludes(cmd, append([]string{"project", "branch", "from", "to", "sort", "order", "limit", "all"}, dataFlagNames...)...); err != nil {
					return err
				}
				if err := decodeFileFlag(cmd, f.file, &criteria); err != nil {
					return err
				}
			} else {
				var err error
				if criteria, err = f.criteria(cmd); err != nil {
					return err
				}
				all = f.all
			}
			in, err := o.connect(cmd)
			if err != nil {
				return err
			}
			builds, err := in.searchBuilds(cmd.Context(), criteria, all)
			if err != nil {
				return err
			}
			return printBuilds(cmd.OutOrStdout(), in.output, builds)
		},
	}
	fl := search.Flags()
	fl.StringVar(&f.project, "project", "", "only builds of this project")
	fl.StringVar(&f.branch, "branch", "", "only builds of this branch")
	f.data.add(search, "filter")
	fl.Int64Var(&f.from, "from", 0, "only build numbers from this one on (inclusive)")
	fl.Int64Var(&f.to, "to", 0, "only build numbers up to this one (inclusive)")
	fl.StringVar(&f.sort, "sort", "buildNumber", "build attribute to sort by")
	fl.StringVar(&f.order, "order", "desc", "sort order: asc or desc")
	fl.Int32Var(&f.limit, "limit", defaultLimit, "print at most this many builds")
	fl.BoolVar(&f.all, "all", false, "print every matching build, fetching page after page (instead of --limit)")
	fl.StringVar(&f.file, "file", "", "an IBuildSearch as JSON, from this file or - for standard input, instead of the flags above")
	return search
}

// criteria turns the flags into the API's search: inclusive --from/--to into its exclusive bounds, --limit into
// the page size.
func (f *searchFlags) criteria(cmd *cobra.Command) (api.IBuildSearch, error) {
	if f.all && cmd.Flags().Changed("limit") {
		return api.IBuildSearch{}, usageError(cmd.CommandPath(), "--all and --limit can't be combined")
	}
	if f.limit < 1 {
		return api.IBuildSearch{}, usageError(cmd.CommandPath(), "invalid --limit %d: it must be at least 1", f.limit)
	}
	direction := api.SortDirection(strings.ToUpper(f.order))
	if !direction.Valid() {
		return api.IBuildSearch{}, usageError(cmd.CommandPath(), "invalid --order %q: use asc or desc", f.order)
	}
	data, err := f.data.parse(cmd)
	if err != nil {
		return api.IBuildSearch{}, err
	}
	criteria := api.IBuildSearch{SortAttribute: &f.sort, SortDirection: &direction, PageSize: &f.limit}
	if f.all {
		criteria.PageSize = refOf(int32(allPageSize))
	}
	if f.project != "" {
		criteria.Project = &f.project
	}
	if f.branch != "" {
		criteria.Branch = &f.branch
	}
	if len(data) > 0 {
		criteria.Data = &data
	}
	if cmd.Flags().Changed("from") {
		criteria.MinBuildNumber = refOf(f.from - 1)
	}
	if cmd.Flags().Changed("to") {
		criteria.MaxBuildNumber = refOf(f.to + 1)
	}
	return criteria, nil
}

// buildPage is one page of the API's IBuildSearchResult, as far as bruh reads it.
type buildPage struct {
	builds  []listedBuild
	hasNext bool
}

// searchPage fetches the page that criteria describes.
func (in *instance) searchPage(ctx context.Context, criteria api.IBuildSearch) (*buildPage, error) {
	resp, err := in.client.SearchBuildsWithResponse(ctx, criteria)
	if err != nil {
		return nil, in.check(nil, err)
	}
	if err := in.check(resp, nil); err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, refused("unexpected response from %s: %s, not JSON", in.url, statusLine(resp.StatusCode()))
	}
	// The builds are also kept as the API sent them, for -o json. The client parsed the same body, so this can't fail.
	var raw struct {
		Data []json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(resp.Body, &raw)
	page := &buildPage{hasNext: resp.JSON200.HasNext != nil && *resp.JSON200.HasNext}
	if resp.JSON200.Data != nil {
		for i, b := range *resp.JSON200.Data {
			page.builds = append(page.builds, listedBuild{raw: raw.Data[i], build: b})
		}
	}
	return page, nil
}

// searchBuilds returns the builds of one page, or with all of every page, in the API's order.
func (in *instance) searchBuilds(ctx context.Context, criteria api.IBuildSearch, all bool) ([]listedBuild, error) {
	var builds []listedBuild
	for {
		page, err := in.searchPage(ctx, criteria)
		if err != nil {
			return nil, err
		}
		builds = append(builds, page.builds...)
		// An empty page ends the loop too, so a server that keeps saying hasNext can't make it run forever
		if !all || !page.hasNext || len(page.builds) == 0 {
			return builds, nil
		}
		next := int32(0)
		if criteria.Page != nil {
			next = *criteria.Page
		}
		criteria.Page = refOf(next + 1)
	}
}

func refOf[T any](v T) *T { return &v }
