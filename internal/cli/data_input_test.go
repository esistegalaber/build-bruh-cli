package cli

import (
	"strings"
	"testing"
)

// Numbers in --data-json keep their exact text: 1.10 isn't turned into 1.1, a big integer isn't rounded.
func TestDataJSONKeepsNumbersExactly(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, registered })
	const data = `{"version":1.10,"big":12345678901234567890}`

	code, _, stderr := bruh(t, "build", "register", "--url", srv.URL, "--project", "p", "--branch", "b", "--build-number", "1", "--data-json", data)

	c := calls()
	if code != 0 || len(c) != 1 || !strings.Contains(c[0].body, `"version":1.10`) || !strings.Contains(c[0].body, `"big":12345678901234567890`) {
		t.Errorf("got code %d, stderr %q, calls %v", code, stderr, c)
	}
}

// Data input that can't be read or isn't a JSON object is a usage error with one line, and nothing is sent.
func TestUnreadableOrNonObjectDataInputIsAUsageError(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"a missing file", []string{"--data-file", "/no/such/dir/data.json"}, "cannot read --data-file"},
		{"an empty --data-json", []string{"--data-json", ""}, "must hold a JSON object"},
		{"null", []string{"--data-json", "null"}, "must hold a JSON object"},
		{"a string", []string{"--data-json", `"x"`}, "must hold a JSON object"},
		{"two objects", []string{"--data-json", "{} {}"}, "more than one value"},
		{"broken JSON in a file", []string{"--data-file", writeFile(t, "{\n\"a\":")}, "invalid JSON in --data-file"},
		{"all three flags", []string{"--data", "a=1", "--data-json", "{}", "--data-file", "-"}, "can't be combined"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, calls := route(t, func(call) (int, string) { return 200, `{}` })

			code, stdout, stderr := bruh(t, append([]string{"build", "search", "--url", srv.URL}, tt.args...)...)

			if code != ExitUsage || stdout != "" || !strings.Contains(stderr, tt.want) || strings.Count(strings.TrimSuffix(stderr, "\n"), "\n") > 1 {
				t.Errorf("got code %d, stdout %q, stderr %q; want exit 2 and %q", code, stdout, stderr, tt.want)
			}
			if c := calls(); len(c) != 0 {
				t.Errorf("requests were sent: %v", c)
			}
		})
	}
}

// An empty data object merges nothing, which is as much a usage error as no data at all.
func TestMergeDataWithAnEmptyObjectIsAUsageError(t *testing.T) {
	assertUsageErrorWithoutRequest(t, []string{"build", "merge-data", "--id", "4"}, []string{"--data-json", "{}"})
}

// A key with dots is taken literally, and a value may contain '='.
func TestDataPairsTakeTheKeyLiterallyAndSplitAtTheFirstEquals(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 200, mergedBuild })

	code, _, stderr := bruh(t, "build", "merge-data", "--url", srv.URL, "--id", "4", "--data", "git.sha=a=b")

	c := calls()
	if code != 0 || len(c) != 1 || !jsonEqual(t, c[0].body, `{"git.sha":"a=b"}`) {
		t.Errorf("got code %d, stderr %q, calls %v", code, stderr, c)
	}
}
