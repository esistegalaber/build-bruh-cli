//go:build integration

package cli_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/esistegalaber/build-bruh-cli/internal/cli"
	"github.com/esistegalaber/build-bruh-cli/internal/itest"
)

// register registers a build and returns its id, failing the test if bruh doesn't print one.
func register(t *testing.T, project, branch string, number int, data ...string) string {
	t.Helper()
	args := []string{"build", "register", "--project", project, "--branch", branch, "--build-number", strconv.Itoa(number)}
	for _, pair := range data {
		args = append(args, "--data", pair)
	}
	code, stdout, stderr := bruh(args...)
	id := strings.TrimSuffix(stdout, "\n")
	if _, err := strconv.ParseInt(id, 10, 64); code != 0 || err != nil || stderr != "" {
		t.Fatalf("bruh %s: got code %d, stdout %q, stderr %q", strings.Join(args, " "), code, stdout, stderr)
	}
	return id
}

// found is the lines `build search` prints with the flags: "project branch number id" each, as a list.
func found(t *testing.T, args ...string) []string {
	t.Helper()
	code, stdout, stderr := bruh(append([]string{"build", "search"}, args...)...)
	if code != 0 || stderr != "" {
		t.Fatalf("bruh build search %s: got code %d, stdout %q, stderr %q", strings.Join(args, " "), code, stdout, stderr)
	}
	if stdout == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
}

func numbers(t *testing.T, lines []string) []string {
	t.Helper()
	var out []string
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) != 4 {
			t.Fatalf("line %q isn't project, branch, number, id", line)
		}
		out = append(out, fields[2])
	}
	return out
}

func sameList(got, want []string) bool { return strings.Join(got, ",") == strings.Join(want, ",") }

func TestRegisterMergeDataAndSearchABuild(t *testing.T) {
	project := itest.Name("t")
	n := bruhOutput(t, "build-number", "next", "--project", project, "--branch", "main")

	id := register(t, project, "main", int(mustInt(t, n)), "git-sha=abc", "url=http://x/?a=b")

	if got := found(t, "--project", project, "--branch", "main"); !sameList(got, []string{fmt.Sprintf("%s\tmain\t1\t%s", project, id)}) {
		t.Errorf("search found %q", got)
	}
	// merge-data answers with the build it was called for
	code, stdout, stderr := bruh("build", "merge-data", "-o", "json", "--id", id, "--data", "qa=passed")
	var merged struct {
		ID   int64 `json:"id"`
		Data map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &merged); err != nil || code != 0 || stderr != "" || fmt.Sprint(merged.ID) != id ||
		merged.Data["git-sha"] != "abc" {
		t.Fatalf("merge-data: got code %d, stdout %q, stderr %q, error %v", code, stdout, stderr, err)
	}
	if got := found(t, "--project", project, "--data", "git-sha=abc"); len(got) != 1 {
		t.Errorf("search by the registered data found %q", got)
	}
	// the = in a value survived the round trip
	if got := found(t, "--project", project, "--data", "url=http://x/?a=b"); len(got) != 1 {
		t.Errorf("search by data with = in its value found %q", got)
	}
}

func TestRegisteringABuildTwiceIsRefused(t *testing.T) {
	project := itest.Name("t")
	register(t, project, "main", 1)

	code, stdout, stderr := bruh("build", "register", "--project", project, "--branch", "main", "--build-number", "1")

	if code != cli.ExitRefused || stdout != "" || !strings.HasPrefix(stderr, "bruh: ") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	t.Logf("stderr: %s", stderr)
}

func TestRegisterAsJSON(t *testing.T) {
	project := itest.Name("t")

	code, stdout, stderr := bruh("build", "register", "-o", "json", "--project", project, "--branch", "main", "--build-number", "5",
		"--data", "a=b")

	var build struct {
		ID          int64 `json:"id"`
		Project     string
		BuildNumber int64
		Data        map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &build); err != nil || code != 0 || stderr != "" ||
		build.ID == 0 || build.Project != project || build.BuildNumber != 5 || len(build.Data) != 1 || build.Data["a"] != "b" {
		t.Errorf("got code %d, stdout %q, stderr %q, error %v", code, stdout, stderr, err)
	}
}

func TestRegisterAndMergeDataFromFiles(t *testing.T) {
	project := itest.Name("t")
	dir := t.TempDir()
	buildFile := filepath.Join(dir, "build.json")
	dataFile := filepath.Join(dir, "data.json")
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(buildFile, fmt.Sprintf(`{"project":%q,"branch":"main","buildNumber":3,"data":{"git-sha":"abc","tests":{"passed":120,"failed":0}}}`, project))
	write(dataFile, `{"qa":"passed","tests":{"passed":120,"failed":0}}`)

	code, id, stderr := bruh("build", "register", "--file", buildFile)
	if code != 0 || stderr != "" || id == "" {
		t.Fatalf("register: got code %d, stdout %q, stderr %q", code, id, stderr)
	}
	code, stdout, stderr := bruh("build", "merge-data", "--project", project, "--branch", "main", "--build-number", "3", "--data-file", dataFile)
	if code != 0 || stdout != id || stderr != "" {
		t.Fatalf("merge-data: got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, id)
	}
	// the data of the file is found again, at any depth
	if got := found(t, "--project", project, "--data-json", `{"tests":{"passed":120}}`); len(got) != 1 {
		t.Errorf("search by nested data found %q", got)
	}
	if got := found(t, "--project", project, "--data", "git-sha=abc"); len(got) != 1 {
		t.Errorf("search by the registered data found %q", got)
	}
}

func TestMergeDataFindsTheBuildByProjectBranchAndNumber(t *testing.T) {
	project := itest.Name("t")
	for n := 1; n <= 3; n++ {
		register(t, project, "main", n)
	}
	id := register(t, project, "release/1.0", 2)

	// number 2 exists on both branches; the build of release/1.0 is the one merged into
	code, stdout, stderr := bruh("build", "merge-data", "--project", project, "--branch", "release/1.0", "--build-number", "2", "--data", "qa=passed")

	if code != 0 || stdout != id+"\n" || stderr != "" {
		t.Fatalf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, id)
	}

	code, stdout, stderr = bruh("build", "merge-data", "--project", project, "--branch", "main", "--build-number", "9", "--data", "qa=passed")
	if want := fmt.Sprintf("bruh: no build 9 of project %q, branch \"main\"\n", project); code != cli.ExitRefused || stdout != "" || stderr != want {
		t.Errorf("no match: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestMergeDataOfAnUnknownIDIsRefused(t *testing.T) {
	code, stdout, stderr := bruh("build", "merge-data", "--id", "999999999", "--data", "qa=passed")

	if code != cli.ExitRefused || stdout != "" || !strings.HasPrefix(stderr, "bruh: ") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestSearchFiltersSortsAndLimits(t *testing.T) {
	project := itest.Name("t")
	for n := 1; n <= 5; n++ {
		register(t, project, "main", n)
	}
	register(t, project, "other", 7)
	in := []string{"--project", project, "--branch", "main"}
	with := func(extra ...string) []string { return append(append([]string{}, in...), extra...) }

	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"latest first", with(), []string{"5", "4", "3", "2", "1"}},
		{"ascending", with("--order", "asc"), []string{"1", "2", "3", "4", "5"}},
		{"from and to are inclusive", with("--from", "2", "--to", "4"), []string{"4", "3", "2"}},
		{"from only", with("--from", "5"), []string{"5"}},
		{"to only", with("--to", "1"), []string{"1"}},
		{"limit", with("--limit", "2"), []string{"5", "4"}},
		{"limit 1 is the latest", with("--limit", "1"), []string{"5"}},
		{"another branch", []string{"--project", project, "--branch", "other"}, []string{"7"}},
		{"all branches of the project", []string{"--project", project, "--order", "asc", "--sort", "buildNumber"}, []string{"1", "2", "3", "4", "5", "7"}},
		{"nothing", with("--from", "10"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := numbers(t, found(t, tt.args...)); !sameList(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// A search with several data pairs finds the builds whose data contains ALL of them, at any depth.
func TestSearchByDataMatchesBuildsThatContainAllOfIt(t *testing.T) {
	project := itest.Name("t")
	register(t, project, "main", 1, "qa=passed")
	register(t, project, "main", 2, "env=prod")
	register(t, project, "main", 3, "qa=passed", "env=prod")
	register(t, project, "main", 4, "qa=failed")
	register(t, project, "main", 5)
	code, _, stderr := bruh("build", "register", "--project", project, "--branch", "main", "--build-number", "6",
		"--data-json", `{"qa":"passed","tests":{"passed":120,"failed":0}}`)
	if code != 0 || stderr != "" {
		t.Fatalf("register: got code %d, stderr %q", code, stderr)
	}

	one := numbers(t, found(t, "--project", project, "--data", "qa=passed"))
	both := numbers(t, found(t, "--project", project, "--data", "qa=passed", "--data", "env=prod"))
	latest := numbers(t, found(t, "--project", project, "--data", "qa=passed", "--limit", "1"))
	nested := numbers(t, found(t, "--project", project, "--data-json", `{"tests":{"passed":120}}`))

	if !sameList(one, []string{"6", "3", "1"}) || !sameList(both, []string{"3"}) || !sameList(latest, []string{"6"}) || !sameList(nested, []string{"6"}) {
		t.Errorf("got %v, %v, %v and %v", one, both, latest, nested)
	}
}

func TestSearchAllFetchesEveryPageAgainstTheRealAPI(t *testing.T) {
	project := itest.Name("t")
	const total = 105 // more than one page of the 100 that --all fetches
	for n := 1; n <= total; n++ {
		register(t, project, "main", n)
	}

	all := numbers(t, found(t, "--project", project, "--all"))
	limited := found(t, "--project", project)
	code, stdout, stderr := bruh("build", "search", "-o", "json", "--project", project, "--all")

	if len(all) != total || all[0] != "105" || all[total-1] != "1" {
		t.Errorf("--all found %d builds, from %q to %q", len(all), all[0], all[len(all)-1])
	}
	if len(limited) != 10 {
		t.Errorf("the default limit found %d builds", len(limited))
	}
	var array []struct{ BuildNumber int64 }
	if err := json.Unmarshal([]byte(stdout), &array); err != nil || code != 0 || stderr != "" || len(array) != total {
		t.Errorf("-o json: got code %d, %d builds, stderr %q, error %v", code, len(array), stderr, err)
	}
}

func TestSearchFromAFileAndAsJSON(t *testing.T) {
	project := itest.Name("t")
	for n := 1; n <= 3; n++ {
		register(t, project, "main", n)
	}
	file := filepath.Join(t.TempDir(), "search.json")
	if err := os.WriteFile(file, []byte(fmt.Sprintf(`{"project":%q,"sortDirection":"ASC","pageSize":2,"page":1}`, project)), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := numbers(t, found(t, "--file", file)); !sameList(got, []string{"3"}) {
		t.Errorf("--file found %v", got)
	}
	code, stdout, _ := bruh("build", "search", "-o", "json", "--project", project, "--from", "9")
	if code != 0 || stdout != "[]\n" {
		t.Errorf("an empty result: got code %d, stdout %q", code, stdout)
	}
}

func bruhOutput(t *testing.T, args ...string) string {
	t.Helper()
	code, stdout, stderr := bruh(args...)
	if code != 0 || stderr != "" {
		t.Fatalf("bruh %s: got code %d, stdout %q, stderr %q", strings.Join(args, " "), code, stdout, stderr)
	}
	return strings.TrimSuffix(stdout, "\n")
}

func mustInt(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
