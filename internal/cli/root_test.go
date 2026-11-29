package cli

import (
	"bytes"
	"strings"
	"testing"
)

func execute(t *testing.T, args ...string) string {
	t.Helper()
	cmd := NewRootCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("bruh %s: %v", strings.Join(args, " "), err)
	}
	return out.String()
}

func TestVersionPrintsTheVersionThatWasSet(t *testing.T) {
	old := version
	version = "1.2.3"
	t.Cleanup(func() { version = old })

	out := execute(t, "--version")

	if want := "bruh version 1.2.3\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestVersionWithoutLdflagsPrintsDev(t *testing.T) {
	old := version
	version = ""
	t.Cleanup(func() { version = old })

	out := execute(t, "--version")

	// The test binary carries no module version, so it falls back to dev.
	if want := "bruh version dev\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestHelpPrintsTheUsage(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {}} {
		out := execute(t, args...)

		for _, want := range []string{"command-line client for Build Bruh", "Usage:", "bruh [flags]", "--version"} {
			if !strings.Contains(out, want) {
				t.Errorf("bruh %s: help text lacks %q:\n%s", strings.Join(args, " "), want, out)
			}
		}
	}
}

func TestUnknownArgumentFails(t *testing.T) {
	cmd := NewRootCommand()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"nope"})

	if err := cmd.Execute(); err == nil {
		t.Error("expected an error for an unknown command")
	}
}
