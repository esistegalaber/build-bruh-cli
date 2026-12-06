package cli

import (
	"strings"
	"testing"
)

// mergedBuild is the build the API answers a merge with.
const mergedBuild = `{"id":42,"project":"backend","branch":"main","buildNumber":17,"data":{"qa":"passed"}}`

// sentData is the "data" of the request body, as a generic value, and whether the body had a "data" key at all.
func sentData(t *testing.T, c call) (data any, ok bool) {
	t.Helper()
	data, ok = sentJSON(t, c)["data"]
	return data, ok
}

// TC3: data as one JSON object, from a flag, a file or standard input, keeps its types.
func TestRegisterTakesDataAsJSONFromAFlagAFileAndStandardInput(t *testing.T) {
	const data = `{"tests":{"passed":120},"ok":true}`
	const want = `{"project":"p","branch":"b","buildNumber":1,"data":` + data + `}`
	register := []string{"build", "register", "--project", "p", "--branch", "b", "--build-number", "1"}

	tests := []struct {
		name  string
		args  []string
		stdin string
	}{
		{"--data-json", []string{"--data-json", data}, ""},
		{"--data-file", []string{"--data-file", writeFile(t, data)}, ""},
		{"--data-file -", []string{"--data-file", "-"}, data},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, calls := route(t, func(call) (int, string) { return 200, registered })
			withStdin(t, tt.stdin)

			code, stdout, stderr := bruh(t, append(append(append([]string{}, register...), "--url", srv.URL), tt.args...)...)

			if code != 0 || stdout != "42\n" || stderr != "" {
				t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if c := calls(); len(c) != 1 || c[0].path != "/api/v1/builds/create" || !jsonEqual(t, c[0].body, want) {
				t.Errorf("calls %v, want body %s", c, want)
			}
		})
	}
}

// TC4: merge-data on a build chosen by its id.
func TestBuildMergeDataByIDPostsTheDataAndPrintsTheID(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, mergedBuild })

	code, stdout, stderr := bruh(t, "build", "merge-data", "--url", srv.URL, "--id", "42", "--data", "qa=passed")

	if code != 0 || stdout != "42\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	c := calls()
	if len(c) != 1 || c[0].method != "POST" || c[0].path != "/api/v1/builds/merge-data/42" || !jsonEqual(t, c[0].body, `{"qa":"passed"}`) {
		t.Errorf("calls: %v", c)
	}
}

// TC4: merge-data on a build chosen by project, branch and build number looks the build up first.
func TestBuildMergeDataByProjectBranchAndNumberLooksTheBuildUpFirst(t *testing.T) {
	srv, calls := route(t, func(c call) (int, string) {
		if c.path == "/api/v1/builds/search" {
			return 200, `{"data":[{"id":41,"project":"backend","branch":"main","buildNumber":16},` + registered + `],"hasNext":false}`
		}
		return 200, mergedBuild
	})

	code, stdout, stderr := bruh(t, "build", "merge-data", "--url", srv.URL, "--project", "backend", "--branch", "main",
		"--build-number", "17", "--data", "qa=passed")

	if code != 0 || stdout != "42\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	c := calls()
	if len(c) != 2 || c[0].path != "/api/v1/builds/search" || c[1].method != "POST" || c[1].path != "/api/v1/builds/merge-data/42" {
		t.Fatalf("calls: %v", c)
	}
	if !jsonEqual(t, c[1].body, `{"qa":"passed"}`) {
		t.Errorf("merged %s", c[1].body)
	}
}

// TC5: merge-data on the builds of a deployment chosen by its server.
func TestDeploymentMergeDataByServerFetchesTheCurrentDeploymentThenPostsTheData(t *testing.T) {
	srv, requests := deploymentServer(t, map[string]depRoute{
		currentURL:       {200, `{"id":42,"serverName":"staging-01"}`},
		mergePath + "42": {200, `{"id":42,"serverName":"staging-01"}`},
	})

	code, stdout, stderr := bruh(t, "deployment", "merge-data", "--url", srv.URL, "--server", "staging-01",
		"--data-json", `{"qa":"passed"}`)

	if code != 0 || stdout != "42\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	reqs := requests()
	if len(reqs) != 2 || reqs[0].method != "GET" || reqs[0].path != "/api/v1/deployments/staging-01" ||
		reqs[1].method != "POST" || reqs[1].path != "/api/v1/deployments/merge-data-to-builds/42" {
		t.Fatalf("requests %+v", reqs)
	}
	if !jsonEqual(t, reqs[1].body, `{"qa":"passed"}`) {
		t.Errorf("merged %s", reqs[1].body)
	}
}

// TC7: build search filters by data, as pairs or as a nested JSON object.
func TestSearchSendsTheDataFilter(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"--data", []string{"--data", "qa=passed"}, `{"qa":"passed"}`},
		{"--data-json", []string{"--data-json", `{"tests":{"passed":120},"qa":"passed"}`}, `{"tests":{"passed":120},"qa":"passed"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, calls := route(t, func(call) (int, string) { return 200, `{"data":[],"hasNext":false}` })

			code, _, stderr := bruh(t, append([]string{"build", "search", "--url", srv.URL}, tt.args...)...)

			c := calls()
			if code != 0 || len(c) != 1 {
				t.Fatalf("got code %d, stderr %q, calls %v", code, stderr, c)
			}
			got, _ := sentData(t, c[0])
			if !jsonEqual(t, c[0].body, `{"data":`+tt.want+`,"pageSize":10,"sortAttribute":"buildNumber","sortDirection":"DESC"}`) {
				t.Errorf("sent data %v in %s, want %s", got, c[0].body, tt.want)
			}
		})
	}
}

// dataCommand is a command that takes data, with the flags it needs besides, and the content of a valid --file for it.
type dataCommand struct {
	name     string
	args     []string
	fileBody string // "" when the command has no --file
}

var dataCommands = []dataCommand{
	{"build register", []string{"build", "register", "--project", "p", "--branch", "b", "--build-number", "1"},
		`{"project":"p","branch":"b","buildNumber":1}`},
	{"build merge-data", []string{"build", "merge-data", "--id", "4"}, ""},
	{"build search", []string{"build", "search"}, `{}`},
	{"deployment record", []string{"deployment", "record", "--server", "s", "--build-id", "1"}, `{"serverName":"s","builds":[{"id":1}]}`},
	{"deployment merge-data", []string{"deployment", "merge-data", "--id", "7"}, ""},
}

// TC9: wrong data input is a usage error (exit 2) with a one-line message, and nothing is sent.
func TestWrongDataInputExitsWithTwoAndSendsNoRequest(t *testing.T) {
	inputs := []struct {
		name string
		args []string
	}{
		{"--data with --data-json", []string{"--data", "a=1", "--data-json", "{}"}},
		{"--data-json that is an array", []string{"--data-json", "[1]"}},
		{"--data-json that is no JSON", []string{"--data-json", "{"}},
		{"--data without =", []string{"--data", "novalue"}},
		{"--data with an empty key", []string{"--data", "=x"}},
		{"--data with a repeated key", []string{"--data", "a=1", "--data", "a=2"}},
	}
	for _, command := range dataCommands {
		for _, input := range inputs {
			t.Run(command.name+": "+input.name, func(t *testing.T) {
				assertUsageErrorWithoutRequest(t, command.args, input.args)
			})
		}
		if command.fileBody != "" {
			t.Run(command.name+": --data-file with --file", func(t *testing.T) {
				file := writeFile(t, command.fileBody)
				assertUsageErrorWithoutRequest(t, command.args, []string{"--data-file", file, "--file", file})
			})
		}
	}
}

// assertUsageErrorWithoutRequest runs the command with the extra flags against a server and expects exit 2, a bruh
// error line (and the usage hint) that is not cobra's "unknown flag" or "unknown command", and no request.
func assertUsageErrorWithoutRequest(t *testing.T, command, extra []string) {
	t.Helper()
	srv, calls := route(t, func(call) (int, string) { return 200, `{}` })

	code, stdout, stderr := bruh(t, append(append(append([]string{}, command...), "--url", srv.URL), extra...)...)

	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	if code != ExitUsage || stdout != "" || !strings.HasPrefix(lines[0], "bruh: ") || len(lines) > 2 ||
		(len(lines) == 2 && !strings.HasPrefix(lines[1], "Run 'bruh ")) ||
		strings.Contains(stderr, "unknown flag") || strings.Contains(stderr, "unknown command") {
		t.Errorf("got code %d, stdout %q, stderr %q; want exit 2 and a one-line message about the data", code, stdout, stderr)
	}
	if c := calls(); len(c) != 0 {
		t.Errorf("requests were sent: %v", c)
	}
}

// commandPaths is every command that runs (a leaf of the tree), each with the flags it needs to run.
var commandPaths = [][]string{
	{"build-number", "next", "--project", "p", "--branch", "b"},
	{"build-number", "current", "--project", "p", "--branch", "b"},
	{"build-number", "set", "--project", "p", "--branch", "b", "--number", "1"},
	{"build", "register", "--project", "p", "--branch", "b", "--build-number", "1"},
	{"build", "merge-data", "--id", "4", "--data", "a=b"},
	{"build", "search"},
	{"build-set", "resolve", "--name", "n"},
	{"build-set", "verify", "--template", "project=p,branch=b"},
	{"deployment", "record", "--server", "s", "--build-id", "1"},
	{"deployment", "current", "--server", "s"},
	{"deployment", "merge-data", "--id", "7", "--data", "a=b"},
}

// TC10: build label and deployment label-builds are gone.
func TestTheLabelCommandsAreUnknown(t *testing.T) {
	for _, args := range [][]string{{"build", "label"}, {"deployment", "label-builds"}} {
		t.Run(args[0]+" "+args[1], func(t *testing.T) {
			srv, calls := route(t, func(call) (int, string) { return 200, `{}` })

			// as typed without flags, cobra names the unknown command
			code, stdout, stderr := bruh(t, append(append([]string{}, args...), "--url", srv.URL)...)
			if want := "unknown command \"" + args[1] + "\""; code != ExitUsage || stdout != "" || !strings.Contains(stderr, want) {
				t.Errorf("got code %d, stdout %q, stderr %q; want exit 2 and %s", code, stdout, stderr, want)
			}
			// and with the flags the old command took, it is still a usage error
			code, stdout, _ = bruh(t, append(append([]string{}, args...), "--url", srv.URL, "--id", "4", "--data", "a=b")...)
			if code != ExitUsage || stdout != "" {
				t.Errorf("with flags: got code %d, stdout %q; want exit 2", code, stdout)
			}
			if c := calls(); len(c) != 0 {
				t.Errorf("requests were sent: %v", c)
			}
		})
	}
}

// TC10: --label is unknown on every command.
func TestTheLabelFlagIsUnknownOnEveryCommand(t *testing.T) {
	for _, command := range commandPaths {
		t.Run(strings.Join(command[:2], " "), func(t *testing.T) {
			srv, calls := route(t, func(call) (int, string) { return 200, `{}` })

			code, stdout, stderr := bruh(t, append(append([]string{}, command...), "--url", srv.URL, "--label", "a=b")...)

			if code != ExitUsage || stdout != "" || !strings.Contains(stderr, "unknown flag: --label") {
				t.Errorf("got code %d, stdout %q, stderr %q; want exit 2 and unknown flag: --label", code, stdout, stderr)
			}
			if c := calls(); len(c) != 0 {
				t.Errorf("requests were sent: %v", c)
			}
		})
	}
}

// TC10: no help text mentions labels.
func TestNoHelpTextMentionsLabels(t *testing.T) {
	var paths [][]string
	paths = append(paths, nil)
	for _, command := range commandPaths {
		paths = append(paths, command[:1], command[:2])
	}
	for _, path := range paths {
		t.Run(strings.Join(append([]string{"bruh"}, path...), " "), func(t *testing.T) {
			code, stdout, stderr := bruh(t, append(append([]string{}, path...), "--help")...)

			if code != 0 || stdout == "" {
				t.Fatalf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if strings.Contains(strings.ToLower(stdout), "label") {
				t.Errorf("the help mentions labels:\n%s", stdout)
			}
		})
	}
}

// Merging nothing is a usage error, as adding no labels was: nothing is sent.
func TestMergeDataWithoutDataIsAUsageError(t *testing.T) {
	for _, command := range [][]string{{"build", "merge-data", "--id", "4"}, {"deployment", "merge-data", "--id", "7"}} {
		t.Run(command[0], func(t *testing.T) {
			assertUsageErrorWithoutRequest(t, command, nil)
		})
	}
}
