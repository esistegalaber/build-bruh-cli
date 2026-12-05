package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

// buildLine is how a build is printed in a list: project, branch, build number and id, separated by tabs.
// Commands that list builds (build search, build sets) all use it.
func buildLine(b api.IBuild) string {
	id := ""
	if b.Id != nil {
		id = strconv.FormatInt(*b.Id, 10)
	}
	return fmt.Sprintf("%s\t%s\t%d\t%s", b.Project, b.Branch, b.BuildNumber, id)
}

// listedBuild is a build of a list: as the API sent it (for -o json) and decoded (for text).
type listedBuild struct {
	raw   json.RawMessage
	build api.IBuild
}

// printBuilds prints builds: one line each in text, a JSON array of IBuild as the API sent them with -o json
// (`[]` when there are none).
func printBuilds(out io.Writer, format string, builds []listedBuild) error {
	if format == outputJSON {
		raws := make([]json.RawMessage, len(builds))
		for i, b := range builds {
			raws[i] = b.raw
		}
		body, err := json.Marshal(raws)
		if err != nil {
			return refused("the response isn't JSON: %s", err)
		}
		return printJSON(out, body)
	}
	for _, b := range builds {
		if _, err := fmt.Fprintln(out, buildLine(b.build)); err != nil {
			return err
		}
	}
	return nil
}

// printBuildID prints the id of a build, which is what `build merge-data` and deployments need, or with -o json the
// build as the API sent it.
func printBuildID(out io.Writer, format string, body []byte, build *api.IBuild, serverURL string) error {
	if build == nil || build.Id == nil {
		return refused("unexpected response from %s: no build id in it", serverURL)
	}
	if format == outputJSON {
		return printJSON(out, body)
	}
	_, err := fmt.Fprintln(out, strconv.FormatInt(*build.Id, 10))
	return err
}
