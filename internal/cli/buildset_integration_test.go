//go:build integration

package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
	"github.com/esistegalaber/build-bruh-cli/internal/cli"
	"github.com/esistegalaber/build-bruh-cli/internal/itest"
)

// registerBuild registers a build with bruh and returns it with its id.
func registerBuild(t *testing.T, project, branch string, number int64, data map[string]any) api.IBuild {
	t.Helper()
	args := []string{"build", "register", "-o", "json", "--project", project, "--branch", branch, "--build-number", fmt.Sprint(number)}
	if len(data) > 0 {
		encoded, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		args = append(args, "--data-json", string(encoded))
	}
	code, stdout, stderr := bruh(args...)
	var build api.IBuild
	if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &build) != nil || build.Id == nil {
		t.Fatalf("cannot register the build %s/%s #%d: got code %d, stdout %q, stderr %q", project, branch, number, code, stdout, stderr)
	}
	return build
}

// saveBuildSet saves a build set through the API: no command does. The templates are JSON objects, so that they
// can carry data.
func saveBuildSet(t *testing.T, name string, templates ...map[string]any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"name": name, "buildTemplates": templates})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, itest.URL()+"/api/v1/build-sets", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+itest.Token())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("cannot save the build set %s: %v", name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cannot save the build set %s: %s", name, resp.Status)
	}
}

func template(project, branch string, number *int64, data map[string]any) map[string]any {
	t := map[string]any{"project": project, "branch": branch}
	if number != nil {
		t["buildNumber"] = *number
	}
	if len(data) > 0 {
		t["data"] = data
	}
	return t
}

func line(b api.IBuild) string {
	return fmt.Sprintf("%s\t%s\t%d\t%d\n", b.Project, b.Branch, b.BuildNumber, *b.Id)
}

func TestResolveABuildSetAgainstARealAPI(t *testing.T) {
	backend, ui, docs := itest.Name("t-backend"), itest.Name("t-ui"), itest.Name("t-docs")
	registerBuild(t, backend, "main", 1, map[string]any{"qa": "passed"})
	latestBackend := registerBuild(t, backend, "main", 2, map[string]any{"qa": "passed"})
	registerBuild(t, backend, "main", 3, nil)
	pinned := registerBuild(t, ui, "main", 1, nil)
	registerBuild(t, ui, "main", 2, nil)
	one := int64(1)
	set := itest.Name("set")
	saveBuildSet(t, set,
		template(backend, "main", nil, map[string]any{"qa": "passed"}),
		template(ui, "main", &one, nil))

	code, stdout, stderr := bruh("build-set", "resolve", "--name", set)

	// sorted by project: "t-backend-..." before "t-ui-..."
	if want := line(latestBackend) + line(pinned); code != 0 || stdout != want || stderr != "" {
		t.Errorf("got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}

	code, stdout, stderr = bruh("build-set", "resolve", "--name", set, "-o", "json")
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "[\n  {") || !strings.Contains(stdout, `"buildNumber": 2`) ||
		strings.Index(stdout, backend) > strings.Index(stdout, ui) {
		t.Errorf("json: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// a template that matches no build is named, and --require-all turns it into a failure
	set = itest.Name("set")
	saveBuildSet(t, set,
		template(backend, "main", nil, map[string]any{"qa": "passed"}),
		template(docs, "main", nil, nil))
	wantWarning := "bruh: warning: no build matches the template for project " + docs + "\n"
	code, stdout, stderr = bruh("build-set", "resolve", "--name", set)
	if code != 0 || stdout != line(latestBackend) || stderr != wantWarning {
		t.Errorf("warning: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = bruh("build-set", "resolve", "--name", set, "--require-all")
	if wantError := "bruh: no build matches the template for project " + docs + "\n"; code != cli.ExitRefused || stdout != "" || stderr != wantError {
		t.Errorf("--require-all: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestResolveAnUnknownBuildSetAgainstARealAPI(t *testing.T) {
	code, stdout, stderr := bruh("build-set", "resolve", "--name", itest.Name("nope"))

	if code != cli.ExitRefused || stdout != "" || !strings.HasPrefix(stderr, "bruh: ") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	t.Logf("stderr: %s", stderr)
}

func TestVerifyTemplatesAgainstARealAPI(t *testing.T) {
	backend, docs := itest.Name("t-backend"), itest.Name("t-docs")
	registerBuild(t, backend, "release/1.0", 1, map[string]any{"qa": "passed", "image": "reg/app:1=x"})
	latest := registerBuild(t, backend, "release/1.0", 2, map[string]any{"qa": "passed", "image": "reg/app:2=x"})
	registerBuild(t, backend, "release/1.0", 3, map[string]any{"qa": "failed"})

	code, stdout, stderr := bruh("build-set", "verify", "--template", "project="+backend+",branch=release/1.0,data.qa=passed")
	if code != 0 || stdout != line(latest) || stderr != "" {
		t.Errorf("latest: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// a data value with "=" splits at the first one
	code, stdout, stderr = bruh("build-set", "verify", "--template", "project="+backend+",branch=release/1.0,data.image=reg/app:2=x")
	if code != 0 || stdout != line(latest) || stderr != "" {
		t.Errorf("data with =: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// a pinned number that doesn't exist, and a project that doesn't exist
	code, stdout, stderr = bruh("build-set", "verify",
		"--template", "project="+backend+",branch=release/1.0,build-number=2",
		"--template", "project="+docs+",branch=main")
	wantWarning := "bruh: warning: no build matches the template for project " + docs + "\n"
	if code != 0 || stdout != line(latest) || stderr != wantWarning {
		t.Errorf("missing: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = bruh("build-set", "verify", "--require-all",
		"--template", "project="+backend+",branch=release/1.0",
		"--template", "project="+docs+",branch=main")
	if wantError := "bruh: no build matches the template for project " + docs + "\n"; code != cli.ExitRefused || stdout != "" || stderr != wantError {
		t.Errorf("--require-all: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	code, stdout, stderr = bruh("build-set", "verify", "-o", "json", "--template", "project="+backend+",branch=release/1.0,build-number=2")
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "[\n  {") || !strings.Contains(stdout, `"buildNumber": 2`) {
		t.Errorf("json: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
