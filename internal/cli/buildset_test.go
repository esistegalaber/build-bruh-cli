package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	resolvedSet = `{"name":"staging","builds":{
		"ui":{"id":8,"project":"ui","branch":"main","buildNumber":3},
		"backend":{"id":5,"project":"backend","branch":"main","buildNumber":17,"labels":[{"key":"qa","value":"passed"}]}}}`
	stagingTemplate = `{"id":1,"name":"staging","buildTemplates":[
		{"project":"ui","branch":"main"},{"project":"backend","branch":"main"},{"project":"docs","branch":"main"}]}`
)

// buildSetAPI answers the three build-set calls and records every request by its "METHOD path".
type buildSetAPI struct {
	srv      *httptest.Server
	requests []string
	bodies   map[string]string
}

func serveBuildSets(t *testing.T, resolve, template string) *buildSetAPI {
	t.Helper()
	api := &buildSetAPI{bodies: map[string]string{}}
	api.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last := &recorded{}
		last.record(r)
		key := r.Method + " " + r.URL.Path
		api.requests = append(api.requests, key)
		api.bodies[key] = last.body
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/build-sets/of/"):
			if strings.HasSuffix(r.URL.Path, "/nope") {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"message":"No build set named nope","description":"Not found"}`))
				return
			}
			_, _ = w.Write([]byte(resolve))
		case r.URL.Path == "/api/v1/build-sets/verify":
			_, _ = w.Write([]byte(resolve))
		default:
			_, _ = w.Write([]byte(template))
		}
	}))
	t.Cleanup(api.srv.Close)
	return api
}

func TestResolvePrintsOneSortedLinePerBuild(t *testing.T) {
	api := serveBuildSets(t, resolvedSet, `{"buildTemplates":[{"project":"ui","branch":"main"},{"project":"backend","branch":"main"}]}`)

	code, stdout, stderr := bruh(t, "build-set", "resolve", "--url", api.srv.URL, "--name", "staging")

	want := "backend\tmain\t17\t5\nui\tmain\t3\t8\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}
	if got := strings.Join(api.requests, ","); got != "GET /api/v1/build-sets/of/staging,GET /api/v1/build-sets/staging" {
		t.Errorf("requests: %s", got)
	}
}

func TestResolveAsJSONIsAnArraySortedByProject(t *testing.T) {
	api := serveBuildSets(t, resolvedSet, `{"buildTemplates":[]}`)

	code, stdout, stderr := bruh(t, "build-set", "resolve", "-o", "json", "--url", api.srv.URL, "--name", "staging")

	if code != 0 || stderr != "" {
		t.Fatalf("got code %d, stderr %q", code, stderr)
	}
	var builds []struct {
		Project     string
		BuildNumber int64
		Labels      []struct{ Key, Value string }
	}
	if err := json.Unmarshal([]byte(stdout), &builds); err != nil || len(builds) != 2 ||
		builds[0].Project != "backend" || builds[1].Project != "ui" || builds[0].Labels[0].Key != "qa" {
		t.Errorf("stdout %q (%v)", stdout, err)
	}
	if !strings.HasPrefix(stdout, "[\n  {\n") {
		t.Errorf("not indented: %q", stdout)
	}
}

func TestResolveWithoutBuildsPrintsNothingOrAnEmptyArray(t *testing.T) {
	api := serveBuildSets(t, `{"name":"empty"}`, `{"name":"empty"}`)

	code, stdout, stderr := bruh(t, "build-set", "resolve", "--url", api.srv.URL, "--name", "empty")
	if code != 0 || stdout != "" || stderr != "" {
		t.Errorf("text: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = bruh(t, "build-set", "resolve", "-o", "json", "--url", api.srv.URL, "--name", "empty")
	if code != 0 || stdout != "[]\n" || stderr != "" {
		t.Errorf("json: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestResolveOfAnUnknownBuildSetIsRefused(t *testing.T) {
	api := serveBuildSets(t, resolvedSet, stagingTemplate)

	code, stdout, stderr := bruh(t, "build-set", "resolve", "--url", api.srv.URL, "--name", "nope")

	if want := "bruh: No build set named nope (Not found)\n"; code != ExitRefused || stdout != "" || stderr != want {
		t.Errorf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}
}

func TestResolveEscapesTheName(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	bruh(t, "build-set", "resolve", "--url", srv.URL, "--name", "a b/c")

	if got := strings.Join(paths, ","); got != "/api/v1/build-sets/of/a%20b%2Fc,/api/v1/build-sets/a%20b%2Fc" {
		t.Errorf("called %s", got)
	}
}

func TestMissingProjectsAreWarnedAbout(t *testing.T) {
	api := serveBuildSets(t, resolvedSet, stagingTemplate)

	code, stdout, stderr := bruh(t, "build-set", "resolve", "--url", api.srv.URL, "--name", "staging")

	wantErr := "bruh: warning: no build matches the template for project docs\n"
	if code != 0 || stdout != "backend\tmain\t17\t5\nui\tmain\t3\t8\n" || stderr != wantErr {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestRequireAllMakesMissingProjectsAnError(t *testing.T) {
	template := `{"buildTemplates":[{"project":"zeta","branch":"main"},{"project":"docs","branch":"main"},{"project":"ui","branch":"main"}]}`
	api := serveBuildSets(t, resolvedSet, template)

	code, stdout, stderr := bruh(t, "build-set", "resolve", "--url", api.srv.URL, "--name", "staging", "--require-all")

	want := "bruh: no build matches the template for project docs\n" +
		"bruh: no build matches the template for project zeta\n"
	if code != ExitRefused || stdout != "" || stderr != want {
		t.Errorf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}
}

func TestRequireAllSucceedsWhenEveryTemplateMatches(t *testing.T) {
	api := serveBuildSets(t, resolvedSet, `{"buildTemplates":[{"project":"ui","branch":"main"},{"project":"backend","branch":"main"}]}`)

	code, stdout, stderr := bruh(t, "build-set", "resolve", "--url", api.srv.URL, "--name", "staging", "--require-all")

	if code != 0 || stdout == "" || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestVerifySendsTheTemplatesAndPrintsTheBuilds(t *testing.T) {
	api := serveBuildSets(t, resolvedSet, "")

	code, stdout, stderr := bruh(t, "build-set", "verify", "--url", api.srv.URL,
		"--template", "project=backend,branch=feature/x,build-number=17,data.qa=passed,data.url=https://x?a=b",
		"--template", "project=ui,branch=main")

	if code != 0 || stdout != "backend\tmain\t17\t5\nui\tmain\t3\t8\n" || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	want := `[{"branch":"feature/x","buildNumber":17,"data":{"qa":"passed","url":"https://x?a=b"},"project":"backend"},` +
		`{"branch":"main","project":"ui"}]`
	var gotJSON, wantJSON any
	_ = json.Unmarshal([]byte(api.bodies["POST /api/v1/build-sets/verify"]), &gotJSON)
	_ = json.Unmarshal([]byte(want), &wantJSON)
	gotBytes, _ := json.Marshal(gotJSON)
	wantBytes, _ := json.Marshal(wantJSON)
	if string(gotBytes) != string(wantBytes) {
		t.Errorf("sent %s, want %s", gotBytes, wantBytes)
	}
	if len(api.requests) != 1 {
		t.Errorf("requests: %v", api.requests)
	}
}

// TC8: a template's data.<key>=<value> field is the data the selected build must contain.
func TestVerifyTakesDataFieldsInATemplate(t *testing.T) {
	t.Run("data.<key>=<value> is sent as data", func(t *testing.T) {
		api := serveBuildSets(t, resolvedSet, "")

		code, stdout, stderr := bruh(t, "build-set", "verify", "--url", api.srv.URL,
			"--template", "project=backend,branch=main,data.qa=passed")

		if code != 0 || stdout == "" || stderr != "" {
			t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
		}
		if body, want := api.bodies["POST /api/v1/build-sets/verify"], `[{"project":"backend","branch":"main","data":{"qa":"passed"}}]`; !jsonEqual(t, body, want) {
			t.Errorf("sent %s, want %s", body, want)
		}
	})
	for _, tt := range []struct {
		name, template string
		notUnknown     bool // the message is about the data key, not about an unknown field
	}{
		{"a repeated data key", "project=backend,branch=main,data.qa=passed,data.qa=failed", true},
		{"a label. field, which is no longer known", "project=backend,branch=main,label.qa=x", false},
	} {
		t.Run(tt.name+" exits 2", func(t *testing.T) {
			api := serveBuildSets(t, resolvedSet, "")

			code, stdout, stderr := bruh(t, "build-set", "verify", "--url", api.srv.URL, "--template", tt.template)

			lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
			if code != ExitUsage || stdout != "" || !strings.HasPrefix(lines[0], "bruh: ") || len(lines) > 2 ||
				(tt.notUnknown && strings.Contains(stderr, "unknown field")) {
				t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if len(api.requests) != 0 {
				t.Errorf("requests were sent: %v", api.requests)
			}
		})
	}
}

func TestVerifyWarnsAboutMissingProjectsAndRequireAllFails(t *testing.T) {
	api := serveBuildSets(t, `{"name":"verification-result","builds":{"ui":{"id":8,"project":"ui","branch":"main","buildNumber":3}}}`, "")
	args := []string{"build-set", "verify", "--url", api.srv.URL, "--template", "project=ui,branch=main", "--template", "project=docs,branch=main"}

	code, stdout, stderr := bruh(t, args...)
	if want := "bruh: warning: no build matches the template for project docs\n"; code != 0 || stdout != "ui\tmain\t3\t8\n" || stderr != want {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = bruh(t, append(args, "--require-all")...)
	if want := "bruh: no build matches the template for project docs\n"; code != ExitRefused || stdout != "" || stderr != want {
		t.Errorf("--require-all: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestVerifyReadsTemplatesFromAFileOrStdin(t *testing.T) {
	api := serveBuildSets(t, resolvedSet, "")
	file := filepath.Join(t.TempDir(), "templates.json")
	content := `[{"project":"backend","branch":"main","data":{"note":"a,b","tests":{"passed":120}}},{"project":"ui","branch":"main"}]`
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := bruh(t, "build-set", "verify", "--url", api.srv.URL, "--file", file)
	if code != 0 || stdout == "" || stderr != "" || !strings.Contains(api.bodies["POST /api/v1/build-sets/verify"], `"a,b"`) {
		t.Errorf("file: got code %d, stdout %q, stderr %q, sent %q", code, stdout, stderr, api.bodies["POST /api/v1/build-sets/verify"])
	}

	t.Setenv(envURL, "")
	t.Setenv(envToken, testToken)
	var out, errOut strings.Builder
	root := NewRootCommand()
	root.SetArgs([]string{"build-set", "verify", "--url", api.srv.URL, "--file", "-"})
	root.SetIn(strings.NewReader(content))
	root.SetOut(&out)
	root.SetErr(&errOut)
	if err := root.Execute(); err != nil || out.String() == "" || errOut.String() != "" {
		t.Errorf("stdin: err %v, stdout %q, stderr %q", err, out.String(), errOut.String())
	}
}

func TestVerifyAnswersRefusedAndUnavailable(t *testing.T) {
	for status, want := range map[int]int{400: ExitRefused, 502: ExitUnavailable} {
		srv, _ := serve(t, status, "application/json", `{"message":"no"}`)
		code, stdout, _ := bruh(t, "build-set", "verify", "--url", srv.URL, "--template", "project=p,branch=b")
		if code != want || stdout != "" {
			t.Errorf("status %d: got code %d, stdout %q", status, code, stdout)
		}
	}
}

func TestBuildSetUsageErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "t.json")
	_ = os.WriteFile(file, []byte(`[{"project":"p","branch":"b"}]`), 0o600)
	empty := filepath.Join(t.TempDir(), "empty.json")
	_ = os.WriteFile(empty, []byte(`[]`), 0o600)
	noProject := filepath.Join(t.TempDir(), "np.json")
	_ = os.WriteFile(noProject, []byte(`[{"branch":"b"}]`), 0o600)
	notJSON := filepath.Join(t.TempDir(), "nj.json")
	_ = os.WriteFile(notJSON, []byte(`{"project":"p"}`), 0o600)
	twice := filepath.Join(t.TempDir(), "twice.json")
	_ = os.WriteFile(twice, []byte(`[{"project":"p","branch":"a"},{"project":"p","branch":"b"}]`), 0o600)
	unknownField := filepath.Join(t.TempDir(), "uf.json")
	_ = os.WriteFile(unknownField, []byte(`[{"project":"p","branch":"b","nope":1}]`), 0o600)

	tests := []struct {
		name string
		args []string
		want string // in stderr
	}{
		{"resolve without a name", []string{"resolve"}, `required flag(s) "name" not set`},
		{"resolve with an empty name", []string{"resolve", "--name", ""}, "--name must not be empty"},
		{"resolve with an argument", []string{"resolve", "--name", "x", "staging"}, `unexpected argument "staging"`},
		{"verify without input", []string{"verify"}, "give at least one --template, or a --file"},
		{"template and file", []string{"verify", "--template", "project=p,branch=b", "--file", file}, "it can't be combined with them"},
		{"missing project", []string{"verify", "--template", "branch=b"}, "project is required"},
		{"missing branch", []string{"verify", "--template", "project=p"}, "branch is required"},
		{"empty project", []string{"verify", "--template", "project=,branch=b"}, "project is required"},
		{"unknown key", []string{"verify", "--template", "project=p,branch=b,color=red"}, `unknown field "color"`},
		{"field without a value", []string{"verify", "--template", "project=p,branch"}, `"branch" is not key=value`},
		{"empty field", []string{"verify", "--template", "project=p,branch=b,"}, "empty field"},
		{"a comma in a value", []string{"verify", "--template", "project=p,branch=a,b"}, `"b" is not key=value`},
		{"empty key", []string{"verify", "--template", "project=p,branch=b,=x"}, "has no key"},
		{"empty data key", []string{"verify", "--template", "project=p,branch=b,data.=x"}, "data"},
		{"duplicate data key", []string{"verify", "--template", "project=p,branch=b,data.qa=1,data.qa=2"}, "qa"},
		{"label field", []string{"verify", "--template", "project=p,branch=b,label.qa=1"}, "label.qa"},
		{"duplicate project", []string{"verify", "--template", "project=p,project=q,branch=b"}, `duplicate field "project"`},
		{"two templates for a project", []string{"verify", "--template", "project=p,branch=a", "--template", "project=p,branch=b"},
			"more than one template for project p"},
		{"file with two templates for a project", []string{"verify", "--file", twice}, "more than one template for project p"},
		{"build number not a number", []string{"verify", "--template", "project=p,branch=b,build-number=x"}, "not a positive number"},
		{"build number zero", []string{"verify", "--template", "project=p,branch=b,build-number=0"}, "not a positive number"},
		{"file missing", []string{"verify", "--file", filepath.Join(t.TempDir(), "gone.json")}, "--file"},
		{"file empty list", []string{"verify", "--file", empty}, "holds no templates"},
		{"file without a project", []string{"verify", "--file", noProject}, "template 1 needs a project and a branch"},
		{"file not a list", []string{"verify", "--file", notJSON}, "invalid JSON in --file"},
		{"file with an unknown field", []string{"verify", "--file", unknownField}, "invalid JSON in --file"},
		{"empty file path", []string{"verify", "--file", ""}, "--file must not be empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, last := serve(t, 200, "application/json", `{}`)

			code, stdout, stderr := bruh(t, append([]string{"build-set"}, append(tt.args, "--url", srv.URL)...)...)

			if code != ExitUsage || stdout != "" || !strings.Contains(stderr, tt.want) || !strings.HasPrefix(stderr, "bruh: ") ||
				(strings.HasPrefix(tt.name, "empty data") || strings.HasPrefix(tt.name, "duplicate data")) && strings.Contains(stderr, "unknown field") ||
				!strings.Contains(stderr, "Run 'bruh build-set ") {
				t.Errorf("got code %d, stdout %q, stderr %q; want it to contain %q", code, stdout, stderr, tt.want)
			}
			if last.method != "" {
				t.Errorf("a request was sent: %s %s", last.method, last.path)
			}
		})
	}
}

func TestBuildSetNeedsAnInstanceURL(t *testing.T) {
	code, _, stderr := bruh(t, "build-set", "resolve", "--name", "x")

	if code != ExitUsage || !strings.Contains(stderr, "no instance URL") {
		t.Errorf("got code %d, stderr %q", code, stderr)
	}
}

func TestBuildSetUnreachableAndUnparsable(t *testing.T) {
	srv, _ := serve(t, 200, "application/json", `{}`)
	srv.Close()
	code, _, stderr := bruh(t, "build-set", "resolve", "--url", srv.URL, "--name", "x")
	if code != ExitUnavailable || !strings.HasPrefix(stderr, "bruh: cannot reach ") {
		t.Errorf("unreachable: got code %d, stderr %q", code, stderr)
	}

	srv, _ = serve(t, 200, "text/html", "<html>login</html>")
	code, _, stderr = bruh(t, "build-set", "resolve", "--url", srv.URL, "--name", "x")
	if want := "bruh: unexpected response from " + srv.URL + ": 200 OK, not JSON\n"; code != ExitRefused || stderr != want {
		t.Errorf("resolve, not JSON: got code %d, stderr %q", code, stderr)
	}
	code, _, stderr = bruh(t, "build-set", "verify", "--url", srv.URL, "--template", "project=p,branch=b")
	if want := "bruh: unexpected response from " + srv.URL + ": 200 OK, not JSON\n"; code != ExitRefused || stderr != want {
		t.Errorf("verify, not JSON: got code %d, stderr %q", code, stderr)
	}
}

func TestResolveRefusesATemplateThatIsNotJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/of/") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(resolvedSet))
			return
		}
		_, _ = w.Write([]byte("<html>"))
	}))
	t.Cleanup(srv.Close)

	code, stdout, stderr := bruh(t, "build-set", "resolve", "--url", srv.URL, "--name", "x")

	if code != ExitRefused || stdout != "" || !strings.Contains(stderr, "not JSON") {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestBuildSetHelpDocumentsOutputAndRequireAll(t *testing.T) {
	for _, command := range []string{"resolve", "verify"} {
		code, stdout, _ := bruh(t, "build-set", command, "--help")
		if code != 0 || !strings.Contains(stdout, "--require-all") || !strings.Contains(stdout, "sorted by project") {
			t.Errorf("%s: got code %d, help %q", command, code, stdout)
		}
	}
	code, stdout, _ := bruh(t, "build-set")
	if code != 0 || !strings.Contains(stdout, "resolve") || !strings.Contains(stdout, "verify") {
		t.Errorf("group help: got code %d, %q", code, stdout)
	}
	if code, _, stderr := bruh(t, "build-set", "nope"); code != ExitUsage || !strings.Contains(stderr, `unknown command "nope"`) {
		t.Errorf("unknown command: got code %d, %q", code, stderr)
	}
}
