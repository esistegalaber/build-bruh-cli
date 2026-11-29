package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// stdinFile is what --file takes to read standard input.
const stdinFile = "-"

// fileExcludes enforces that --file replaces the field flags: given together with one of them, it is a usage
// error. The two aren't merged, since the precedence rules would confuse.
func fileExcludes(cmd *cobra.Command, fieldFlags ...string) error {
	if !cmd.Flags().Changed("file") {
		return nil
	}
	var given []string
	for _, name := range fieldFlags {
		if cmd.Flags().Changed(name) {
			given = append(given, "--"+name)
		}
	}
	if len(given) == 0 {
		return nil
	}
	return usageError(cmd.CommandPath(), "--file replaces %s, it can't be combined with them", strings.Join(given, ", "))
}

// readFileFlag reads the JSON the --file flag names: a path, or - for standard input.
func readFileFlag(cmd *cobra.Command, path string) ([]byte, error) {
	return readInputFlag(cmd, "file", path)
}

// readInputFlag reads what a flag names: a path, or - for standard input.
func readInputFlag(cmd *cobra.Command, flag, path string) ([]byte, error) {
	var data []byte
	var err error
	if path == stdinFile {
		data, err = io.ReadAll(cmd.InOrStdin())
	} else {
		data, err = os.ReadFile(path)
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
	}
	if err != nil {
		return nil, usageError(cmd.CommandPath(), "cannot read --%s \"%s\": %s", flag, path, err)
	}
	return data, nil
}

// decodeFileFlag reads the --file JSON into v. A field the contract doesn't have is an error, so a typo
// doesn't silently drop a criterion.
func decodeFileFlag(cmd *cobra.Command, path string, v any) error {
	data, err := readFileFlag(cmd, path)
	if err != nil {
		return err
	}
	return decodeInput(cmd, "file", path, data, v, true)
}

// decodeInput decodes the one JSON value in data, which came from the flag. With strict, a field v doesn't have is
// an error.
func decodeInput(cmd *cobra.Command, flag, path string, data []byte, v any, strict bool) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(v); err != nil {
		return usageError(cmd.CommandPath(), "invalid JSON in --%s \"%s\": %s", flag, path, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return usageError(cmd.CommandPath(), "invalid JSON in --%s \"%s\": more than one value", flag, path)
	}
	return nil
}
