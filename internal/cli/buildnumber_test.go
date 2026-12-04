package cli

import (
	"encoding/json"
	"encoding/pem"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testToken is the Team's token the helpers set, since every command needs one.
const testToken = "bruh_test"

// bruh runs the command line against the instance in url, with a token and no other variables from the environment.
func bruh(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Setenv(envURL, "")
	t.Setenv(envCACert, "")
	t.Setenv(envToken, testToken)
	return runBruh(args...)
}

func runBruh(args ...string) (code int, stdout, stderr string) {
	var out, errOut strings.Builder
	code = Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// serve starts a server that answers every request with the status and body, and records the last request.
func serve(t *testing.T, status int, contentType, body string) (srv *httptest.Server, last *recorded) {
	t.Helper()
	last = &recorded{}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last.record(r)
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, last
}

type recorded struct {
	method, path, escapedPath, body string
}

func (r *recorded) record(req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.method, r.path, r.escapedPath, r.body = req.Method, req.URL.Path, req.URL.EscapedPath(), string(body)
}

func TestNextPrintsTheNumberAlone(t *testing.T) {
	srv, last := serve(t, 200, "application/json", `{"project":"backend","branch":"main","number":17}`)

	code, stdout, stderr := bruh(t, "build-number", "next", "--url", srv.URL, "--project", "backend", "--branch", "main")

	if code != 0 || stdout != "17\n" || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if last.method != "POST" || last.path != "/api/v1/build-numbers/next" {
		t.Errorf("called %s %s", last.method, last.path)
	}
	var sent map[string]string
	if err := json.Unmarshal([]byte(last.body), &sent); err != nil || sent["project"] != "backend" || sent["branch"] != "main" {
		t.Errorf("sent %q", last.body)
	}
}

func TestCurrentPrintsZeroWhenNoNumberWasHandedOut(t *testing.T) {
	srv, last := serve(t, 200, "application/json", `{"project":"backend","branch":"main","number":0}`)

	code, stdout, _ := bruh(t, "build-number", "current", "--url", srv.URL, "--project", "backend", "--branch", "main")

	if code != 0 || stdout != "0\n" {
		t.Errorf("got code %d, stdout %q", code, stdout)
	}
	if last.method != "GET" || last.path != "/api/v1/build-numbers/current/backend/main" {
		t.Errorf("called %s %s", last.method, last.path)
	}
}

func TestCurrentEscapesTheBranchInThePath(t *testing.T) {
	srv, last := serve(t, 200, "application/json", `{"number":3}`)

	code, stdout, _ := bruh(t, "build-number", "current", "--url", srv.URL, "--project", "my project", "--branch", "feature/x")

	if code != 0 || stdout != "3\n" {
		t.Errorf("got code %d, stdout %q", code, stdout)
	}
	if want := "/api/v1/build-numbers/current/my%20project/feature%2Fx"; last.escapedPath != want {
		t.Errorf("called %s, want %s", last.escapedPath, want)
	}
}

func TestSetSendsTheNumber(t *testing.T) {
	srv, last := serve(t, 200, "application/json", `{"project":"backend","branch":"main","number":41}`)

	code, stdout, _ := bruh(t, "build-number", "set", "--url", srv.URL, "--project", "backend", "--branch", "main", "--number", "41")

	if code != 0 || stdout != "41\n" {
		t.Errorf("got code %d, stdout %q", code, stdout)
	}
	if last.method != "POST" || last.path != "/api/v1/build-numbers/set" {
		t.Errorf("called %s %s", last.method, last.path)
	}
	var sent struct {
		Project, Branch string
		Number          int64
	}
	if err := json.Unmarshal([]byte(last.body), &sent); err != nil || sent.Project != "backend" || sent.Branch != "main" || sent.Number != 41 {
		t.Errorf("sent %q", last.body)
	}
}

func TestSetAcceptsZero(t *testing.T) {
	srv, last := serve(t, 200, "application/json", `{"number":0}`)

	code, stdout, _ := bruh(t, "build-number", "set", "--url", srv.URL, "--project", "p", "--branch", "b", "--number", "0")

	if code != 0 || stdout != "0\n" || !strings.Contains(last.body, `"number":0`) {
		t.Errorf("got code %d, stdout %q, sent %q", code, stdout, last.body)
	}
}

func TestJSONOutputIsTheAnswerIndented(t *testing.T) {
	srv, _ := serve(t, 200, "application/json", `{"project":"backend","branch":"main","number":17}`)

	for _, command := range []string{"next", "current", "set"} {
		args := []string{"build-number", command, "-o", "json", "--url", srv.URL, "--project", "backend", "--branch", "main"}
		if command == "set" {
			args = append(args, "--number", "17")
		}
		code, stdout, stderr := bruh(t, args...)

		want := "{\n  \"project\": \"backend\",\n  \"branch\": \"main\",\n  \"number\": 17\n}\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Errorf("%s: got code %d, stdout %q, stderr %q", command, code, stdout, stderr)
		}
	}
}

func TestExitCodesAndStderr(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		contentType string
		body        string
		code        int
		stderr      string // the whole line, with %s for the URL
	}{
		{"refused with the API's message and description", 400, "application/json",
			`{"key":"invalid-request","description":"Invalid request","message":"project must not be blank"}`,
			ExitRefused, "bruh: project must not be blank (Invalid request)\n"},
		{"refused with a message only", 404, "application/json", `{"message":"No such build"}`,
			ExitRefused, "bruh: No such build\n"},
		{"refused without a JSON body", 404, "text/html", "<h1>Not Found</h1>",
			ExitRefused, "bruh: %s answered 404 Not Found\n"},
		{"unavailable on a 502 from a proxy", 502, "text/html", "<h1>Bad Gateway</h1>",
			ExitUnavailable, "bruh: %s answered 502 Bad Gateway\n"},
		{"unavailable on a 500 with an API error", 500, "application/json", `{"message":"boom","description":"Server error"}`,
			ExitUnavailable, "bruh: %s answered 500 Internal Server Error\n"},
		{"unavailable on a 503", 503, "text/plain", "starting", ExitUnavailable, "bruh: %s answered 503 Service Unavailable\n"},
		{"unparseable on a 200 that isn't JSON", 200, "text/html", "<html>login</html>",
			ExitRefused, "bruh: unexpected response from %s: 200 OK, not JSON\n"},
		{"unparseable on invalid JSON", 200, "application/json", `{"number":`,
			ExitRefused, "bruh: unexpected response from %s: unexpected end of JSON input\n"},
		{"unparseable on a 200 without a number", 200, "application/json", `{}`,
			ExitRefused, "bruh: unexpected response from %s: no build number in it\n"},
		{"unexpected status", 204, "application/json", "", ExitRefused, "bruh: unexpected response from %s: 204 No Content\n"},
	}
	for _, tt := range tests {
		for _, format := range []string{outputText, outputJSON} {
			t.Run(tt.name+" "+format, func(t *testing.T) {
				srv, _ := serve(t, tt.status, tt.contentType, tt.body)

				code, stdout, stderr := bruh(t, "build-number", "next", "-o", format, "--url", srv.URL, "--project", "p", "--branch", "b")

				want := strings.Replace(tt.stderr, "%s", srv.URL, 1)
				// -o json shapes only what goes to stdout; the errors stay text
				if code != tt.code || stdout != "" || stderr != want {
					t.Errorf("got code %d, stdout %q, stderr %q; want code %d, stderr %q", code, stdout, stderr, tt.code, want)
				}
			})
		}
	}
}

func TestUnreachableInstanceIsUnavailable(t *testing.T) {
	srv, _ := serve(t, 200, "application/json", `{}`)
	srv.Close()

	code, stdout, stderr := bruh(t, "build-number", "next", "--url", srv.URL, "--project", "p", "--branch", "b")

	if code != ExitUnavailable || stdout != "" || !strings.HasPrefix(stderr, "bruh: cannot reach "+srv.URL+": ") ||
		strings.Count(stderr, "\n") != 1 {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestTimeoutIsUnavailable(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })

	start := time.Now()
	code, stdout, stderr := bruh(t, "build-number", "current", "--timeout", "100ms",
		"--url", srv.URL, "--project", "p", "--branch", "b")

	if want := "bruh: cannot reach " + srv.URL + ": timed out after 100ms\n"; code != ExitUnavailable || stdout != "" || stderr != want {
		t.Errorf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("took %s", elapsed)
	}
}

func TestUsageErrors(t *testing.T) {
	dir := t.TempDir()
	noCert := filepath.Join(dir, "empty.pem")
	if err := os.WriteFile(noCert, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	next := []string{"build-number", "next"}
	target := []string{"--project", "p", "--branch", "b"}
	join := func(parts ...[]string) []string {
		var all []string
		for _, p := range parts {
			all = append(all, p...)
		}
		return all
	}
	hint := func(command string) string { return "Run '" + command + " --help' for usage.\n" }

	tests := []struct {
		name    string
		args    []string
		problem string
		command string
	}{
		{"no URL", join(next, target), "no instance URL: pass --url or set BRUH_URL", "bruh build-number next"},
		{"empty URL", join(next, target, []string{"--url", ""}), "no instance URL: pass --url or set BRUH_URL", "bruh build-number next"},
		{"URL without a scheme", join(next, target, []string{"--url", "bruh.example.com"}),
			`invalid --url "bruh.example.com": it must be an absolute http or https URL, e.g. https://bruh.example.com`, "bruh build-number next"},
		{"URL with another scheme", join(next, target, []string{"--url", "ftp://bruh.example.com"}),
			`invalid --url "ftp://bruh.example.com": it must be an absolute http or https URL, e.g. https://bruh.example.com`, "bruh build-number next"},
		{"URL without a host", join(next, target, []string{"--url", "https://"}),
			`invalid --url "https://": it must be an absolute http or https URL, e.g. https://bruh.example.com`, "bruh build-number next"},
		{"URL with a query", join(next, target, []string{"--url", "https://bruh.example.com/?a=b"}),
			`invalid --url "https://bruh.example.com/?a=b": it must be the instance's root, without query or fragment`, "bruh build-number next"},
		{"unreadable CA file", join(next, target, []string{"--url", "https://x.example.com", "--ca-cert", filepath.Join(dir, "missing.pem")}),
			`invalid --ca-cert "` + filepath.Join(dir, "missing.pem") + `": `, "bruh build-number next"},
		{"CA file without a certificate", join(next, target, []string{"--url", "https://x.example.com", "--ca-cert", noCert}),
			`invalid --ca-cert "` + noCert + `": the file holds no PEM certificate`, "bruh build-number next"},
		{"bad output", join(next, target, []string{"--url", "http://x.example.com", "-o", "yaml"}),
			`invalid --output "yaml": use text or json`, "bruh build-number next"},
		{"zero timeout", join(next, target, []string{"--url", "http://x.example.com", "--timeout", "0s"}),
			`invalid --timeout 0s: it must be positive`, "bruh build-number next"},
		{"empty project", []string{"build-number", "next", "--url", "http://x.example.com", "--project", "", "--branch", "b"},
			`--project and --branch must not be empty`, "bruh build-number next"},
		{"missing branch", []string{"build-number", "next", "--url", "http://x.example.com", "--project", "p"},
			`required flag(s) "branch" not set`, "bruh build-number next"},
		{"missing project and branch", []string{"build-number", "current"},
			`required flag(s) "branch", "project" not set`, "bruh build-number current"},
		{"missing number", []string{"build-number", "set", "--project", "p", "--branch", "b"},
			`required flag(s) "number" not set`, "bruh build-number set"},
		{"number that isn't one", []string{"build-number", "set", "--project", "p", "--branch", "b", "--number", "x"},
			`invalid argument "x" for "--number" flag: strconv.ParseInt: parsing "x": invalid syntax`, "bruh build-number set"},
		{"unknown flag", []string{"build-number", "next", "--nope"}, `unknown flag: --nope`, "bruh build-number next"},
		{"unknown root flag", []string{"--nope"}, `unknown flag: --nope`, "bruh"},
		{"unknown command", []string{"nope"}, `unknown command "nope"`, "bruh"},
		{"unknown build-number command", []string{"build-number", "nope"}, `unknown command "nope"`, "bruh build-number"},
		{"extra argument", join(next, target, []string{"--url", "http://x.example.com", "extra"}),
			`unexpected argument "extra"`, "bruh build-number next"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := bruh(t, tt.args...)

			lines := strings.SplitN(stderr, "\n", 2)
			if code != ExitUsage || stdout != "" ||
				!strings.HasPrefix(lines[0], "bruh: "+tt.problem) || len(lines) != 2 || lines[1] != hint(tt.command) {
				t.Errorf("got code %d, stdout %q, stderr %q; want problem %q and hint for %q", code, stdout, stderr, tt.problem, tt.command)
			}
		})
	}
}

func TestEnvironmentVariablesStandInForFlags(t *testing.T) {
	srv, last := serve(t, 200, "application/json", `{"number":8}`)
	other, otherLast := serve(t, 200, "application/json", `{"number":9}`)
	target := []string{"build-number", "next", "--project", "p", "--branch", "b"}

	t.Setenv(envToken, testToken)
	t.Setenv(envURL, srv.URL)
	code, stdout, _ := runBruh(target...)
	if code != 0 || stdout != "8\n" || last.path == "" {
		t.Errorf("BRUH_URL: got code %d, stdout %q", code, stdout)
	}

	code, stdout, _ = runBruh(append(target, "--url", other.URL)...)
	if code != 0 || stdout != "9\n" || otherLast.path == "" {
		t.Errorf("--url beats BRUH_URL: got code %d, stdout %q", code, stdout)
	}
}

func TestInstanceURLMayHaveASubpathAndATrailingSlash(t *testing.T) {
	for _, suffix := range []string{"/bruh", "/bruh/", "/"} {
		srv, last := serve(t, 200, "application/json", `{"number":1}`)

		code, _, stderr := bruh(t, "build-number", "next", "--url", srv.URL+suffix, "--project", "p", "--branch", "b")

		want := "/api/v1/build-numbers/next"
		if suffix == "/bruh" || suffix == "/bruh/" {
			want = "/bruh" + want
		}
		if code != 0 || last.path != want {
			t.Errorf("%q: got code %d, stderr %q, path %q, want %q", suffix, code, stderr, last.path, want)
		}
	}
}

func TestCACertificateAddsToTheSystemPool(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"number":5}`)
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the handshake errors the test provokes
	srv.StartTLS()
	t.Cleanup(srv.Close)
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caFile, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	target := []string{"build-number", "next", "--url", srv.URL, "--project", "p", "--branch", "b"}

	t.Run("without the CA the certificate is rejected", func(t *testing.T) {
		code, stdout, stderr := bruh(t, target...)

		if code != ExitUsage || stdout != "" || !strings.HasPrefix(stderr, "bruh: "+srv.URL+" presented a certificate that isn't trusted: ") ||
			!strings.HasSuffix(stderr, "(--ca-cert adds a CA)\nRun 'bruh build-number next --help' for usage.\n") {
			t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})
	t.Run("--ca-cert", func(t *testing.T) {
		code, stdout, stderr := bruh(t, append(target, "--ca-cert", caFile)...)

		if code != 0 || stdout != "5\n" || stderr != "" {
			t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})
	t.Run("BRUH_CA_CERT", func(t *testing.T) {
		t.Setenv(envToken, testToken)
		t.Setenv(envCACert, caFile)
		code, stdout, stderr := runBruh(target...)

		if code != 0 || stdout != "5\n" || stderr != "" {
			t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})
}

func TestHelpDocumentsTheCommandsAndExitCodes(t *testing.T) {
	_, stdout, _ := bruh(t, "--help")
	for _, want := range []string{"build-number", "--url", "--ca-cert", "--timeout", "--output", "BRUH_URL", "unavailable"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("bruh --help lacks %q:\n%s", want, stdout)
		}
	}
	for _, command := range []string{"next", "current", "set"} {
		_, stdout, _ = bruh(t, "build-number", command, "--help")
		for _, want := range []string{"--project", "--branch", "Example"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("bruh build-number %s --help lacks %q:\n%s", command, want, stdout)
			}
		}
	}
	code, stdout, _ := bruh(t, "build-number")
	if code != 0 || !strings.Contains(stdout, "Available Commands") {
		t.Errorf("bruh build-number: got code %d, stdout %q", code, stdout)
	}
}

func TestExitCodeOfAnUntypedErrorIsOne(t *testing.T) {
	if got := ExitCode(io.EOF); got != ExitRefused {
		t.Errorf("got %d", got)
	}
}
