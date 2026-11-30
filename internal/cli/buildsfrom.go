package cli

import (
	"bytes"
	"sort"

	"github.com/spf13/cobra"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

// firstJSONByte is the first byte of data that isn't whitespace, or 0.
func firstJSONByte(data []byte) byte {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return 0
	}
	return trimmed[0]
}

// buildsFromInput reads what --builds-from names: a JSON array of IBuild (the -o json output of "build search" and
// "build-set resolve"), or an object with "builds" (the -o json output of "deployment current"). Every build needs
// its id: only ids are recorded.
func buildsFromInput(cmd *cobra.Command, path string) ([]api.IBuild, error) {
	data, err := readInputFlag(cmd, "builds-from", path)
	if err != nil {
		return nil, err
	}
	var builds []api.IBuild
	switch firstJSONByte(data) {
	case '[':
		err = decodeInput(cmd, "builds-from", path, data, &builds, false)
	case '{':
		var deployment api.IDeployment
		if err = decodeInput(cmd, "builds-from", path, data, &deployment, false); err == nil {
			if deployment.Builds == nil {
				return nil, usageError(cmd.CommandPath(), "--builds-from \"%s\" is an object without \"builds\"", path)
			}
			builds = *deployment.Builds
		}
	default:
		return nil, usageError(cmd.CommandPath(),
			"--builds-from \"%s\" must hold a JSON array of builds or an object with \"builds\"", path)
	}
	if err != nil {
		return nil, err
	}
	for i, b := range builds {
		if b.Id == nil {
			return nil, usageError(cmd.CommandPath(), "build %d in --builds-from \"%s\" has no id", i+1, path)
		}
	}
	return builds, nil
}

// uniqueBuilds drops the builds whose id an earlier one has. Builds without an id are kept.
func uniqueBuilds(builds []api.IBuild) []api.IBuild {
	seen := map[int64]bool{}
	var unique []api.IBuild
	for _, b := range builds {
		if b.Id != nil {
			if seen[*b.Id] {
				continue
			}
			seen[*b.Id] = true
		}
		unique = append(unique, b)
	}
	return unique
}

// buildIDs are the ids of the builds, in order.
func buildIDs(builds []api.IBuild) []int64 {
	ids := make([]int64, 0, len(builds))
	for _, b := range builds {
		if b.Id != nil {
			ids = append(ids, *b.Id)
		}
	}
	return ids
}

// missingBuildIDs are the sent ids that the API's answer lacks, in the order they were sent.
func missingBuildIDs(sent []int64, got []api.IBuild) []int64 {
	have := map[int64]bool{}
	for _, b := range got {
		if b.Id != nil {
			have[*b.Id] = true
		}
	}
	var missing []int64
	for _, id := range sent {
		if !have[id] {
			missing = append(missing, id)
		}
	}
	return missing
}

// listedByProject are the builds sorted by project (then branch and build number), ready for printBuilds in text.
func listedByProject(builds []api.IBuild) []listedBuild {
	sorted := append([]api.IBuild(nil), builds...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.Branch != b.Branch {
			return a.Branch < b.Branch
		}
		return a.BuildNumber < b.BuildNumber
	})
	listed := make([]listedBuild, len(sorted))
	for i, b := range sorted {
		listed[i] = listedBuild{build: b}
	}
	return listed
}
