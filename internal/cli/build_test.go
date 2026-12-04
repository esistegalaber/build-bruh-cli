package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// call is a request a routed server got.
type call struct{ method, path, body string }

// route starts a server whose handler answers each request, and records them all.
func route(t *testing.T, handler func(c call) (status int, body string)) (srv *httptest.Server, calls func() []call) {
	t.Helper()
	var mu sync.Mutex
	var got []call
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		c := call{r.Method, r.URL.Path, string(body)}
		mu.Lock()
		got = append(got, c)
		mu.Unlock()
		status, answer := handler(c)
		if strings.HasPrefix(answer, "<") {
			w.Header().Set("Content-Type", "text/html")
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []call {
		mu.Lock()
		defer mu.Unlock()
		return append([]call(nil), got...)
	}
}

// sentJSON is the body of a call as a generic value.
func sentJSON(t *testing.T, c call) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(c.body), &v); err != nil {
		t.Fatalf("sent %q: %s", c.body, err)
	}
	return v
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const registered = `{"id":42,"project":"backend","branch":"main","buildNumber":17,"labels":[{"id":1,"key":"git-sha","value":"abc"}]}`

func TestRegisterSendsTheBuildAndPrintsTheID(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, registered })

	code, stdout, stderr := bruh(t, "build", "register", "--url", srv.URL, "--project", "backend", "--branch", "main",
		"--build-number", "17", "--label", "git-sha=abc", "--label", "url=http://x/?a=b", "--label", "empty=")

	if code != 0 || stdout != "42\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	c := calls()
	if len(c) != 1 || c[0].method != "POST" || c[0].path != "/api/v1/builds/create" {
		t.Fatalf("calls: %v", c)
	}
	want := `{"project":"backend","branch":"main","buildNumber":17,"labels":[` +
		`{"key":"git-sha","value":"abc"},{"key":"url","value":"http://x/?a=b"},{"key":"empty","value":""}]}`
	if !jsonEqual(t, c[0].body, want) {
		t.Errorf("sent %s, want %s", c[0].body, want)
	}
}

func jsonEqual(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal([]byte(a), &x); err != nil {
		t.Fatalf("%q: %s", a, err)
	}
	if err := json.Unmarshal([]byte(b), &y); err != nil {
		t.Fatalf("%q: %s", b, err)
	}
	return reflect.DeepEqual(x, y)
}

func TestRegisterSendsDuplicateLabelKeys(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, registered })

	code, _, stderr := bruh(t, "build", "register", "--url", srv.URL, "--project", "p", "--branch", "b",
		"--build-number", "1", "--label", "tag=a", "--label", "tag=b")

	want := `{"project":"p","branch":"b","buildNumber":1,"labels":[{"key":"tag","value":"a"},{"key":"tag","value":"b"}]}`
	if code != 0 || len(calls()) != 1 || !jsonEqual(t, calls()[0].body, want) {
		t.Errorf("got code %d, stderr %q, calls %v", code, stderr, calls())
	}
}

func TestRegisterWithoutLabelsSendsNone(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, registered })

	code, _, _ := bruh(t, "build", "register", "--url", srv.URL, "--project", "p", "--branch", "b", "--build-number", "0")

	if want := `{"project":"p","branch":"b","buildNumber":0}`; code != 0 || !jsonEqual(t, calls()[0].body, want) {
		t.Errorf("got code %d, calls %v", code, calls())
	}
}

func TestRegisterPrintsTheBuildWithJSONOutput(t *testing.T) {
	srv, _ := route(t, func(call) (int, string) { return 200, registered })

	code, stdout, stderr := bruh(t, "build", "register", "-o", "json", "--url", srv.URL, "--project", "backend", "--branch", "main",
		"--build-number", "17")

	want := "{\n  \"id\": 42,\n  \"project\": \"backend\",\n  \"branch\": \"main\",\n  \"buildNumber\": 17,\n" +
		"  \"labels\": [\n    {\n      \"id\": 1,\n      \"key\": \"git-sha\",\n      \"value\": \"abc\"\n    }\n  ]\n}\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestRegisterFromAFileAndFromStandardInput(t *testing.T) {
	content := `{"project":"backend","branch":"main","buildNumber":17,"labels":[{"key":"qa","value":"passed"}]}`
	srv, calls := route(t, func(call) (int, string) { return 200, registered })

	t.Run("file", func(t *testing.T) {
		code, stdout, stderr := bruh(t, "build", "register", "--url", srv.URL, "--file", writeFile(t, content))

		if code != 0 || stdout != "42\n" || stderr != "" {
			t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
		}
		if c := calls(); !jsonEqual(t, c[len(c)-1].body, content) {
			t.Errorf("sent %s", c[len(c)-1].body)
		}
	})
	t.Run("standard input", func(t *testing.T) {
		root := NewRootCommand()
		var out strings.Builder
		root.SetIn(strings.NewReader(content))
		root.SetOut(&out)
		root.SetArgs([]string{"build", "register", "--url", srv.URL, "--file", "-"})
		t.Setenv(envURL, "")
		t.Setenv(envToken, testToken)

		err := root.Execute()

		if err != nil || out.String() != "42\n" {
			t.Fatalf("got error %v, stdout %q", err, out.String())
		}
		if c := calls(); !jsonEqual(t, c[len(c)-1].body, content) {
			t.Errorf("sent %s", c[len(c)-1].body)
		}
	})
}

func TestBuildUsageErrors(t *testing.T) {
	file := writeFile(t, `{"project":"p","branch":"b","buildNumber":1}`)
	badFile := writeFile(t, `{"project":`)
	unknownField := writeFile(t, `{"project":"p","branch":"b","buildNumber":1,"build_number":2}`)
	twoValues := writeFile(t, `{} {}`)
	notLabels := writeFile(t, `{"qa":1}`)
	emptyLabels := writeFile(t, `{}`)
	missing := filepath.Join(t.TempDir(), "missing.json")
	u := []string{"--url", "http://x.example.com"}
	join := func(parts ...[]string) []string {
		var all []string
		for _, p := range parts {
			all = append(all, p...)
		}
		return all
	}
	target := []string{"--project", "p", "--branch", "b", "--build-number", "3"}

	tests := []struct {
		name    string
		args    []string
		problem string
	}{
		{"register: nothing given", join([]string{"build", "register"}, u), "--project, --branch, --build-number required (or --file)"},
		{"register: no build number", join([]string{"build", "register"}, u, []string{"--project", "p", "--branch", "b"}),
			"--build-number required (or --file)"},
		{"register: empty project", join([]string{"build", "register"}, u, []string{"--project", "", "--branch", "b", "--build-number", "1"}),
			"--project and --branch must not be empty"},
		{"register: label without =", join([]string{"build", "register"}, u, target, []string{"--label", "qa"}),
			`invalid --label "qa": use key=value`},
		{"register: label with an empty key", join([]string{"build", "register"}, u, target, []string{"--label", "=passed"}),
			`invalid --label "=passed": the key must not be empty`},
		{"register: build number that isn't one", join([]string{"build", "register"}, u, []string{"--build-number", "x"}),
			`invalid argument "x" for "--build-number" flag`},
		{"register: file and flags", join([]string{"build", "register"}, u, target, []string{"--file", file}),
			"--file replaces --project, --branch, --build-number, it can't be combined with them"},
		{"register: file and label", join([]string{"build", "register"}, u, []string{"--file", file, "--label", "a=b"}),
			"--file replaces --label, it can't be combined with them"},
		{"register: missing file", join([]string{"build", "register"}, u, []string{"--file", missing}), `cannot read --file "` + missing + `": `},
		{"register: file that isn't JSON", join([]string{"build", "register"}, u, []string{"--file", badFile}),
			`invalid JSON in --file "` + badFile + `": `},
		{"register: file with an unknown field", join([]string{"build", "register"}, u, []string{"--file", unknownField}),
			`invalid JSON in --file "` + unknownField + `": json: unknown field "build_number"`},
		{"register: file with two values", join([]string{"build", "register"}, u, []string{"--file", twoValues}),
			`invalid JSON in --file "` + twoValues + `": more than one value`},
		{"label: no build chosen", join([]string{"build", "label"}, u, []string{"--label", "a=b"}),
			"choose the build: --id, or --project, --branch and --build-number"},
		{"label: id and project", join([]string{"build", "label"}, u, []string{"--id", "4", "--project", "p", "--label", "a=b"}),
			"choose the build by --id or by --project, --branch and --build-number, not both"},
		{"label: id and build number", join([]string{"build", "label"}, u, []string{"--id", "4", "--build-number", "1", "--label", "a=b"}),
			"choose the build by --id or by --project, --branch and --build-number, not both"},
		{"label: project only", join([]string{"build", "label"}, u, []string{"--project", "p", "--label", "a=b"}),
			"--branch, --build-number required to choose the build (or --id)"},
		{"label: empty branch", join([]string{"build", "label"}, u, []string{"--project", "p", "--branch", "", "--build-number", "1", "--label", "a=b"}),
			"--project and --branch must not be empty"},
		{"label: no labels", join([]string{"build", "label"}, u, []string{"--id", "4"}), "no labels to add: pass --label key=value or --file"},
		{"label: duplicate key", join([]string{"build", "label"}, u, []string{"--id", "4", "--label", "a=1", "--label", "a=2"}),
			`--label "a" is given more than once: the API takes one value per key`},
		{"label: empty key", join([]string{"build", "label"}, u, []string{"--id", "4", "--label", "=1"}),
			`invalid --label "=1": the key must not be empty`},
		{"label: file and label", join([]string{"build", "label"}, u, []string{"--id", "4", "--file", file, "--label", "a=b"}),
			"--file replaces --label, it can't be combined with them"},
		{"label: file with a value that isn't a string", join([]string{"build", "label"}, u, []string{"--id", "4", "--file", notLabels}),
			`invalid JSON in --file "` + notLabels + `": `},
		{"label: file without labels", join([]string{"build", "label"}, u, []string{"--id", "4", "--file", emptyLabels}),
			"no labels to add: pass --label key=value or --file"},
		{"label: id that isn't one", join([]string{"build", "label"}, u, []string{"--id", "x"}), `invalid argument "x" for "--id" flag`},
		{"search: duplicate label key", join([]string{"build", "search"}, u, []string{"--label", "a=1", "--label", "a=2"}),
			`--label "a" is given more than once: the API takes one value per key`},
		{"search: label without =", join([]string{"build", "search"}, u, []string{"--label", "a"}), `invalid --label "a": use key=value`},
		{"search: all and limit", join([]string{"build", "search"}, u, []string{"--all", "--limit", "5"}), "--all and --limit can't be combined"},
		{"search: limit 0", join([]string{"build", "search"}, u, []string{"--limit", "0"}), "invalid --limit 0: it must be at least 1"},
		{"search: bad order", join([]string{"build", "search"}, u, []string{"--order", "up"}), `invalid --order "up": use asc or desc`},
		{"search: file and flags", join([]string{"build", "search"}, u, []string{"--file", file, "--project", "p", "--limit", "3", "--all"}),
			"--file replaces --project, --limit, --all, it can't be combined with them"},
		{"search: file that isn't JSON", join([]string{"build", "search"}, u, []string{"--file", badFile}),
			`invalid JSON in --file "` + badFile + `": `},
		{"build: unknown command", []string{"build", "nope"}, `unknown command "nope"`},
		{"search: extra argument", join([]string{"build", "search"}, u, []string{"extra"}), `unexpected argument "extra"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := bruh(t, tt.args...)

			lines := strings.SplitN(stderr, "\n", 2)
			if code != ExitUsage || stdout != "" || !strings.HasPrefix(lines[0], "bruh: "+tt.problem) ||
				len(lines) != 2 || !strings.HasPrefix(lines[1], "Run 'bruh build") || !strings.HasSuffix(lines[1], " --help' for usage.\n") {
				t.Errorf("got code %d, stdout %q, stderr %q; want problem %q", code, stdout, stderr, tt.problem)
			}
		})
	}
}

func TestBuildCommandsExitCodes(t *testing.T) {
	commands := map[string][]string{
		"register": {"build", "register", "--project", "p", "--branch", "b", "--build-number", "1"},
		"label":    {"build", "label", "--id", "4", "--label", "a=b"},
		"search":   {"build", "search"},
	}
	tests := []struct {
		name   string
		status int
		body   string
		code   int
		stderr string
	}{
		{"refused with message and description", 400, `{"message":"build exists","description":"Invalid request"}`,
			ExitRefused, "bruh: build exists (Invalid request)\n"},
		{"refused without a JSON body", 404, `<h1>Not Found</h1>`, ExitRefused, "bruh: %s answered 404 Not Found\n"},
		{"unavailable on a 502", 502, `<h1>Bad Gateway</h1>`, ExitUnavailable, "bruh: %s answered 502 Bad Gateway\n"},
		{"unparseable", 200, `<html>login</html>`, ExitRefused, "bruh: unexpected response from %s: "},
	}
	for name, args := range commands {
		for _, tt := range tests {
			t.Run(name+": "+tt.name, func(t *testing.T) {
				srv, _ := route(t, func(call) (int, string) { return tt.status, tt.body })

				code, stdout, stderr := bruh(t, append(args, "--url", srv.URL)...)

				want := strings.Replace(tt.stderr, "%s", srv.URL, 1)
				if code != tt.code || stdout != "" || !strings.HasPrefix(stderr, want) || strings.Count(stderr, "\n") != 1 {
					t.Errorf("got code %d, stdout %q, stderr %q; want code %d, stderr %q", code, stdout, stderr, tt.code, want)
				}
			})
		}
		t.Run(name+": unreachable", func(t *testing.T) {
			srv, _ := route(t, func(call) (int, string) { return 200, `{}` })
			srv.Close()

			code, stdout, stderr := bruh(t, append(args, "--url", srv.URL)...)

			if code != ExitUnavailable || stdout != "" || !strings.HasPrefix(stderr, "bruh: cannot reach "+srv.URL+": ") {
				t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}

func TestRegisterOfAResponseWithoutAnID(t *testing.T) {
	srv, _ := route(t, func(call) (int, string) { return 200, `{"project":"p","branch":"b","buildNumber":1}` })

	code, stdout, stderr := bruh(t, "build", "register", "--url", srv.URL, "--project", "p", "--branch", "b", "--build-number", "1")

	if want := "bruh: unexpected response from " + srv.URL + ": no build id in it\n"; code != ExitRefused || stdout != "" || stderr != want {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestLabelByIDSendsTheLabelsAsAMap(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, registered })

	code, stdout, stderr := bruh(t, "build", "label", "--url", srv.URL, "--id", "42", "--label", "qa=passed", "--label", "n=a=b")

	if code != 0 || stdout != "42\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	c := calls()
	if len(c) != 1 || c[0].method != "POST" || c[0].path != "/api/v1/builds/add-labels/42" || !jsonEqual(t, c[0].body, `{"qa":"passed","n":"a=b"}`) {
		t.Errorf("calls: %v", c)
	}
}

func TestLabelByProjectBranchAndNumberLooksTheBuildUp(t *testing.T) {
	srv, calls := route(t, func(c call) (int, string) {
		if c.path == "/api/v1/builds/search" {
			// the API's exclusive bounds also let the neighbours through in a bad server; bruh picks the exact one
			return 200, `{"data":[{"id":41,"project":"backend","branch":"main","buildNumber":16},` + registered + `],"hasNext":false}`
		}
		return 200, `{"id":42,"project":"backend","branch":"main","buildNumber":17,"labels":[{"key":"qa","value":"passed"}]}`
	})

	code, stdout, stderr := bruh(t, "build", "label", "-o", "json", "--url", srv.URL, "--project", "backend", "--branch", "main",
		"--build-number", "17", "--label", "qa=passed")

	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "{\n  \"id\": 42,") || !strings.Contains(stdout, `"value": "passed"`) {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	c := calls()
	if len(c) != 2 || c[0].path != "/api/v1/builds/search" || c[1].path != "/api/v1/builds/add-labels/42" {
		t.Fatalf("calls: %v", c)
	}
	want := `{"project":"backend","branch":"main","minBuildNumber":16,"maxBuildNumber":18}`
	if !jsonEqual(t, c[0].body, want) {
		t.Errorf("searched %s, want %s", c[0].body, want)
	}
}

func TestLabelWithoutAMatchingBuildExitsWithOne(t *testing.T) {
	for name, answer := range map[string]string{
		"no builds":       `{"data":[],"hasNext":false}`,
		"another number":  `{"data":[{"id":9,"project":"backend","branch":"main","buildNumber":18}]}`,
		"another project": `{"data":[{"id":9,"project":"backend-2","branch":"main","buildNumber":17}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv, calls := route(t, func(call) (int, string) { return 200, answer })

			code, stdout, stderr := bruh(t, "build", "label", "--url", srv.URL, "--project", "backend", "--branch", "main",
				"--build-number", "17", "--label", "qa=passed")

			want := "bruh: no build 17 of project \"backend\", branch \"main\"\n"
			if code != ExitRefused || stdout != "" || stderr != want || len(calls()) != 1 {
				t.Errorf("got code %d, stdout %q, stderr %q, %d calls", code, stdout, stderr, len(calls()))
			}
		})
	}
}

func TestLabelFromAFile(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, registered })
	labels := writeFile(t, `{"qa":"passed","docker-image":"backend:42"}`)

	code, stdout, _ := bruh(t, "build", "label", "--url", srv.URL, "--id", "42", "--file", labels)

	if c := calls(); code != 0 || stdout != "42\n" || len(c) != 1 || !jsonEqual(t, c[0].body, `{"qa":"passed","docker-image":"backend:42"}`) {
		t.Errorf("got code %d, stdout %q, calls %v", code, stdout, c)
	}
}

func TestSearchDefaults(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, `{"data":[],"hasNext":false}` })

	code, stdout, stderr := bruh(t, "build", "search", "--url", srv.URL)

	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	c := calls()
	want := `{"pageSize":10,"sortAttribute":"buildNumber","sortDirection":"DESC"}`
	if len(c) != 1 || c[0].method != "POST" || c[0].path != "/api/v1/builds/search" || !jsonEqual(t, c[0].body, want) {
		t.Errorf("calls: %v, want body %s", c, want)
	}
}

func TestSearchTurnsTheFlagsIntoTheAPIsCriteria(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, `{"data":[],"hasNext":false}` })

	code, _, stderr := bruh(t, "build", "search", "--url", srv.URL, "--project", "backend", "--branch", "main",
		"--label", "qa=passed", "--label", "env=x=y", "--from", "10", "--to", "20", "--sort", "id", "--order", "ASC", "--limit", "3")

	want := `{"project":"backend","branch":"main","labels":{"qa":"passed","env":"x=y"},` +
		`"minBuildNumber":9,"maxBuildNumber":21,"sortAttribute":"id","sortDirection":"ASC","pageSize":3}`
	if c := calls(); code != 0 || len(c) != 1 || !jsonEqual(t, c[0].body, want) {
		t.Errorf("got code %d, stderr %q, calls %v, want body %s", code, stderr, c, want)
	}
}

func TestSearchAcceptsZeroAsABound(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, `{"data":[]}` })

	code, _, _ := bruh(t, "build", "search", "--url", srv.URL, "--from", "0", "--to", "0", "--order", "desc")

	body := sentJSON(t, calls()[0])
	if code != 0 || body["minBuildNumber"] != float64(-1) || body["maxBuildNumber"] != float64(1) || body["sortDirection"] != "DESC" {
		t.Errorf("got code %d, sent %v", code, body)
	}
}

const twoBuilds = `{"data":[` +
	`{"id":43,"project":"backend","branch":"main","buildNumber":18,"labels":[{"key":"qa","value":"passed"}]},` +
	`{"id":42,"project":"backend","branch":"feature/x","buildNumber":17}],"page":0,"totalElements":2,"totalPages":1,"hasNext":false}`

func TestSearchPrintsOneTabSeparatedLinePerBuild(t *testing.T) {
	srv, _ := route(t, func(call) (int, string) { return 200, twoBuilds })

	code, stdout, stderr := bruh(t, "build", "search", "--url", srv.URL)

	want := "backend\tmain\t18\t43\nbackend\tfeature/x\t17\t42\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}
}

func TestSearchPrintsAJSONArrayWithoutThePageWrapper(t *testing.T) {
	srv, _ := route(t, func(call) (int, string) { return 200, twoBuilds })

	code, stdout, stderr := bruh(t, "build", "search", "-o", "json", "--url", srv.URL)

	var got []map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || code != 0 || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q, error %v", code, stdout, stderr, err)
	}
	if len(got) != 2 || got[0]["id"] != float64(43) || got[1]["branch"] != "feature/x" || got[0]["labels"] == nil {
		t.Errorf("got %v", got)
	}
	if !strings.HasPrefix(stdout, "[\n  {\n    \"id\": 43,") {
		t.Errorf("not indented: %q", stdout)
	}
}

func TestSearchWithoutAResultPrintsNothingOrAnEmptyArray(t *testing.T) {
	srv, _ := route(t, func(call) (int, string) { return 200, `{"data":[],"hasNext":false}` })

	code, stdout, _ := bruh(t, "build", "search", "--url", srv.URL)
	if code != 0 || stdout != "" {
		t.Errorf("text: got code %d, stdout %q", code, stdout)
	}
	code, stdout, _ = bruh(t, "build", "search", "-o", "json", "--url", srv.URL)
	if code != 0 || stdout != "[]\n" {
		t.Errorf("json: got code %d, stdout %q", code, stdout)
	}
}

func TestSearchAllFetchesEveryPage(t *testing.T) {
	srv, calls := route(t, func(c call) (int, string) {
		var s struct{ Page int }
		_ = json.Unmarshal([]byte(c.body), &s)
		switch s.Page {
		case 0:
			return 200, `{"data":[{"id":3,"project":"p","branch":"b","buildNumber":3},{"id":2,"project":"p","branch":"b","buildNumber":2}],"hasNext":true}`
		case 1:
			return 200, `{"data":[{"id":1,"project":"p","branch":"b","buildNumber":1}],"page":1,"hasNext":false}`
		}
		return 500, ""
	})

	code, stdout, stderr := bruh(t, "build", "search", "--url", srv.URL, "--project", "p", "--all")

	if want := "p\tb\t3\t3\np\tb\t2\t2\np\tb\t1\t1\n"; code != 0 || stdout != want || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}
	c := calls()
	if len(c) != 2 {
		t.Fatalf("calls: %v", c)
	}
	for i, call := range c {
		b := sentJSON(t, call)
		if b["pageSize"] != float64(allPageSize) || b["project"] != "p" || b["sortDirection"] != "DESC" || (i > 0 && b["page"] != float64(i)) {
			t.Errorf("call %d sent %s", i, call.body)
		}
	}
}

func TestSearchAllAsJSONIsOneArray(t *testing.T) {
	srv, _ := route(t, func(c call) (int, string) {
		if strings.Contains(c.body, `"page"`) {
			return 200, `{"data":[{"id":1,"project":"p","branch":"b","buildNumber":1}],"hasNext":false}`
		}
		return 200, `{"data":[{"id":2,"project":"p","branch":"b","buildNumber":2}],"hasNext":true}`
	})

	code, stdout, _ := bruh(t, "build", "search", "-o", "json", "--url", srv.URL, "--all")

	var got []map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || code != 0 || len(got) != 2 || got[0]["id"] != float64(2) || got[1]["id"] != float64(1) {
		t.Errorf("got code %d, stdout %q, error %v", code, stdout, err)
	}
}

func TestSearchAllStopsOnAnEmptyPage(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, `{"data":[],"hasNext":true}` })

	code, stdout, _ := bruh(t, "build", "search", "--url", srv.URL, "--all")

	if code != 0 || stdout != "" || len(calls()) != 1 {
		t.Errorf("got code %d, stdout %q, %d calls", code, stdout, len(calls()))
	}
}

func TestSearchAllFailsWhenALaterPageFails(t *testing.T) {
	srv, _ := route(t, func(c call) (int, string) {
		if strings.Contains(c.body, `"page"`) {
			return 502, ""
		}
		return 200, `{"data":[{"id":2,"project":"p","branch":"b","buildNumber":2}],"hasNext":true}`
	})

	code, stdout, stderr := bruh(t, "build", "search", "--url", srv.URL, "--all")

	if want := "bruh: " + srv.URL + " answered 502 Bad Gateway\n"; code != ExitUnavailable || stdout != "" || stderr != want {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestSearchLimitFetchesOnePage(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) {
		return 200, `{"data":[{"id":2,"project":"p","branch":"b","buildNumber":2}],"hasNext":true}`
	})

	code, stdout, _ := bruh(t, "build", "search", "--url", srv.URL, "--limit", "1", "--label", "qa=passed")

	if c := calls(); code != 0 || stdout != "p\tb\t2\t2\n" || len(c) != 1 || sentJSON(t, c[0])["pageSize"] != float64(1) {
		t.Errorf("got code %d, stdout %q, calls %v", code, stdout, c)
	}
}

func TestSearchFromAFileSendsItAsItIs(t *testing.T) {
	content := `{"project":"backend","labels":{"qa":"passed"},"page":2,"pageSize":5,"sortDirection":"ASC"}`
	srv, calls := route(t, func(call) (int, string) { return 200, twoBuilds })

	code, stdout, _ := bruh(t, "build", "search", "--url", srv.URL, "--file", writeFile(t, content))

	if c := calls(); code != 0 || stdout == "" || len(c) != 1 || !jsonEqual(t, c[0].body, content) {
		t.Errorf("got code %d, stdout %q, calls %v", code, stdout, c)
	}
}

func TestSearchOfAnAnswerThatIsNoPageIsRefused(t *testing.T) {
	for name, answer := range map[string]string{
		"html":                       `<html>login</html>`,
		"JSON of another shape":      `[1,2]`,
		"a build that can't be read": `{"data":[{"id":"x"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := route(t, func(call) (int, string) { return 200, answer })

			code, stdout, stderr := bruh(t, "build", "search", "--url", srv.URL)

			if code != ExitRefused || stdout != "" || !strings.HasPrefix(stderr, "bruh: unexpected response from "+srv.URL+": ") ||
				strings.Count(stderr, "\n") != 1 {
				t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}

func TestBuildHelpDocumentsTheCommands(t *testing.T) {
	wants := map[string][]string{
		"register": {"--build-number", "--label", "--file", "Example"},
		"label":    {"--id", "--project", "--build-number", "--label", "--file", "Example"},
		"search":   {"ANY", "--from", "--to", "--sort", "--order", "--limit", "--all", "--file", "Example"},
	}
	for command, flags := range wants {
		code, stdout, _ := bruh(t, "build", command, "--help")
		for _, want := range flags {
			if code != 0 || !strings.Contains(stdout, want) {
				t.Errorf("bruh build %s --help lacks %q:\n%s", command, want, stdout)
			}
		}
	}
	code, stdout, _ := bruh(t, "build")
	if code != 0 || !strings.Contains(stdout, "Available Commands") {
		t.Errorf("bruh build: got code %d, stdout %q", code, stdout)
	}
}

func TestBuildLineHasEmptyIDWhenTheAPIsendsNone(t *testing.T) {
	srv, _ := route(t, func(call) (int, string) { return 200, `{"data":[{"project":"p","branch":"b","buildNumber":1}]}` })

	_, stdout, _ := bruh(t, "build", "search", "--url", srv.URL)

	if stdout != "p\tb\t1\t\n" {
		t.Errorf("got %q", stdout)
	}
}
