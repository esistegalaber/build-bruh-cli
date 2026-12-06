//go:build integration

package cli_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
	"github.com/esistegalaber/build-bruh-cli/internal/cli"
	"github.com/esistegalaber/build-bruh-cli/internal/itest"
)

// depAPIClient is the generated client, for the data a test needs that no command creates (yet).
func depAPIClient(t *testing.T) *api.ClientWithResponses {
	t.Helper()
	client, err := api.NewClientWithResponses(itest.URL(), withTeamToken())
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// withTeamToken makes the generated client send the token of the Team the harness made, as bruh does.
func withTeamToken() api.ClientOption {
	return api.WithRequestEditorFn(func(_ context.Context, req *http.Request) error {
		req.Header.Set("Authorization", "Bearer "+itest.Token())
		return nil
	})
}

// depRegisterBuild creates a build through the API and returns it, with its id.
func depRegisterBuild(t *testing.T, client *api.ClientWithResponses, project, branch string, number int64) api.IBuild {
	t.Helper()
	resp, err := client.CreateBuildWithResponse(context.Background(), api.IBuild{Project: project, Branch: branch, BuildNumber: number})
	if err != nil || resp.JSON200 == nil || resp.JSON200.Id == nil {
		t.Fatalf("create build %s/%s#%d: %v, %s", project, branch, number, err, resp.Body)
	}
	return *resp.JSON200
}

// depBruhStdin runs bruh with the text on its stdin.
func depBruhStdin(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(stdin); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() {
		os.Stdin = old
		_ = r.Close()
	}()
	return bruh(args...)
}

// A pipeline resolves a build set, records the builds as a deployment, reads them back, redeploys them to another
// server and merges data into them. The build set itself is created through the API: no command saves one.
func TestDeploymentsAgainstARealAPI(t *testing.T) {
	client := depAPIClient(t)
	backend, frontend := itest.Name("backend"), itest.Name("frontend")
	depRegisterBuild(t, client, backend, "main", 1)
	latestBackend := depRegisterBuild(t, client, backend, "main", 2)
	latestFrontend := depRegisterBuild(t, client, frontend, "main", 7)
	buildSet := itest.Name("set")
	templates := []api.IBuildTemplate{
		{Project: &backend, Branch: depPtr("main")},
		{Project: &frontend, Branch: depPtr("main")},
	}
	saved, err := client.SaveBuildSetWithResponse(context.Background(), api.IBuildSetTemplate{Name: &buildSet, BuildTemplates: &templates})
	if err != nil || saved.JSON200 == nil {
		t.Fatalf("save build set: %v, %s", err, saved.Body)
	}
	// resolve with bruh, as a pipeline does, and keep its JSON for record
	code, resolvedJSON, stderr := bruh("build-set", "resolve", "--name", buildSet, "-o", "json")
	if code != 0 || stderr != "" {
		t.Fatalf("resolve: got code %d, stdout %q, stderr %q", code, resolvedJSON, stderr)
	}
	staging, prod := itest.Name("staging"), itest.Name("prod")
	lines := fmt.Sprintf("%s\tmain\t2\t%d\n%s\tmain\t7\t%d\n", backend, *latestBackend.Id, frontend, *latestFrontend.Id)

	// resolve -> record
	code, stdout, stderr := depBruhStdin(t, resolvedJSON, "deployment", "record", "--server", staging, "--builds-from", "-", "--data", "triggered-by=itest")
	if code != 0 || stderr != "" {
		t.Fatalf("record: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	stagingID, err := strconv.ParseInt(strings.TrimSpace(stdout), 10, 64)
	if err != nil || stdout != strconv.FormatInt(stagingID, 10)+"\n" {
		t.Fatalf("record printed %q, not a deployment id", stdout)
	}

	// current
	code, stdout, stderr = bruh("deployment", "current", "--server", staging)
	if code != 0 || stdout != lines || stderr != "" {
		t.Fatalf("current: got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, lines)
	}
	code, currentJSON, stderr := bruh("deployment", "current", "--server", staging, "-o", "json")
	var current struct {
		ID         *int64            `json:"id"`
		DeployedAt *string           `json:"deployedAt"`
		Data       map[string]any    `json:"data"`
		Builds     []json.RawMessage `json:"builds"`
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(currentJSON), &current) != nil ||
		current.ID == nil || *current.ID != stagingID || current.DeployedAt == nil ||
		len(current.Data) != 1 || current.Data["triggered-by"] != "itest" || len(current.Builds) != 2 {
		t.Fatalf("current -o json: got code %d, stdout %q, stderr %q", code, currentJSON, stderr)
	}

	// redeploy what is on staging to prod, through a pipe
	code, stdout, stderr = depBruhStdin(t, currentJSON, "deployment", "record", "--server", prod, "--builds-from", "-")
	prodID, perr := strconv.ParseInt(strings.TrimSpace(stdout), 10, 64)
	if code != 0 || stderr != "" || perr != nil || prodID == stagingID {
		t.Fatalf("redeploy: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = bruh("deployment", "current", "--server", prod)
	if code != 0 || stdout != lines || stderr != "" {
		t.Fatalf("current of prod: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// merge-data, by server and by id
	code, stdout, stderr = bruh("deployment", "merge-data", "--server", staging, "--data", "qa=passed", "--data", "suite=smoke")
	if code != 0 || stdout != fmt.Sprintf("%d\n", stagingID) || stderr != "" {
		t.Fatalf("merge-data --server: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = bruh("deployment", "merge-data", "--id", strconv.FormatInt(prodID, 10), "--data-json", `{"env":"prod","tests":{"passed":120}}`, "-o", "json")
	var labelled api.IDeployment
	if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &labelled) != nil || labelled.Id == nil || *labelled.Id != prodID {
		t.Fatalf("merge-data --id: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	got, err := client.GetBuildWithResponse(context.Background(), *latestBackend.Id)
	// the build is still there, and the data given to the deployment is kept
	if err != nil || got.JSON200 == nil || got.JSON200.Id == nil || *got.JSON200.Id != *latestBackend.Id {
		t.Fatalf("get build: %v, %s", err, got.Body)
	}
}

func TestRecordOnlyTheBuildIDsOfTheFlags(t *testing.T) {
	client := depAPIClient(t)
	project, server := itest.Name("t"), itest.Name("server")
	build := depRegisterBuild(t, client, project, "main", 1)
	id := strconv.FormatInt(*build.Id, 10)

	code, stdout, stderr := bruh("deployment", "record", "--server", server, "--build-id", id, "--build-id", id)
	if code != 0 || stderr != "" || stdout == "" {
		t.Fatalf("record: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = bruh("deployment", "current", "--server", server)
	if want := project + "\tmain\t1\t" + id + "\n"; code != 0 || stdout != want || stderr != "" {
		t.Errorf("current: got code %d, stdout %q, stderr %q; want %q", code, stdout, stderr, want)
	}
}

func TestRecordNamesBuildIDsTheAPISkips(t *testing.T) {
	client := depAPIClient(t)
	build := depRegisterBuild(t, client, itest.Name("t"), "main", 1)
	id := strconv.FormatInt(*build.Id, 10)
	const unknown = "987654321"
	warning := "bruh: warning: build " + unknown + " not found, not recorded\n"
	failure := "bruh: build " + unknown + " not found, not recorded\n"

	code, stdout, stderr := bruh("deployment", "record", "--server", itest.Name("server"), "--build-id", id, "--build-id", unknown)
	if code != 0 || stdout == "" || stderr != warning {
		t.Errorf("without --require-all: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	server := itest.Name("server")
	code, stdout, stderr = bruh("deployment", "record", "--server", server, "--build-id", id, "--build-id", unknown, "--require-all")
	if code != cli.ExitRefused || stdout != "" || stderr != failure {
		t.Errorf("with --require-all: got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	// the deployment is recorded either way
	if code, stdout, _ = bruh("deployment", "current", "--server", server); code != 0 || stdout == "" {
		t.Errorf("current after --require-all: got code %d, stdout %q", code, stdout)
	}
}

func TestRecordAWholeDeploymentFromAFile(t *testing.T) {
	client := depAPIClient(t)
	build := depRegisterBuild(t, client, itest.Name("t"), "main", 1)
	server := itest.Name("server")
	body := fmt.Sprintf(`{"serverName":%q,"builds":[{"id":%d}],"data":{"k":"v"}}`, server, *build.Id)

	code, stdout, stderr := depBruhStdin(t, body, "deployment", "record", "--file", "-", "-o", "json")

	var recorded api.IDeployment
	if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &recorded) != nil || recorded.Id == nil ||
		recorded.ServerName == nil || *recorded.ServerName != server || recorded.Builds == nil || len(*recorded.Builds) != 1 ||
		!strings.Contains(stdout, `"k": "v"`) {
		t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestADeploymentCommandAgainstARealAPIRefusesWhatIsUnknown(t *testing.T) {
	for name, args := range map[string][]string{
		"current":                  {"deployment", "current", "--server", itest.Name("nobody")},
		"merge-data by server":     {"deployment", "merge-data", "--server", itest.Name("nobody"), "--data", "a=b"},
		"merge-data by unknown id": {"deployment", "merge-data", "--id", "987654321", "--data", "a=b"},
	} {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := bruh(args...)

			if code != cli.ExitRefused || stdout != "" || !strings.HasPrefix(stderr, "bruh: ") || strings.Count(stderr, "\n") != 1 {
				t.Errorf("got code %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			t.Logf("stderr: %s", stderr)
		})
	}
}

func depPtr[T any](v T) *T { return &v }
