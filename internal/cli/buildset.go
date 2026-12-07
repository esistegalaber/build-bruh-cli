package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

func newBuildSetCommand(o *options) *cobra.Command {
	group := &cobra.Command{
		Use:   "build-set",
		Short: "Resolve a build set, or verify build templates, to the builds they select",
		Long: "Resolve a build set, or verify build templates, to the builds they select.\n" +
			"A pipeline asks which builds to deploy before it deploys them.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	group.AddCommand(newBuildSetResolveCommand(o), newBuildSetVerifyCommand(o))
	return group
}

const resultHelp = "\n\nText output is one line per build, sorted by project, with tab-separated fields:\n" +
	"project, branch, build number, build id. With -o json it is a JSON array of builds (as 'bruh build search' prints).\n" +
	"The API leaves out a template that matches no build, so that project is named on stderr:\n" +
	"\"bruh: warning: no build matches the template for project <project>\". The exit code stays 0,\n" +
	"unless --require-all is given: then each project is an error line, \"bruh: no build matches the template for\n" +
	"project <project>\", the exit code is 1 and nothing is printed on stdout."

func newBuildSetResolveCommand(o *options) *cobra.Command {
	var name string
	var requireAll bool
	cmd := &cobra.Command{
		Use:   "resolve",
		Short: "Print the builds a build set resolves to",
		Long: "Print the builds a build set resolves to: per project, the build its template selects (the pinned build number, " +
			"else the latest build of the branch whose data contains all the template's data). An unknown build set exits 1." + resultHelp,
		Example: "  bruh build-set resolve --name staging\n" +
			"  bruh build-set resolve --name staging --require-all | while IFS=$'\\t' read -r project branch number id; do ...; done",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if name == "" {
				return usageError(cmd.CommandPath(), "--name must not be empty")
			}
			in, err := o.connect(cmd)
			if err != nil {
				return err
			}
			resolved, err := in.client.ResolveBuildSetWithResponse(cmd.Context(), name)
			if err != nil {
				return in.check(nil, err)
			}
			if err := in.check(resolved, nil); err != nil {
				return err
			}
			builds, err := resolvedBuilds(in, resolved.GetJSON200(), resolved)
			if err != nil {
				return err
			}
			// the resolved set leaves out what it can't resolve, so the template tells which projects are missing
			template, err := in.client.GetBuildSetWithResponse(cmd.Context(), name)
			if err != nil {
				return in.check(nil, err)
			}
			if err := in.check(template, nil); err != nil {
				return err
			}
			if template.GetJSON200() == nil {
				return refused("unexpected response from %s: %s, not JSON", in.url, statusLine(template.StatusCode()))
			}
			var templates []api.IBuildTemplate
			if t := template.GetJSON200().BuildTemplates; t != nil {
				templates = *t
			}
			return finishBuildSet(cmd, in, templates, builds, requireAll)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name of the build set (required)")
	cmd.Flags().BoolVar(&requireAll, "require-all", false, "exit 1 if a template matches no build, instead of only warning")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func newBuildSetVerifyCommand(o *options) *cobra.Command {
	var templateFlags []string
	var file string
	var requireAll bool
	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Print the builds ad-hoc build templates would select",
		Long: "Print the builds ad-hoc build templates would select, without saving them. Give a --template per project.\n" +
			"A template is \"project=<p>,branch=<b>[,build-number=<n>][,data.<key>=<value>...]\": project and branch are\n" +
			"required; build-number pins a build, else the latest build of the branch whose data contains all the template's data is selected.\n" +
			"A field is split at its first \"=\", so a value may hold an \"=\", but not a comma. A dot in a data key nests:\n" +
			"data.git.sha=x is {\"git\":{\"sha\":\"x\"}}; a key with a literal dot needs --file. For values with commas,\n" +
			"--file takes a JSON list of build templates (the API's IBuildTemplate) instead of --template; '-' reads stdin." + resultHelp,
		Example: "  bruh build-set verify --template project=backend,branch=main,data.qa=passed --template project=ui,branch=main\n" +
			"  bruh build-set verify --file templates.json --require-all",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			templates, err := verifyTemplates(cmd, templateFlags, file)
			if err != nil {
				return err
			}
			in, err := o.connect(cmd)
			if err != nil {
				return err
			}
			verified, err := in.client.ResolveBuildTemplatesWithResponse(cmd.Context(), templates)
			if err != nil {
				return in.check(nil, err)
			}
			if err := in.check(verified, nil); err != nil {
				return err
			}
			builds, err := resolvedBuilds(in, verified.GetJSON200(), verified)
			if err != nil {
				return err
			}
			return finishBuildSet(cmd, in, templates, builds, requireAll)
		},
	}
	cmd.Flags().StringArrayVar(&templateFlags, "template", nil,
		"build template project=<p>,branch=<b>[,build-number=<n>][,data.<key>=<value>...], repeatable")
	cmd.Flags().StringVar(&file, "file", "", "JSON list of build templates, instead of --template; '-' reads stdin")
	cmd.Flags().BoolVar(&requireAll, "require-all", false, "exit 1 if a template matches no build, instead of only warning")
	return cmd
}

// verifyTemplates is what to verify, from --template or --file (exactly one of them).
func verifyTemplates(cmd *cobra.Command, templateFlags []string, file string) ([]api.IBuildTemplate, error) {
	path := cmd.CommandPath()
	if err := fileExcludes(cmd, "template"); err != nil {
		return nil, err
	}
	switch {
	case cmd.Flags().Changed("file"):
		if file == "" {
			return nil, usageError(path, "--file must not be empty")
		}
		templates, err := readTemplateFile(cmd, file)
		if err == nil && len(templates) == 0 {
			err = usageError(path, "--file %q holds no templates", file)
		}
		if err == nil {
			err = checkOneTemplatePerProject(path, templates)
		}
		return templates, err
	case len(templateFlags) == 0:
		return nil, usageError(path, "give at least one --template, or a --file")
	}
	templates := make([]api.IBuildTemplate, 0, len(templateFlags))
	for _, value := range templateFlags {
		template, err := parseTemplateFlag(path, value)
		if err != nil {
			return nil, err
		}
		templates = append(templates, template)
	}
	return templates, checkOneTemplatePerProject(path, templates)
}

// checkOneTemplatePerProject is a usage error if two templates name the same project: the API keys its result by
// project, so one of them would be dropped silently.
func checkOneTemplatePerProject(commandPath string, templates []api.IBuildTemplate) error {
	seen := map[string]bool{}
	for _, t := range templates {
		if t.Project == nil {
			continue
		}
		if seen[*t.Project] {
			return usageError(commandPath, "more than one template for project %s: the result has one build per project", *t.Project)
		}
		seen[*t.Project] = true
	}
	return nil
}

// resolvedBuilds is the builds of a successful answer (none if it has no builds), or a refusal if it isn't an IBuildSet.
func resolvedBuilds(in *instance, set *api.IBuildSet, resp response) (map[string]api.IBuild, error) {
	if set == nil {
		return nil, refused("unexpected response from %s: %s, not JSON", in.url, statusLine(resp.StatusCode()))
	}
	if set.Builds == nil {
		return map[string]api.IBuild{}, nil
	}
	return *set.Builds, nil
}

// finishBuildSet reports the templates that matched no build, then prints the builds. With requireAll the report
// is the error (the same lines without the "warning:") and nothing is printed; otherwise the lines are warnings on
// stderr and the exit code stays 0.
func finishBuildSet(cmd *cobra.Command, in *instance, templates []api.IBuildTemplate, builds map[string]api.IBuild, requireAll bool) error {
	var lines []string
	for _, project := range missingProjects(templates, builds) {
		lines = append(lines, "no build matches the template for project "+project)
	}
	if requireAll && len(lines) > 0 {
		return refused("%s", strings.Join(lines, "\nbruh: "))
	}
	for _, line := range lines {
		cmd.PrintErrln("bruh: warning: " + line)
	}
	return printResolvedBuilds(cmd.OutOrStdout(), in.output, builds)
}
