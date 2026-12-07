package cli

import (
	"encoding/json"
	"testing"
)

// toJSON is v as JSON text.
func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TC1: dots in --data keys nest, keys without dots stay at the top.
func TestDataPairsWithDotsSendNestedData(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, mergedBuild })

	code, stdout, stderr := bruh(t, "build", "merge-data", "--url", srv.URL, "--id", "1",
		"--data", "a.b=x", "--data", "a.c=y", "--data", "d=z")

	c := calls()
	if code != 0 || stdout != "42\n" || stderr != "" || len(c) != 1 {
		t.Fatalf("got code %d, stdout %q, stderr %q, calls %v", code, stdout, stderr, c)
	}
	if want := `{"a":{"b":"x","c":"y"},"d":"z"}`; !jsonEqual(t, c[0].body, want) {
		t.Errorf("sent %s, want %s", c[0].body, want)
	}
}

// TC2: every command that takes --data nests a dotted key.
func TestEveryDataCommandNestsDottedKeys(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		answer     string
		bodyIsData bool // merge-data sends the data as the whole body, the others in "data"
	}{
		{"build register", []string{"build", "register", "--project", "p", "--branch", "b", "--build-number", "1"}, registered, false},
		{"build search", []string{"build", "search"}, `{"data":[],"hasNext":false}`, false},
		{"deployment record", []string{"deployment", "record", "--server", "s", "--build-id", "1"}, depTwoBuilds, false},
		{"deployment merge-data", []string{"deployment", "merge-data", "--id", "7"}, `{"id":7,"serverName":"s"}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, calls := route(t, func(call) (int, string) { return 200, tt.answer })

			code, _, stderr := bruh(t, append(append([]string{}, tt.args...), "--url", srv.URL, "--data", "git.sha=x")...)

			c := calls()
			if code != 0 || len(c) != 1 {
				t.Fatalf("got code %d, stderr %q, calls %v", code, stderr, c)
			}
			var got any = sentJSON(t, c[0])
			if !tt.bodyIsData {
				got, _ = sentData(t, c[0])
			}
			if gotJSON, want := toJSON(t, got), `{"git":{"sha":"x"}}`; !jsonEqual(t, gotJSON, want) {
				t.Errorf("sent data %s in %s, want %s", gotJSON, c[0].body, want)
			}
		})
	}
}

// TC3: a template's data. fields nest the same way.
func TestTemplateDataFieldsWithDotsSendNestedData(t *testing.T) {
	api := serveBuildSets(t, resolvedSet, "")

	code, _, stderr := bruh(t, "build-set", "verify", "--url", api.srv.URL,
		"--template", "project=backend,branch=main,data.git.sha=x,data.qa=passed")

	if code != 0 || stderr != "" {
		t.Fatalf("got code %d, stderr %q", code, stderr)
	}
	body, want := api.bodies["POST /api/v1/build-sets/verify"], `[{"project":"backend","branch":"main","data":{"git":{"sha":"x"},"qa":"passed"}}]`
	if !jsonEqual(t, body, want) {
		t.Errorf("sent %s, want %s", body, want)
	}
}

// TC4: values stay strings, also when they look like numbers.
func TestDottedDataValuesStayStrings(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, mergedBuild })

	code, _, stderr := bruh(t, "build", "merge-data", "--url", srv.URL, "--id", "1", "--data", "tests.passed=120")

	c := calls()
	if code != 0 || len(c) != 1 {
		t.Fatalf("got code %d, stderr %q, calls %v", code, stderr, c)
	}
	if want := `{"tests":{"passed":"120"}}`; !jsonEqual(t, c[0].body, want) {
		t.Errorf("sent %s, want %s", c[0].body, want)
	}
}

// conflictingDataPairs are the data pairs that exit 2: a path that is a value and an object (either order), a path
// twice and an empty segment.
var conflictingDataPairs = []struct {
	name  string
	pairs []string
}{
	{"a value, then an object below it", []string{"a=x", "a.b=y"}},
	{"an object, then a value at its path", []string{"a.b=y", "a=x"}},
	{"the same path twice", []string{"a.b=x", "a.b=y"}},
	{"a leading dot", []string{".a=x"}},
	{"a trailing dot", []string{"a.=x"}},
	{"an empty segment in the middle", []string{"a..b=x"}},
}

// TC5: conflicts, repeats and empty segments in --data exit 2 with one line, on every command that takes data.
func TestConflictingDottedDataExitsWithTwoAndSendsNoRequest(t *testing.T) {
	for _, command := range dataCommands {
		for _, tt := range conflictingDataPairs {
			t.Run(command.name+": "+tt.name, func(t *testing.T) {
				var extra []string
				for _, pair := range tt.pairs {
					extra = append(extra, "--data", pair)
				}
				assertUsageErrorWithoutRequest(t, command.args, extra)
			})
		}
	}
}

// TC5: the same in a template's data. fields.
func TestConflictingDottedTemplateDataExitsWithTwoAndSendsNoRequest(t *testing.T) {
	for _, tt := range conflictingDataPairs {
		t.Run(tt.name, func(t *testing.T) {
			template := "project=p,branch=b"
			for _, pair := range tt.pairs {
				template += ",data." + pair
			}
			assertUsageErrorWithoutRequest(t, []string{"build-set", "verify"}, []string{"--template", template})
		})
	}
}

// TC6 (guard): keys without a dot stay flat, and a value is split off at the first '='.
func TestDataPairsWithoutDotsStayFlat(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, mergedBuild })

	code, _, stderr := bruh(t, "build", "merge-data", "--url", srv.URL, "--id", "1",
		"--data", "qa=passed", "--data", "url=http://x?a=b")

	c := calls()
	if code != 0 || len(c) != 1 {
		t.Fatalf("got code %d, stderr %q, calls %v", code, stderr, c)
	}
	if want := `{"qa":"passed","url":"http://x?a=b"}`; !jsonEqual(t, c[0].body, want) {
		t.Errorf("sent %s, want %s", c[0].body, want)
	}
}
