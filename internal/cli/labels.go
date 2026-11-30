package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

// label is one --label key=value.
type label struct{ key, value string }

// parseLabels parses the values of repeated --label flags, in order. It splits at the first '=', so a value may
// contain '='. A label without '=' or with an empty key is a usage error.
func parseLabels(cmd *cobra.Command, specs []string) ([]label, error) {
	labels := make([]label, 0, len(specs))
	for _, spec := range specs {
		key, value, found := strings.Cut(spec, "=")
		if !found {
			return nil, usageError(cmd.CommandPath(), "invalid --label %q: use key=value", spec)
		}
		if key == "" {
			return nil, usageError(cmd.CommandPath(), "invalid --label %q: the key must not be empty", spec)
		}
		labels = append(labels, label{key, value})
	}
	return labels, nil
}

// labelMap turns labels into the map the API takes. A key given twice is a usage error: the map holds one value
// per key, and keeping one of them would lose the other silently.
func labelMap(cmd *cobra.Command, labels []label) (map[string]string, error) {
	m := make(map[string]string, len(labels))
	for _, l := range labels {
		if _, dup := m[l.key]; dup {
			return nil, usageError(cmd.CommandPath(), "--label %q is given more than once: the API takes one value per key", l.key)
		}
		m[l.key] = l.value
	}
	return m, nil
}

// buildLabels turns labels into the list an IBuild takes, which may repeat a key.
func buildLabels(labels []label) *[]api.IBuildLabel {
	if len(labels) == 0 {
		return nil
	}
	out := make([]api.IBuildLabel, len(labels))
	for i := range labels {
		out[i] = api.IBuildLabel{Key: &labels[i].key, Value: &labels[i].value}
	}
	return &out
}
