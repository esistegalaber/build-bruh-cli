package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

// The exit codes of bruh, documented in the README. A pipeline retries on ExitUnavailable only.
const (
	// ExitRefused: the API answered 4xx, or answered something bruh can't parse.
	ExitRefused = 1
	// ExitUsage: bad flags, no or a bad instance URL, a TLS certificate that is rejected.
	ExitUsage = 2
	// ExitUnavailable: connection failed, timeout, or a 5xx.
	ExitUnavailable = 3
)

// ExitError is the error every command returns. It carries the exit code and the line for stderr.
type ExitError struct {
	Code    int
	message string
}

func (e *ExitError) Error() string { return e.message }

func refused(format string, args ...any) error {
	return &ExitError{Code: ExitRefused, message: "bruh: " + fmt.Sprintf(format, args...)}
}

func unavailable(format string, args ...any) error {
	return &ExitError{Code: ExitUnavailable, message: "bruh: " + fmt.Sprintf(format, args...)}
}

// usageError names the problem and points to the help of the command that was run.
func usageError(commandPath, format string, args ...any) error {
	return &ExitError{
		Code:    ExitUsage,
		message: fmt.Sprintf("bruh: %s\nRun '%s --help' for usage.", fmt.Sprintf(format, args...), commandPath),
	}
}

// ExitCode is the exit code for the error a command returned: the one it carries (found with errors.As),
// or 1 for any other error.
func ExitCode(err error) int {
	var exit *ExitError
	if errors.As(err, &exit) {
		return exit.Code
	}
	return ExitRefused
}

// Run executes bruh with the arguments, prints an error as one line on stderr and returns the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	root := NewRootCommand()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	cmd, err := root.ExecuteC()
	if err == nil {
		return 0
	}
	// Every command types its errors. What is left comes from cobra itself (unknown flags, missing required
	// flags, ...), and those are all usage errors.
	var exit *ExitError
	if !errors.As(err, &exit) {
		err = usageError(cmd.CommandPath(), "%s", err)
	}
	_, _ = fmt.Fprintln(stderr, err)
	return ExitCode(err)
}

// noArgs rejects a positional argument as a usage error.
func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if cmd.HasSubCommands() {
		return usageError(cmd.CommandPath(), "unknown command %q", args[0])
	}
	return usageError(cmd.CommandPath(), "unexpected argument %q", args[0])
}
