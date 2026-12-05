package cli

import (
	"strings"
	"testing"
)

const conflictBody = `{"key":"conflict","description":"Conflict","message":"The data was changed at the same time"}`

// TC1: a conflict 409 is retried once, silently, with the same request.
func TestMergeDataRetriesOnceAfterAConflict(t *testing.T) {
	n := 0
	srv, calls := route(t, func(call) (int, string) {
		n++
		if n == 1 {
			return 409, conflictBody
		}
		return 200, mergedBuild
	})

	code, stdout, stderr := bruh(t, "build", "merge-data", "--url", srv.URL, "--id", "42", "--data", "qa=passed")

	if code != 0 || stdout != "42\n" || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	c := calls()
	if len(c) != 2 {
		t.Fatalf("got %d requests, want 2: %v", len(c), c)
	}
	for _, each := range c {
		if each.method != "POST" || each.path != "/api/v1/builds/merge-data/42" {
			t.Errorf("called %s %s", each.method, each.path)
		}
	}
	if c[0].body == "" || c[0].body != c[1].body {
		t.Errorf("the retry sent %q, the first request %q; want the same body", c[1].body, c[0].body)
	}
}

// TC2: a second conflict fails the command as unavailable (3), with the API's message.
func TestMergeDataFailsWithThreeAfterASecondConflict(t *testing.T) {
	srv, calls := route(t, func(call) (int, string) { return 409, conflictBody })

	code, stdout, stderr := bruh(t, "build", "merge-data", "--url", srv.URL, "--id", "42", "--data", "qa=passed")

	if code != ExitUnavailable || stdout != "" || !strings.HasPrefix(stderr, "bruh: ") ||
		!strings.Contains(stderr, "The data was changed at the same time") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := len(calls()); got != 2 {
		t.Errorf("got %d requests, want 2", got)
	}
}

// TC3: only a 409 with the key conflict is retried; every other answer is handled as before, after one request.
func TestOnlyAConflictIsRetried(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		code   int
	}{
		{"409 with another key", 409, `{"key":"invalid-request","description":"Invalid request","message":"nope"}`, ExitRefused},
		{"409 without a JSON body", 409, "<h1>Conflict</h1>", ExitRefused},
		{"400", 400, `{"key":"invalid-request","message":"bad data"}`, ExitRefused},
		{"404", 404, `{"key":"not-found","message":"No such build"}`, ExitRefused},
		{"500", 500, `{"message":"boom"}`, ExitUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, calls := route(t, func(call) (int, string) { return tt.status, tt.body })

			code, stdout, stderr := bruh(t, "build", "merge-data", "--url", srv.URL, "--id", "42", "--data", "qa=passed")

			if code != tt.code || stdout != "" || !strings.HasPrefix(stderr, "bruh: ") {
				t.Errorf("got code %d, stdout %q, stderr %q; want code %d", code, stdout, stderr, tt.code)
			}
			if got := len(calls()); got != 1 {
				t.Errorf("got %d requests, want 1", got)
			}
		})
	}
}

// TC4: every command gets the retry; build-number next prints the number of the second answer.
func TestBuildNumberNextRetriesAfterAConflict(t *testing.T) {
	n := 0
	srv, calls := route(t, func(call) (int, string) {
		n++
		if n == 1 {
			return 409, conflictBody
		}
		return 200, `{"project":"backend","branch":"main","number":12}`
	})

	code, stdout, stderr := bruh(t, "build-number", "next", "--url", srv.URL, "--project", "backend", "--branch", "main")

	if code != 0 || stdout != "12\n" || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := len(calls()); got != 2 {
		t.Errorf("got %d requests, want 2", got)
	}
}
