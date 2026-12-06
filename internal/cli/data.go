package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

// dataFlags are the three ways to give the data of a build or deployment: --data key=value (repeatable),
// --data-json (one JSON object) and --data-file (a path, or - for standard input). One call uses one of them.
type dataFlags struct {
	pairs      []string
	jsonObject string
	file       string
}

// dataFlagNames are the names of the three flags, for the commands whose --file excludes them.
var dataFlagNames = []string{"data", "data-json", "data-file"}

// add registers the three flags on cmd. what says what the data is for in the help, e.g. "of the build".
func (d *dataFlags) add(cmd *cobra.Command, what string) {
	cmd.Flags().StringArrayVar(&d.pairs, "data", nil, "data "+what+" as key=value, split at the first '='; repeatable, each key once")
	cmd.Flags().StringVar(&d.jsonObject, "data-json", "", "data "+what+" as one JSON object, keeping its types and nesting")
	cmd.Flags().StringVar(&d.file, "data-file", "", "data "+what+" as a JSON object, from this file or - for standard input")
}

// parse returns the data the flags give, or nil if none of them was given. More than one of the flags, a JSON value
// that isn't an object, invalid JSON, a pair without '=' or with an empty key and a repeated key are usage errors.
func (d *dataFlags) parse(cmd *cobra.Command) (map[string]any, error) {
	var given []string
	for _, name := range dataFlagNames {
		if cmd.Flags().Changed(name) {
			given = append(given, "--"+name)
		}
	}
	switch {
	case len(given) > 1:
		return nil, usageError(cmd.CommandPath(), "%s can't be combined: give the data one way", strings.Join(given, ", "))
	case cmd.Flags().Changed("data"):
		return dataFromPairs(cmd, d.pairs)
	case cmd.Flags().Changed("data-json"):
		return dataFromJSON(cmd, "--data-json", []byte(d.jsonObject))
	case cmd.Flags().Changed("data-file"):
		content, err := readInputFlag(cmd, "data-file", d.file)
		if err != nil {
			return nil, err
		}
		return dataFromJSON(cmd, "--data-file \""+d.file+"\"", content)
	}
	return nil, nil
}

// dataFromPairs turns key=value pairs into flat string data. It splits at the first '=', so a value may contain '='
// and a key is taken literally, dots included.
func dataFromPairs(cmd *cobra.Command, pairs []string) (map[string]any, error) {
	data := make(map[string]any, len(pairs))
	for _, pair := range pairs {
		key, value, found := strings.Cut(pair, "=")
		switch {
		case !found:
			return nil, usageError(cmd.CommandPath(), "invalid --data %q: use key=value", pair)
		case key == "":
			return nil, usageError(cmd.CommandPath(), "invalid --data %q: the key must not be empty", pair)
		}
		if _, dup := data[key]; dup {
			return nil, usageError(cmd.CommandPath(), "--data %q is given more than once: the data holds one value per key", key)
		}
		data[key] = value
	}
	return data, nil
}

// dataFromJSON decodes one JSON object. Numbers keep their exact text (1.10 stays 1.10). source names the flag for
// the error message.
func dataFromJSON(cmd *cobra.Command, source string, content []byte) (map[string]any, error) {
	if first := firstJSONByte(content); first != '{' {
		if first == 0 || json.Valid(content) {
			return nil, usageError(cmd.CommandPath(), "%s must hold a JSON object, like {\"key\":\"value\"}", source)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(content))
	dec.UseNumber()
	var data map[string]any
	if err := dec.Decode(&data); err != nil {
		return nil, usageError(cmd.CommandPath(), "invalid JSON in %s: %s", source, oneLine(err.Error()))
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, usageError(cmd.CommandPath(), "invalid JSON in %s: more than one value", source)
	}
	return data, nil
}

// oneLine makes sure a message stays on one line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// dataToMerge is the data a merge-data command sends: it has to be given and not empty.
func (d *dataFlags) dataToMerge(cmd *cobra.Command) (map[string]any, error) {
	data, err := d.parse(cmd)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, usageError(cmd.CommandPath(), "no data to merge: pass --data key=value, --data-json or --data-file")
	}
	return data, nil
}
