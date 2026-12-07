package cli

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

const templateDataPrefix = "data."

// parseTemplateFlag turns one --template value, "project=<p>,branch=<b>[,build-number=<n>][,data.<key>=<value>...]",
// into an IBuildTemplate. It splits at the commas, then each field at its first "=", so a value may hold an "=".
// A dot in a data key nests, as in --data (see setDataPath). Any problem is a usage error.
func parseTemplateFlag(commandPath, value string) (api.IBuildTemplate, error) {
	bad := func(format string, args ...any) (api.IBuildTemplate, error) {
		return api.IBuildTemplate{}, usageError(commandPath, "invalid --template %q: %s", value, fmt.Sprintf(format, args...))
	}
	var project, branch string
	var number *int64
	data := map[string]any{}
	seen := map[string]bool{}
	for _, field := range strings.Split(value, ",") {
		key, val, found := strings.Cut(field, "=")
		switch {
		case field == "":
			return bad("empty field (values can't contain commas; --file takes JSON instead)")
		case !found:
			return bad("%q is not key=value (values can't contain commas; --file takes JSON instead)", field)
		case key == "":
			return bad("%q has no key", field)
		}
		if seen[key] && !strings.HasPrefix(key, templateDataPrefix) {
			return bad("duplicate field %q", key)
		}
		seen[key] = true
		switch {
		case key == "project":
			project = val
		case key == "branch":
			branch = val
		case key == "build-number":
			n, err := strconv.ParseInt(val, 10, 64)
			if err != nil || n < 1 {
				return bad("build-number %q is not a positive number", val)
			}
			number = &n
		case strings.HasPrefix(key, templateDataPrefix):
			dataKey := strings.TrimPrefix(key, templateDataPrefix)
			if dataKey == "" {
				return bad("%q has an empty data key", field)
			}
			if err := setDataPath(data, dataKey, val); err != nil {
				return bad("data %s", err)
			}
		default:
			return bad("unknown field %q (use project, branch, build-number or data.<key>)", key)
		}
	}
	if project == "" {
		return bad("project is required")
	}
	if branch == "" {
		return bad("branch is required")
	}
	template := api.IBuildTemplate{Project: &project, Branch: &branch, BuildNumber: number}
	if len(data) > 0 {
		template.Data = &data
	}
	return template, nil
}

// readTemplateFile reads a JSON list of IBuildTemplate from a file, or from stdin for "-".
func readTemplateFile(cmd *cobra.Command, path string) ([]api.IBuildTemplate, error) {
	var templates []api.IBuildTemplate
	if err := decodeFileFlag(cmd, path, &templates); err != nil {
		return nil, err
	}
	for i, t := range templates {
		if t.Project == nil || *t.Project == "" || t.Branch == nil || *t.Branch == "" {
			return nil, usageError(cmd.CommandPath(), "--file %q: template %d needs a project and a branch", path, i+1)
		}
	}
	return templates, nil
}

// missingProjects are the projects of the templates that have no build in the result, sorted and without repeats.
func missingProjects(templates []api.IBuildTemplate, builds map[string]api.IBuild) []string {
	seen := map[string]bool{}
	var missing []string
	for _, t := range templates {
		if t.Project == nil || seen[*t.Project] {
			continue
		}
		seen[*t.Project] = true
		if _, ok := builds[*t.Project]; !ok {
			missing = append(missing, *t.Project)
		}
	}
	sort.Strings(missing)
	return missing
}
