package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// A token of nothing but whitespace is no token.
func TestABlankTokenInTheEnvironmentIsNoToken(t *testing.T) {
	srv, requests := serveAuth(t)

	code, stdout, stderr := bruhWithToken(t, " \n", "build-number", "next", "--project", "backend", "--branch", "main", "--url", srv.URL)

	if first, _, _ := strings.Cut(stderr, "\n"); code != ExitUsage || stdout != "" || first != "bruh: no token: set BRUH_TOKEN or pass --token-file" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if reqs := requests(); len(reqs) != 0 {
		t.Errorf("the API got requests: %+v", reqs)
	}
}

// The token from the environment is trimmed too.
func TestTheTokenInTheEnvironmentIsTrimmed(t *testing.T) {
	srv, requests := serveAuth(t)

	code, _, stderr := bruhWithToken(t, "  bruh_x\n", "build-number", "next", "--project", "backend", "--branch", "main", "--url", srv.URL)

	if reqs := requests(); code != 0 || len(reqs) != 1 || reqs[0].authorization != "Bearer bruh_x" {
		t.Errorf("got code %d, stderr %q, requests %+v", code, stderr, reqs)
	}
}

// A file that holds only whitespace is empty, and a directory is no file: both name the path and exit 2.
func TestATokenFileWithoutAnyTokenExitsWithTwo(t *testing.T) {
	tests := map[string]string{"whitespace only": writeTokenFile(t, " \r\n\t\n"), "a directory": filepath.Dir(writeTokenFile(t, "x"))}
	for name, path := range tests {
		t.Run(name, func(t *testing.T) {
			srv, requests := serveAuth(t)

			code, stdout, stderr := bruhWithToken(t, "bruh_x", "build-number", "next", "--project", "backend", "--branch", "main",
				"--url", srv.URL, "--token-file", path)

			first, _, _ := strings.Cut(stderr, "\n")
			if code != ExitUsage || stdout != "" || !strings.HasPrefix(first, "bruh: invalid --token-file \""+path+"\": ") {
				t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if reqs := requests(); len(reqs) != 0 {
				t.Errorf("the API got requests: %+v", reqs)
			}
		})
	}
}
