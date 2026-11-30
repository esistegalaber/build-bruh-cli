package cli

import (
	"encoding/json"
	"io"
	"sort"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

// printResolvedBuilds prints the builds of a resolved build set (a map without order) sorted by project, as
// printBuilds prints any list of builds.
func printResolvedBuilds(out io.Writer, output string, builds map[string]api.IBuild) error {
	projects := make([]string, 0, len(builds))
	for project := range builds {
		projects = append(projects, project)
	}
	sort.Strings(projects)

	sorted := make([]listedBuild, 0, len(projects))
	for _, project := range projects {
		raw, err := json.Marshal(builds[project])
		if err != nil {
			return refused("cannot print the builds: %s", err)
		}
		sorted = append(sorted, listedBuild{raw: raw, build: builds[project]})
	}
	return printBuilds(out, output, sorted)
}
