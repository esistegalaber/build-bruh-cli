package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// authRequest is a request as the API saw it: what was called, and with which credential.
type authRequest struct{ method, path, authorization string }

// serveAuth starts an API that answers every call of bruh and records each request's Authorization header.
func serveAuth(t *testing.T) (srv *httptest.Server, requests func() []authRequest) {
	t.Helper()
	var mu sync.Mutex
	var seen []authRequest
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, authRequest{r.Method, r.URL.Path, r.Header.Get("Authorization")})
		mu.Unlock()
		var body string
		switch p := r.URL.Path; {
		case strings.HasPrefix(p, "/api/v1/build-numbers/"):
			body = `{"project":"backend","branch":"main","number":41}`
		case p == "/api/v1/builds/search":
			body = `{"data":[` + registered + `],"hasNext":false}`
		case p == "/api/v1/builds/create" || strings.HasPrefix(p, "/api/v1/builds/merge-data/"):
			body = registered
		case strings.HasPrefix(p, "/api/v1/build-sets/of/") || p == "/api/v1/build-sets/verify":
			body = resolvedSet
		case strings.HasPrefix(p, "/api/v1/build-sets/"):
			body = stagingTemplate
		case strings.HasPrefix(p, "/api/v1/deployments"):
			body = depTwoBuilds
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []authRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]authRequest(nil), seen...)
	}
}

// apiCommands is every way of calling the API: each command, and each way of choosing its target.
var apiCommands = []struct {
	name string
	args []string
}{
	{"build-number next", []string{"build-number", "next", "--project", "backend", "--branch", "main"}},
	{"build-number current", []string{"build-number", "current", "--project", "backend", "--branch", "main"}},
	{"build-number set", []string{"build-number", "set", "--project", "backend", "--branch", "main", "--number", "41"}},
	{"build register", []string{"build", "register", "--project", "backend", "--branch", "main", "--build-number", "17"}},
	{"build merge-data by id", []string{"build", "merge-data", "--id", "42", "--data", "qa=passed"}},
	{"build merge-data by project", []string{"build", "merge-data", "--project", "backend", "--branch", "main", "--build-number", "17", "--data", "qa=passed"}},
	{"build search", []string{"build", "search", "--project", "backend"}},
	{"build-set resolve", []string{"build-set", "resolve", "--name", "staging"}},
	{"build-set verify", []string{"build-set", "verify", "--template", "project=backend,branch=main"}},
	{"deployment record", []string{"deployment", "record", "--server", "prod-01", "--build-id", "1", "--build-id", "2"}},
	{"deployment current", []string{"deployment", "current", "--server", "staging-01"}},
	{"deployment merge-data by server", []string{"deployment", "merge-data", "--server", "staging-01", "--data", "qa=passed"}},
	{"deployment merge-data by id", []string{"deployment", "merge-data", "--id", "7", "--data", "qa=passed"}},
}

// bruhWithToken runs the command line with the variable BRUH_TOKEN set to token ("" is no token) and no other variables.
func bruhWithToken(t *testing.T, token string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Setenv(envURL, "")
	t.Setenv(envCACert, "")
	t.Setenv(envToken, token)
	return runBruh(args...)
}

func writeTokenFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// neverPrints fails the test when the secret is in what bruh printed (TC6).
func neverPrints(t *testing.T, secret, stdout, stderr string) {
	t.Helper()
	if strings.Contains(stdout, secret) || strings.Contains(stderr, secret) {
		t.Errorf("the token %q is in the output: stdout %q, stderr %q", secret, stdout, stderr)
	}
}

// TC1
func TestEveryCommandSendsTheTokenFromTheEnvironmentAsABearerToken(t *testing.T) {
	for _, tt := range apiCommands {
		t.Run(tt.name, func(t *testing.T) {
			srv, requests := serveAuth(t)

			code, stdout, stderr := bruhWithToken(t, "bruh_x", append(tt.args, "--url", srv.URL)...)

			if code != 0 {
				t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			reqs := requests()
			if len(reqs) == 0 {
				t.Fatal("the API got no request")
			}
			for _, req := range reqs {
				if req.authorization != "Bearer bruh_x" {
					t.Errorf("%s %s carried Authorization %q, want %q", req.method, req.path, req.authorization, "Bearer bruh_x")
				}
			}
			neverPrints(t, "bruh_x", stdout, stderr) // TC6
		})
	}
}

// TC2
func TestTokenFileSendsItsContentTrimmedAndBeatsTheEnvironment(t *testing.T) {
	target := []string{"build-number", "next", "--project", "backend", "--branch", "main"}
	for name, envToken := range map[string]string{"with BRUH_TOKEN set": "bruh_x", "without BRUH_TOKEN": ""} {
		t.Run(name, func(t *testing.T) {
			srv, requests := serveAuth(t)
			file := writeTokenFile(t, "bruh_y\n")

			code, stdout, stderr := bruhWithToken(t, envToken, append(target, "--url", srv.URL, "--token-file", file)...)

			if code != 0 || stdout != "41\n" || stderr != "" {
				t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			reqs := requests()
			if len(reqs) != 1 || reqs[0].authorization != "Bearer bruh_y" {
				t.Errorf("requests %+v, want one with Authorization %q", reqs, "Bearer bruh_y")
			}
			neverPrints(t, "bruh_y", stdout, stderr) // TC6
			neverPrints(t, "bruh_x", stdout, stderr)
		})
	}
}

// TC3
func TestWithoutATokenEveryCommandExitsWithTwoBeforeCallingTheAPI(t *testing.T) {
	for _, tt := range apiCommands {
		t.Run(tt.name, func(t *testing.T) {
			srv, requests := serveAuth(t)

			code, stdout, stderr := bruhWithToken(t, "", append(tt.args, "--url", srv.URL)...)

			if first, _, _ := strings.Cut(stderr, "\n"); code != ExitUsage || stdout != "" ||
				first != "bruh: no token: set BRUH_TOKEN or pass --token-file" {
				t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if reqs := requests(); len(reqs) != 0 {
				t.Errorf("the API got requests: %+v", reqs)
			}
		})
	}
}

// TC4
func TestAMissingOrEmptyTokenFileExitsWithTwoNamingThePath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-token")
	tests := map[string]string{"missing": missing, "empty": writeTokenFile(t, "")}
	for name, path := range tests {
		t.Run(name, func(t *testing.T) {
			srv, requests := serveAuth(t)

			code, stdout, stderr := bruhWithToken(t, "", "build-number", "next", "--project", "backend", "--branch", "main",
				"--url", srv.URL, "--token-file", path)

			first, _, _ := strings.Cut(stderr, "\n")
			if code != ExitUsage || stdout != "" || !strings.HasPrefix(first, "bruh: invalid --token-file \""+path+"\": ") {
				t.Errorf("got code %d, stdout %q, stderr %q; want a line starting with invalid --token-file %q", code, stdout, stderr, path)
			}
			if reqs := requests(); len(reqs) != 0 {
				t.Errorf("the API got requests: %+v", reqs)
			}
		})
	}
}

// TC5
func TestARejectedTokenExitsWithOneAndTheAPIsMessage(t *testing.T) {
	for _, tt := range apiCommands {
		t.Run(tt.name, func(t *testing.T) {
			var mu sync.Mutex
			var authorization []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				authorization = append(authorization, r.Header.Get("Authorization"))
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"message": "Unknown or revoked token"}`)
			}))
			t.Cleanup(srv.Close)

			code, stdout, stderr := bruhWithToken(t, "bruh_revoked", append(tt.args, "--url", srv.URL)...)

			if code != ExitRefused || stdout != "" || stderr != "bruh: Unknown or revoked token\n" {
				t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			// The token went to the API, which is what it answered 401 to
			mu.Lock()
			defer mu.Unlock()
			if len(authorization) == 0 || authorization[0] != "Bearer bruh_revoked" {
				t.Errorf("the API saw Authorization %q, want %q", authorization, "Bearer bruh_revoked")
			}
			neverPrints(t, "bruh_revoked", stdout, stderr) // TC6
		})
	}
}

// TC6: besides the checks in TC1, TC2 and TC5, the help text shows the flag, never a value for it.
func TestHelpShowsTheTokenFlagButNoTokenValue(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"build-number", "next", "--help"}, {"deployment", "record", "--help"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, stdout, stderr := bruhWithToken(t, "bruh_x", args...)

			if code != 0 {
				t.Fatalf("got code %d, stderr %q", code, stderr)
			}
			for _, want := range []string{"--token-file", "BRUH_TOKEN"} {
				if !strings.Contains(stdout, want) {
					t.Errorf("the help lacks %q:\n%s", want, stdout)
				}
			}
			neverPrints(t, "bruh_x", stdout, stderr)
		})
	}
}

// TC7 (guard): the version needs neither a token nor an instance.
func TestTheVersionWorksWithoutAToken(t *testing.T) {
	code, stdout, stderr := bruhWithToken(t, "", "--version")

	if code != 0 || !strings.HasPrefix(stdout, "bruh version ") || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
