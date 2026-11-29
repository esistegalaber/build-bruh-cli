package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// depRoute answers a request to "<method> <path>" with a status and a JSON body.
type depRoute struct {
	status int
	body   string
}

// deploymentServer answers the routes ("GET /api/v1/deployments/staging-01") and records every request, in order.
// What it doesn't know is a 404 with an API error.
func deploymentServer(t *testing.T, routes map[string]depRoute) (srv *httptest.Server, requests func() []recorded) {
	t.Helper()
	var mu sync.Mutex
	var seen []recorded
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rec recorded
		rec.record(r)
		rec.method, rec.path = r.Method, r.URL.Path
		mu.Lock()
		seen = append(seen, rec)
		mu.Unlock()
		answer, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			answer = depRoute{404, `{"message":"no such depRoute","description":"Not found"}`}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(answer.status)
		_, _ = io.WriteString(w, answer.body)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []recorded {
		mu.Lock()
		defer mu.Unlock()
		return append([]recorded(nil), seen...)
	}
}

// withStdin makes os.Stdin hold the text until the test ends.
func withStdin(t *testing.T, text string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, text); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = old
		_ = r.Close()
	})
}

func depWriteFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// sentDeployment is the deployment in the body of a request.
type sentDeployment struct {
	ServerName string `json:"serverName"`
	Builds     []struct {
		ID *int64 `json:"id"`
	} `json:"builds"`
	Labels []struct{ Key, Value string } `json:"labels"`
}

func (s sentDeployment) ids() []int64 {
	var ids []int64
	for _, b := range s.Builds {
		ids = append(ids, *b.ID)
	}
	return ids
}

func decodeSent(t *testing.T, body string) sentDeployment {
	t.Helper()
	var sent sentDeployment
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatalf("request body %q: %s", body, err)
	}
	return sent
}

func sameIDs(got, want []int64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

const (
	createPath = "POST /api/v1/deployments"
	currentURL = "GET /api/v1/deployments/staging-01"
	labelPath  = "POST /api/v1/deployments/add-labels-to-builds/"
)

// depTwoBuilds is a deployment with two builds, as the API answers a record.
const depTwoBuilds = `{"id":7,"serverName":"prod-01","deployedAt":"2026-11-29T10:00:00Z","builds":[` +
	`{"id":1,"project":"backend","branch":"main","buildNumber":11},` +
	`{"id":2,"project":"frontend","branch":"main","buildNumber":4}]}`

func TestRecordSendsTheIdsAndLabelsAndPrintsTheDeploymentID(t *testing.T) {
	srv, requests := deploymentServer(t, map[string]depRoute{createPath: {200, depTwoBuilds}})

	code, stdout, stderr := bruh(t, "deployment", "record", "--url", srv.URL, "--server", "prod-01",
		"--build-id", "1", "--build-id", "2", "--label", "triggered-by=release", "--label", "note=a=b", "--label", "note=again")

	if code != 0 || stdout != "7\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	reqs := requests()
	if len(reqs) != 1 || reqs[0].method != "POST" || reqs[0].path != "/api/v1/deployments" {
		t.Fatalf("requests %+v", reqs)
	}
	sent := decodeSent(t, reqs[0].body)
	if sent.ServerName != "prod-01" || !sameIDs(sent.ids(), []int64{1, 2}) {
		t.Errorf("sent %q", reqs[0].body)
	}
	if len(sent.Labels) != 3 || sent.Labels[0].Key != "triggered-by" || sent.Labels[0].Value != "release" ||
		sent.Labels[1].Key != "note" || sent.Labels[1].Value != "a=b" || sent.Labels[2].Value != "again" {
		t.Errorf("labels sent %q", reqs[0].body)
	}
}

func TestRecordPrintsTheAnswerWithJSONOutput(t *testing.T) {
	srv, _ := deploymentServer(t, map[string]depRoute{createPath: {200, `{"id":7,"serverName":"prod-01","builds":[{"id":1,"project":"b","branch":"m","buildNumber":1}]}`}})

	code, stdout, stderr := bruh(t, "deployment", "record", "-o", "json", "--url", srv.URL, "--server", "prod-01", "--build-id", "1")

	want := "{\n  \"id\": 7,\n  \"serverName\": \"prod-01\",\n  \"builds\": [\n    {\n      \"id\": 1,\n      \"project\": \"b\",\n      \"branch\": \"m\",\n      \"buildNumber\": 1\n    }\n  ]\n}\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestRecordReadsBuildsFromAnArrayOrADeployment(t *testing.T) {
	array := `[{"id":1,"project":"backend","branch":"main","buildNumber":11},{"id":2,"project":"frontend","branch":"main","buildNumber":4}]`
	object := `{"id":3,"serverName":"staging-01","deployedAt":"2026-11-29T10:00:00Z","labels":[{"key":"a","value":"b"}],` +
		`"builds":[{"id":1,"project":"backend","branch":"main","buildNumber":11},{"id":2,"project":"frontend","branch":"main","buildNumber":4}]}`
	for name, content := range map[string]string{"array": array, "padded array": "\n  " + array + "\n", "deployment": object} {
		t.Run(name+" from a file", func(t *testing.T) {
			srv, requests := deploymentServer(t, map[string]depRoute{createPath: {200, depTwoBuilds}})

			code, stdout, stderr := bruh(t, "deployment", "record", "--url", srv.URL, "--server", "prod-01",
				"--builds-from", depWriteFile(t, "builds.json", content))

			if code != 0 || stdout != "7\n" || stderr != "" {
				t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if sent := decodeSent(t, requests()[0].body); sent.ServerName != "prod-01" || !sameIDs(sent.ids(), []int64{1, 2}) || len(sent.Labels) != 0 {
				t.Errorf("sent %q", requests()[0].body)
			}
		})
		t.Run(name+" from stdin", func(t *testing.T) {
			srv, requests := deploymentServer(t, map[string]depRoute{createPath: {200, depTwoBuilds}})
			withStdin(t, content)

			code, stdout, stderr := bruh(t, "deployment", "record", "--url", srv.URL, "--server", "prod-01", "--builds-from", "-")

			if code != 0 || stdout != "7\n" || stderr != "" {
				t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if sent := decodeSent(t, requests()[0].body); !sameIDs(sent.ids(), []int64{1, 2}) {
				t.Errorf("sent %q", requests()[0].body)
			}
		})
	}
}

func TestRecordCombinesBuildIDsAndBuildsFromWithoutDuplicates(t *testing.T) {
	srv, requests := deploymentServer(t, map[string]depRoute{createPath: {200,
		`{"id":7,"builds":[{"id":5,"project":"a","branch":"m","buildNumber":1},{"id":1,"project":"b","branch":"m","buildNumber":1},{"id":2,"project":"c","branch":"m","buildNumber":1}]}`}})
	file := depWriteFile(t, "builds.json", `[{"id":1,"project":"b","branch":"m","buildNumber":1},{"id":2,"project":"c","branch":"m","buildNumber":1},{"id":1,"project":"b","branch":"m","buildNumber":1}]`)

	code, stdout, stderr := bruh(t, "deployment", "record", "--url", srv.URL, "--server", "prod-01",
		"--build-id", "5", "--build-id", "1", "--builds-from", file)

	if code != 0 || stdout != "7\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if sent := decodeSent(t, requests()[0].body); !sameIDs(sent.ids(), []int64{5, 1, 2}) {
		t.Errorf("sent %q", requests()[0].body)
	}
}

func TestRecordNamesTheSkippedIDsAndExitsZero(t *testing.T) {
	// the API recorded build 2 only
	srv, _ := deploymentServer(t, map[string]depRoute{createPath: {200, `{"id":7,"builds":[{"id":2,"project":"a","branch":"m","buildNumber":1}]}`}})

	code, stdout, stderr := bruh(t, "deployment", "record", "--url", srv.URL, "--server", "prod-01",
		"--build-id", "1", "--build-id", "2", "--build-id", "3")

	want := "bruh: warning: build 1 not found, not recorded\nbruh: warning: build 3 not found, not recorded\n"
	if code != 0 || stdout != "7\n" || stderr != want {
		t.Errorf("got code %d, stdout %q, stderr %q; want stderr %q", code, stdout, stderr, want)
	}
}

func TestRecordWithRequireAllFailsOnSkippedIDs(t *testing.T) {
	srv, requests := deploymentServer(t, map[string]depRoute{createPath: {200, `{"id":7}`}})

	code, stdout, stderr := bruh(t, "deployment", "record", "--url", srv.URL, "--server", "prod-01",
		"--build-id", "1", "--build-id", "3", "--require-all")

	want := "bruh: build 1 not found, not recorded\nbruh: build 3 not found, not recorded\n"
	if code != ExitRefused || stdout != "" || stderr != want {
		t.Errorf("got code %d, stdout %q, stderr %q; want stderr %q", code, stdout, stderr, want)
	}
	if len(requests()) != 1 {
		t.Errorf("requests %+v", requests())
	}
}

func TestRecordWithRequireAllSucceedsWhenEveryBuildIsRecorded(t *testing.T) {
	srv, _ := deploymentServer(t, map[string]depRoute{createPath: {200, depTwoBuilds}})

	code, stdout, stderr := bruh(t, "deployment", "record", "--url", srv.URL, "--server", "prod-01",
		"--build-id", "1", "--build-id", "2", "--require-all")

	if code != 0 || stdout != "7\n" || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestRecordFileTakesAWholeDeployment(t *testing.T) {
	srv, requests := deploymentServer(t, map[string]depRoute{createPath: {200, `{"id":7,"builds":[{"id":1,"project":"a","branch":"m","buildNumber":1}]}`}})
	file := depWriteFile(t, "deployment.json", `{"id":99,"serverName":"prod-01","builds":[{"id":1,"project":"a","branch":"m","buildNumber":1},{"id":1}],"labels":[{"key":"k","value":"v"}]}`)

	code, stdout, stderr := bruh(t, "deployment", "record", "--url", srv.URL, "--file", file)

	if code != 0 || stdout != "7\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	sent := decodeSent(t, requests()[0].body)
	if sent.ServerName != "prod-01" || !sameIDs(sent.ids(), []int64{1}) || len(sent.Labels) != 1 || sent.Labels[0].Key != "k" {
		t.Errorf("sent %q", requests()[0].body)
	}
}

func TestRecordFileFromStdinReportsSkippedIDs(t *testing.T) {
	srv, _ := deploymentServer(t, map[string]depRoute{createPath: {200, `{"id":7,"builds":[]}`}})
	withStdin(t, `{"serverName":"prod-01","builds":[{"id":4,"project":"a","branch":"m","buildNumber":1}]}`)

	code, stdout, stderr := bruh(t, "deployment", "record", "--url", srv.URL, "--file", "-")

	if want := "bruh: warning: build 4 not found, not recorded\n"; code != 0 || stdout != "7\n" || stderr != want {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestDeploymentUsageErrors(t *testing.T) {
	url := []string{"--url", "http://x.example.com"}
	good := depWriteFile(t, "builds.json", `[{"id":1,"project":"a","branch":"m","buildNumber":1}]`)
	tests := []struct {
		name    string
		args    []string
		stdin   string
		problem string
		command string
	}{
		{"record without a server", []string{"record", "--build-id", "1"}, "", "--server is required (or --file)", "bruh deployment record"},
		{"record with an empty server", []string{"record", "--server", "", "--build-id", "1"}, "", "--server is required (or --file)", "bruh deployment record"},
		{"record without builds", []string{"record", "--server", "s"}, "", "no builds to record: pass --build-id or --builds-from", "bruh deployment record"},
		{"record with an empty array", []string{"record", "--server", "s", "--builds-from", "-"}, "[]", "no builds to record", "bruh deployment record"},
		{"record with a bad build id", []string{"record", "--server", "s", "--build-id", "x"}, "", `invalid argument "x" for "--build-id" flag`, "bruh deployment record"},
		{"record with a label without =", []string{"record", "--server", "s", "--build-id", "1", "--label", "qa"}, "", `invalid --label "qa": use key=value`, "bruh deployment record"},
		{"record with an empty label key", []string{"record", "--server", "s", "--build-id", "1", "--label", "=x"}, "", `invalid --label "=x"`, "bruh deployment record"},
		{"record: file with server", []string{"record", "--file", good, "--server", "s"}, "", "--file replaces --server, it can't be combined with them", "bruh deployment record"},
		{"record: file with build-id", []string{"record", "--file", good, "--build-id", "1"}, "", "--file replaces --build-id, it can't be combined with them", "bruh deployment record"},
		{"record: file with builds-from", []string{"record", "--file", good, "--builds-from", good}, "", "--file replaces --builds-from, it can't be combined with them", "bruh deployment record"},
		{"record: file with label", []string{"record", "--file", good, "--label", "a=b"}, "", "--file replaces --label, it can't be combined with them", "bruh deployment record"},
		{"record: file without a server", []string{"record", "--file", "-"}, `{"builds":[{"id":1}]}`, "--file has no serverName", "bruh deployment record"},
		{"record: file without builds", []string{"record", "--file", "-"}, `{"serverName":"s"}`, "--file has no builds to record", "bruh deployment record"},
		{"record: file with a build without an id", []string{"record", "--file", "-"}, `{"serverName":"s","builds":[{"project":"p"}]}`, "build 1 in --file has no id", "bruh deployment record"},
		{"record: file that isn't JSON", []string{"record", "--file", "-"}, `nope`, `invalid JSON in --file "-": `, "bruh deployment record"},
		{"record: file with an unknown field", []string{"record", "--file", "-"}, `{"serverName":"s","server":"x"}`, `invalid JSON in --file "-": json: unknown field "server"`, "bruh deployment record"},
		{"record: file with trailing data", []string{"record", "--file", "-"}, `{"serverName":"s"} {}`, `invalid JSON in --file "-": more than one value`, "bruh deployment record"},
		{"record: unreadable file", []string{"record", "--file", "/nonexistent/x.json"}, "", `cannot read --file "/nonexistent/x.json": `, "bruh deployment record"},
		{"builds-from that isn't JSON", []string{"record", "--server", "s", "--builds-from", "-"}, `nope`, `--builds-from "-" must hold a JSON array of builds or an object with "builds"`, "bruh deployment record"},
		{"builds-from that is empty", []string{"record", "--server", "s", "--builds-from", "-"}, ``, `--builds-from "-" must hold a JSON array`, "bruh deployment record"},
		{"builds-from with broken JSON", []string{"record", "--server", "s", "--builds-from", "-"}, `[{"id":`, `invalid JSON in --builds-from "-": `, "bruh deployment record"},
		{"builds-from with a map of builds", []string{"record", "--server", "s", "--builds-from", "-"}, `{"name":"x","builds":{"p":{"id":1}}}`, `invalid JSON in --builds-from "-": `, "bruh deployment record"},
		{"builds-from object without builds", []string{"record", "--server", "s", "--builds-from", "-"}, `{"id":3}`, `is an object without "builds"`, "bruh deployment record"},
		{"builds-from with a build without an id", []string{"record", "--server", "s", "--builds-from", "-"}, `[{"id":1,"project":"p","branch":"b","buildNumber":1},{"project":"p","branch":"b","buildNumber":2}]`, `build 2 in --builds-from "-" has no id`, "bruh deployment record"},
		{"builds-from that is missing", []string{"record", "--server", "s", "--builds-from", "/nonexistent/x.json"}, "", `cannot read --builds-from "/nonexistent/x.json": `, "bruh deployment record"},
		{"current without a server", []string{"current"}, "", `required flag(s) "server" not set`, "bruh deployment current"},
		{"current with an empty server", []string{"current", "--server", ""}, "", `--server must not be empty`, "bruh deployment current"},
		{"label-builds with neither id nor server", []string{"label-builds", "--label", "a=b"}, "", "pass exactly one of --id and --server", "bruh deployment label-builds"},
		{"label-builds with both id and server", []string{"label-builds", "--id", "1", "--server", "s", "--label", "a=b"}, "", "pass exactly one of --id and --server", "bruh deployment label-builds"},
		{"label-builds with an empty server", []string{"label-builds", "--server", "", "--label", "a=b"}, "", "--server must not be empty", "bruh deployment label-builds"},
		{"label-builds without labels", []string{"label-builds", "--id", "1"}, "", "pass exactly one of --label and --file", "bruh deployment label-builds"},
		{"label-builds with label and file", []string{"label-builds", "--id", "1", "--label", "a=b", "--file", good}, "", "pass exactly one of --label and --file", "bruh deployment label-builds"},
		{"label-builds with a bad label", []string{"label-builds", "--id", "1", "--label", "ab"}, "", `invalid --label "ab"`, "bruh deployment label-builds"},
		{"label-builds file with a label without a key", []string{"label-builds", "--id", "1", "--file", "-"}, `[{"value":"x"}]`, "label 1 in --file has no key", "bruh deployment label-builds"},
		{"label-builds file with no labels", []string{"label-builds", "--id", "1", "--file", "-"}, `[]`, "--file has no labels", "bruh deployment label-builds"},
		{"label-builds file with a number", []string{"label-builds", "--id", "1", "--file", "-"}, `3`, `must hold a JSON array of labels or an object`, "bruh deployment label-builds"},
		{"label-builds file with non-string values", []string{"label-builds", "--id", "1", "--file", "-"}, `{"a":1}`, `invalid JSON in --file "-": `, "bruh deployment label-builds"},
		{"unknown deployment command", []string{"nope"}, "", `unknown command "nope"`, "bruh deployment"},
		{"extra argument", []string{"current", "--server", "s", "extra"}, "", `unexpected argument "extra"`, "bruh deployment current"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withStdin(t, tt.stdin)

			code, stdout, stderr := bruh(t, append(append([]string{"deployment"}, tt.args...), url...)...)

			lines := strings.SplitN(stderr, "\n", 2)
			if code != ExitUsage || stdout != "" || !strings.Contains(lines[0], tt.problem) || !strings.HasPrefix(lines[0], "bruh: ") ||
				len(lines) != 2 || lines[1] != "Run '"+tt.command+" --help' for usage.\n" {
				t.Errorf("got code %d, stdout %q, stderr %q; want problem %q and hint for %q", code, stdout, stderr, tt.problem, tt.command)
			}
		})
	}
}

func TestCurrentPrintsTheBuildsSortedByProject(t *testing.T) {
	srv, requests := deploymentServer(t, map[string]depRoute{currentURL: {200, `{"id":3,"serverName":"staging-01","builds":[` +
		`{"id":20,"project":"frontend","branch":"main","buildNumber":4},` +
		`{"id":10,"project":"backend","branch":"release","buildNumber":12},` +
		`{"id":11,"project":"backend","branch":"main","buildNumber":13}]}`}})

	code, stdout, stderr := bruh(t, "deployment", "current", "--url", srv.URL, "--server", "staging-01")

	want := "backend\tmain\t13\t11\nbackend\trelease\t12\t10\nfrontend\tmain\t4\t20\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}
	if reqs := requests(); len(reqs) != 1 || reqs[0].method != "GET" || reqs[0].path != "/api/v1/deployments/staging-01" {
		t.Errorf("requests %+v", reqs)
	}
}

func TestCurrentWithoutBuildsPrintsNothing(t *testing.T) {
	srv, _ := deploymentServer(t, map[string]depRoute{currentURL: {200, `{"id":3,"serverName":"staging-01"}`}})

	code, stdout, stderr := bruh(t, "deployment", "current", "--url", srv.URL, "--server", "staging-01")

	if code != 0 || stdout != "" || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestCurrentEscapesTheServerInThePath(t *testing.T) {
	srv, last := serve(t, 200, "application/json", `{"id":3}`)

	code, _, _ := bruh(t, "deployment", "current", "--url", srv.URL, "--server", "my server/1")

	if want := "/api/v1/deployments/my%20server%2F1"; code != 0 || last.escapedPath != want {
		t.Errorf("got code %d, called %s, want %s", code, last.escapedPath, want)
	}
}

func TestCurrentAsJSONIsTheDeploymentAndFeedsRecord(t *testing.T) {
	answer := `{"id":3,"serverName":"staging-01","deployedAt":"2026-11-29T10:00:00Z","builds":[{"id":20,"project":"frontend","branch":"main","buildNumber":4}],"labels":[{"id":1,"key":"k","value":"v"}]}`
	srv, requests := deploymentServer(t, map[string]depRoute{currentURL: {200, answer}, createPath: {200, `{"id":8,"builds":[{"id":20,"project":"frontend","branch":"main","buildNumber":4}]}`}})

	code, stdout, stderr := bruh(t, "deployment", "current", "-o", "json", "--url", srv.URL, "--server", "staging-01")

	var indented bytes.Buffer
	_ = json.Indent(&indented, []byte(answer), "", "  ")
	if code != 0 || stdout != indented.String()+"\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	withStdin(t, stdout)

	code, stdout, stderr = bruh(t, "deployment", "record", "--url", srv.URL, "--server", "prod-01", "--builds-from", "-")

	if code != 0 || stdout != "8\n" || stderr != "" {
		t.Fatalf("record: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if sent := decodeSent(t, requests()[1].body); sent.ServerName != "prod-01" || !sameIDs(sent.ids(), []int64{20}) || len(sent.Labels) != 0 {
		t.Errorf("sent %q", requests()[1].body)
	}
}

func TestCurrentOfAServerWithoutADeploymentExitsWithOne(t *testing.T) {
	srv, _ := deploymentServer(t, map[string]depRoute{currentURL: {404, `{"message":"No deployment for server staging-01","description":"Not found"}`}})

	code, stdout, stderr := bruh(t, "deployment", "current", "--url", srv.URL, "--server", "staging-01")

	if want := "bruh: No deployment for server staging-01 (Not found)\n"; code != ExitRefused || stdout != "" || stderr != want {
		t.Errorf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}
}

func TestLabelBuildsByIDSendsTheLabelList(t *testing.T) {
	srv, requests := deploymentServer(t, map[string]depRoute{labelPath + "7": {200, depTwoBuilds}})

	code, stdout, stderr := bruh(t, "deployment", "label-builds", "--url", srv.URL, "--id", "7",
		"--label", "qa=passed", "--label", "qa=again", "--label", "url=http://x?a=b")

	if code != 0 || stdout != "7\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	reqs := requests()
	if len(reqs) != 1 || reqs[0].method != "POST" || reqs[0].path != "/api/v1/deployments/add-labels-to-builds/7" {
		t.Fatalf("requests %+v", reqs)
	}
	var sent []struct{ Key, Value string }
	if err := json.Unmarshal([]byte(reqs[0].body), &sent); err != nil || len(sent) != 3 ||
		sent[0].Key != "qa" || sent[0].Value != "passed" || sent[1].Value != "again" || sent[2].Key != "url" || sent[2].Value != "http://x?a=b" {
		t.Errorf("sent %q", reqs[0].body)
	}
}

func TestLabelBuildsByServerLooksUpTheCurrentDeploymentFirst(t *testing.T) {
	srv, requests := deploymentServer(t, map[string]depRoute{
		currentURL:       {200, `{"id":42,"serverName":"staging-01"}`},
		labelPath + "42": {200, `{"id":42,"serverName":"staging-01"}`},
	})

	code, stdout, stderr := bruh(t, "deployment", "label-builds", "--url", srv.URL, "--server", "staging-01", "--label", "qa=passed")

	if code != 0 || stdout != "42\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	reqs := requests()
	if len(reqs) != 2 || reqs[0].path != "/api/v1/deployments/staging-01" || reqs[1].path != "/api/v1/deployments/add-labels-to-builds/42" {
		t.Errorf("requests %+v", reqs)
	}
}

func TestLabelBuildsByServerWithoutADeploymentExitsWithOne(t *testing.T) {
	srv, requests := deploymentServer(t, map[string]depRoute{currentURL: {404, `{"message":"No deployment for server staging-01"}`}})

	code, stdout, stderr := bruh(t, "deployment", "label-builds", "--url", srv.URL, "--server", "staging-01", "--label", "qa=passed")

	if want := "bruh: No deployment for server staging-01\n"; code != ExitRefused || stdout != "" || stderr != want || len(requests()) != 1 {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestLabelBuildsAsJSONPrintsTheDeployment(t *testing.T) {
	srv, _ := deploymentServer(t, map[string]depRoute{labelPath + "7": {200, `{"id":7}`}})

	code, stdout, stderr := bruh(t, "deployment", "label-builds", "-o", "json", "--url", srv.URL, "--id", "7", "--label", "a=b")

	if code != 0 || stdout != "{\n  \"id\": 7\n}\n" || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestLabelBuildsFileTakesAListOrAnObject(t *testing.T) {
	for name, content := range map[string]string{
		"list":   `[{"key":"a","value":"1"},{"key":"a","value":"2"}]`,
		"object": `{"a":"1","b":"2"}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv, requests := deploymentServer(t, map[string]depRoute{labelPath + "7": {200, `{"id":7}`}})
			withStdin(t, content)

			code, stdout, stderr := bruh(t, "deployment", "label-builds", "--url", srv.URL, "--id", "7", "--file", "-")

			if code != 0 || stdout != "7\n" || stderr != "" {
				t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			var sent []struct{ Key, Value string }
			if err := json.Unmarshal([]byte(requests()[0].body), &sent); err != nil || len(sent) != 2 ||
				sent[0].Key != "a" || sent[0].Value != "1" || (name == "list" && sent[1].Value != "2") || (name == "object" && sent[1].Key != "b") {
				t.Errorf("sent %q", requests()[0].body)
			}
		})
	}
}

func TestDeploymentExitCodesAndStderr(t *testing.T) {
	commands := map[string][]string{
		"record":       {"deployment", "record", "--server", "s", "--build-id", "1"},
		"current":      {"deployment", "current", "--server", "s"},
		"label-builds": {"deployment", "label-builds", "--id", "7", "--label", "a=b"},
	}
	tests := []struct {
		name   string
		status int
		ctype  string
		body   string
		code   int
		stderr string // with %s for the URL
	}{
		{"refused with the API's message", 400, "application/json", `{"message":"label qa not allowed","description":"Invalid request"}`,
			ExitRefused, "bruh: label qa not allowed (Invalid request)\n"},
		{"refused without a JSON body", 404, "text/html", "<h1>Not Found</h1>", ExitRefused, "bruh: %s answered 404 Not Found\n"},
		{"unavailable on a 502", 502, "text/html", "<h1>Bad Gateway</h1>", ExitUnavailable, "bruh: %s answered 502 Bad Gateway\n"},
		{"unavailable on a 500", 500, "application/json", `{"message":"boom"}`, ExitUnavailable, "bruh: %s answered 500 Internal Server Error\n"},
		{"a 200 that isn't JSON", 200, "text/html", "<html>login</html>", ExitRefused, "bruh: unexpected response from %s: 200 OK, not JSON\n"},
		{"a 200 with invalid JSON", 200, "application/json", `{"id":`, ExitRefused, "bruh: unexpected response from %s: unexpected end of JSON input\n"},
		{"a 200 without an id", 200, "application/json", `{}`, ExitRefused, "bruh: unexpected response from %s: no deployment id in it\n"},
		{"an unexpected status", 204, "application/json", "", ExitRefused, "bruh: unexpected response from %s: 204 No Content\n"},
	}
	for name, args := range commands {
		for _, tt := range tests {
			for _, format := range []string{outputText, outputJSON} {
				t.Run(name+" "+tt.name+" "+format, func(t *testing.T) {
					srv, _ := serve(t, tt.status, tt.ctype, tt.body)

					code, stdout, stderr := bruh(t, append(append([]string{}, args...), "-o", format, "--url", srv.URL)...)

					want := strings.Replace(tt.stderr, "%s", srv.URL, 1)
					if code != tt.code || stdout != "" || stderr != want {
						t.Errorf("got code %d, stdout %q, stderr %q; want code %d, stderr %q", code, stdout, stderr, tt.code, want)
					}
				})
			}
		}
		t.Run(name+" unreachable", func(t *testing.T) {
			srv, _ := serve(t, 200, "application/json", `{}`)
			srv.Close()

			code, stdout, stderr := bruh(t, append(append([]string{}, args...), "--url", srv.URL)...)

			if code != ExitUnavailable || stdout != "" || !strings.HasPrefix(stderr, "bruh: cannot reach "+srv.URL+": ") || strings.Count(stderr, "\n") != 1 {
				t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
		t.Run(name+" without a URL", func(t *testing.T) {
			code, stdout, stderr := bruh(t, args...)

			if code != ExitUsage || stdout != "" || !strings.HasPrefix(stderr, "bruh: no instance URL: pass --url or set BRUH_URL\n") {
				t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}

func TestHelpDocumentsTheDeploymentCommands(t *testing.T) {
	code, stdout, _ := bruh(t, "deployment")
	if code != 0 || !strings.Contains(stdout, "Available Commands") {
		t.Errorf("bruh deployment: got code %d, stdout %q", code, stdout)
	}
	for command, wants := range map[string][]string{
		"record":       {"--server", "--build-id", "--builds-from", "--label", "--file", "--require-all", "recorded either way", "Example"},
		"current":      {"--server", "-o json", "Example"},
		"label-builds": {"--id", "--server", "--label", "--file", "exactly one", "Example"},
	} {
		_, stdout, _ = bruh(t, "deployment", command, "--help")
		for _, want := range wants {
			if !strings.Contains(stdout, want) {
				t.Errorf("bruh deployment %s --help lacks %q:\n%s", command, want, stdout)
			}
		}
	}
}
