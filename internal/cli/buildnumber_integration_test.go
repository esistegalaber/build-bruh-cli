//go:build integration

package cli_test

import (
	"os"
	"strings"
	"testing"

	"github.com/esistegalaber/build-bruh-cli/internal/cli"
	"github.com/esistegalaber/build-bruh-cli/internal/itest"
)

// bruhWithToken runs the command line like a pipeline would, with the token in BRUH_TOKEN. The arguments carry
// their own --url.
func bruhWithToken(token string, args ...string) (code int, stdout, stderr string) {
	old, had := os.LookupEnv("BRUH_TOKEN")
	_ = os.Setenv("BRUH_TOKEN", token)
	defer func() {
		if had {
			_ = os.Setenv("BRUH_TOKEN", old)
		} else {
			_ = os.Unsetenv("BRUH_TOKEN")
		}
	}()
	var out, errOut strings.Builder
	code = cli.Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// bruh runs the command line against the real API with the token of the Team the harness made.
func bruh(args ...string) (code int, stdout, stderr string) {
	return bruhWithToken(itest.Token(), append([]string{"--url", itest.URL()}, args...)...)
}

func TestBuildNumbersAgainstARealAPI(t *testing.T) {
	project := itest.Name("t")
	target := []string{"--project", project, "--branch", "main"}
	run := func(t *testing.T, want, command string, extra ...string) {
		t.Helper()
		args := append(append([]string{"build-number", command}, target...), extra...)
		code, stdout, stderr := bruh(args...)
		if code != 0 || stdout != want+"\n" || stderr != "" {
			t.Fatalf("bruh %s: got code %d, stdout %q, stderr %q; want %q", strings.Join(args, " "), code, stdout, stderr, want)
		}
	}

	run(t, "0", "current")
	run(t, "1", "next")
	run(t, "2", "next")
	run(t, "2", "current")
	run(t, "41", "set", "--number", "41")
	run(t, "41", "current")
	run(t, "42", "next")
}

func TestBuildNumbersAreKeptPerProjectAndBranch(t *testing.T) {
	project := itest.Name("t")

	for _, branch := range []string{"main", "release 1.0", "ünï"} {
		code, stdout, stderr := bruh("build-number", "next", "--project", project, "--branch", branch)
		if code != 0 || stdout != "1\n" || stderr != "" {
			t.Errorf("branch %q: got code %d, stdout %q, stderr %q", branch, code, stdout, stderr)
		}
		code, stdout, stderr = bruh("build-number", "current", "--project", project, "--branch", branch)
		if code != 0 || stdout != "1\n" || stderr != "" {
			t.Errorf("branch %q, current: got code %d, stdout %q, stderr %q", branch, code, stdout, stderr)
		}
	}
}

// A branch with a slash goes in the path of "current", which the API's server rejects as an encoded slash (400).
func TestBuildNumbersOfABranchWithASlash(t *testing.T) {
	project := itest.Name("t")

	code, stdout, stderr := bruh("build-number", "next", "--project", project, "--branch", "feature/login")
	if code != 0 || stdout != "1\n" || stderr != "" {
		t.Errorf("next: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = bruh("build-number", "set", "--project", project, "--branch", "feature/login", "--number", "9")
	if code != 0 || stdout != "9\n" || stderr != "" {
		t.Errorf("set: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestBuildNumbersAsJSON(t *testing.T) {
	project := itest.Name("t")

	code, stdout, stderr := bruh("build-number", "set", "-o", "json", "--project", project, "--branch", "main", "--number", "7")

	want := "{\n  \"project\": \"" + project + "\",\n  \"branch\": \"main\",\n  \"number\": 7\n}\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}
	code, stdout, _ = bruh("build-number", "current", "-o", "json", "--project", project, "--branch", "main")
	if code != 0 || stdout != want {
		t.Errorf("current: got code %d, stdout %q; want %q", code, stdout, want)
	}
}

// A URL that isn't the instance's root (a wrong subpath) gets a 404 from the real API: refused, one line.
func TestARefusalFromTheRealAPIExitsWithOne(t *testing.T) {
	code, stdout, stderr := bruhWithToken(itest.Token(),
		"build-number", "next", "--url", itest.URL()+"/nope", "--project", itest.Name("t"), "--branch", "main")

	if code != cli.ExitRefused || stdout != "" || !strings.HasPrefix(stderr, "bruh: ") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	t.Logf("stderr: %s", stderr)
}

func TestAnUnreachableAPIExitsWithThree(t *testing.T) {
	code, stdout, stderr := bruhWithToken(itest.Token(),
		"build-number", "current", "--url", "http://127.0.0.1:1", "--timeout", "5s", "--project", "p", "--branch", "main")

	if code != cli.ExitUnavailable || stdout != "" || !strings.HasPrefix(stderr, "bruh: cannot reach http://127.0.0.1:1: ") {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// TC8: the API answers 401 to a token it doesn't know, and bruh reports its message.
func TestAWrongTokenIsRefusedWithTheAPIsMessage(t *testing.T) {
	code, stdout, stderr := bruhWithToken("bruh_not-a-token-of-any-team", "--url", itest.URL(),
		"build-number", "next", "--project", itest.Name("t"), "--branch", "main")

	if code != cli.ExitRefused || stdout != "" || !strings.HasPrefix(stderr, "bruh: Unknown or revoked token") {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
