package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	contract  = "openapi: 3.0.3\n"
	generated = "package api\n"
)

// newTool builds a tool on a temporary repository whose contract copy and client are the given contents
// (nil: the file doesn't exist). The fake server answers with remote (status 200) or the given status.
func newTool(t *testing.T, copy, client *string, status int, remote string) (*tool, *httptest.Server, *string) {
	t.Helper()
	root := t.TempDir()
	write := func(path string, content *string) {
		if content == nil {
			return
		}
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(*content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(specFile, copy)
	write(filepath.Join(apiDir, clientFile), client)

	requested := new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requested = r.URL.Path
		if status != http.StatusOK {
			http.Error(w, "nope", status)
			return
		}
		_, _ = w.Write([]byte(remote))
	}))
	t.Cleanup(srv.Close)

	return &tool{
		root:    root,
		baseURL: srv.URL,
		client:  srv.Client(),
		// Stands in for oapi-codegen: "generates" the client from the copy of the contract on disk.
		generate: func(root, outDir string) error {
			spec, err := os.ReadFile(filepath.Join(root, specFile))
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(outDir, clientFile), []byte("package api\n// from "+strings.TrimSpace(string(spec))+"\n"), 0o644)
		},
		out: &bytes.Buffer{},
	}, srv, requested
}

func ptr(s string) *string { return &s }

func TestContractURL(t *testing.T) {
	const path = "/src/main/resources/openapi/build-bruh-api.yaml"
	tests := []struct{ ref, want string }{
		{"", "https://example.test/api/main" + path},
		{"main", "https://example.test/api/main" + path},
		{"5-feature/x", "https://example.test/api/5-feature/x" + path},
		{"v1.2.3", "https://example.test/api/v1.2.3" + path},
	}
	for _, tt := range tests {
		if got := contractURL("https://example.test/api", tt.ref); got != tt.want {
			t.Errorf("contractURL(%q) = %q, want %q", tt.ref, got, tt.want)
		}
	}
}

func TestFetchUsesRefFromTool(t *testing.T) {
	tl, _, requested := newTool(t, nil, nil, http.StatusOK, contract)
	tl.ref = "my-branch"
	got, err := tl.fetch()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != contract {
		t.Errorf("fetched %q, want %q", got, contract)
	}
	if want := "/my-branch/" + contractPath; *requested != want {
		t.Errorf("requested %q, want %q", *requested, want)
	}
}

func TestFetchNon200(t *testing.T) {
	tl, _, _ := newTool(t, nil, nil, http.StatusNotFound, "")
	tl.ref = "gone"
	_, err := tl.fetch()
	if err == nil {
		t.Fatal("expected an error for a 404")
	}
	for _, want := range []string{"404", `"gone"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestFetchUnreachable(t *testing.T) {
	tl, srv, _ := newTool(t, nil, nil, http.StatusOK, contract)
	srv.Close()
	if _, err := tl.fetch(); err == nil {
		t.Fatal("expected an error when the server is gone")
	}
}

func TestUpdateWritesCopyAndGenerates(t *testing.T) {
	tl, _, _ := newTool(t, ptr("old\n"), ptr("old client\n"), http.StatusOK, contract)
	if code := tl.run([]string{"update"}, &bytes.Buffer{}); code != 0 {
		t.Fatalf("update exited %d", code)
	}
	spec, _ := os.ReadFile(filepath.Join(tl.root, specFile))
	if string(spec) != contract {
		t.Errorf("copy is %q, want %q", spec, contract)
	}
	client, _ := os.ReadFile(filepath.Join(tl.root, apiDir, clientFile))
	if !strings.Contains(string(client), "openapi: 3.0.3") {
		t.Errorf("client not regenerated from the new copy: %q", client)
	}
	if !strings.Contains(tl.out.(*bytes.Buffer).String(), "Updated") {
		t.Errorf("no confirmation printed: %q", tl.out)
	}
}

func TestUpdateCreatesMissingCopy(t *testing.T) {
	tl, _, _ := newTool(t, nil, nil, http.StatusOK, contract)
	if err := os.MkdirAll(filepath.Join(tl.root, apiDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := tl.update(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tl.root, specFile)); err != nil {
		t.Errorf("copy not written: %v", err)
	}
}

func TestUpdateKeepsCopyWhenFetchFails(t *testing.T) {
	tl, _, _ := newTool(t, ptr("old\n"), ptr("old client\n"), http.StatusBadGateway, "")
	if code := tl.run([]string{"update"}, &bytes.Buffer{}); code != 1 {
		t.Fatalf("update exited %d, want 1", code)
	}
	spec, _ := os.ReadFile(filepath.Join(tl.root, specFile))
	if string(spec) != "old\n" {
		t.Errorf("copy overwritten despite the failed fetch: %q", spec)
	}
}

func TestUpdateGeneratorFails(t *testing.T) {
	tl, _, _ := newTool(t, nil, nil, http.StatusOK, contract)
	tl.generate = func(string, string) error { return os.ErrInvalid }
	if err := tl.update(); err == nil {
		t.Fatal("expected the generator's error")
	}
}

func TestCheckPasses(t *testing.T) {
	// The fake generator writes "package api\n// from openapi: 3.0.3\n".
	tl, _, _ := newTool(t, ptr(contract), ptr("package api\n// from openapi: 3.0.3\n"), http.StatusOK, contract)
	var errOut bytes.Buffer
	if code := tl.run([]string{"check"}, &errOut); code != 0 {
		t.Fatalf("check exited %d: %s", code, errOut.String())
	}
}

func TestCheckDetectsDifferingCopy(t *testing.T) {
	tl, _, _ := newTool(t, ptr("openapi: 3.0.3\nold: true\n"), ptr(generated), http.StatusOK, contract)
	var errOut bytes.Buffer
	if code := tl.run([]string{"check"}, &errOut); code != 1 {
		t.Fatalf("check exited %d, want 1", code)
	}
	for _, want := range []string{specFile, "differs", "update"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("message %q lacks %q", errOut.String(), want)
		}
	}
}

func TestCheckDetectsStaleClient(t *testing.T) {
	tl, _, _ := newTool(t, ptr(contract), ptr("package api\n// from something older\n"), http.StatusOK, contract)
	var errOut bytes.Buffer
	if code := tl.run([]string{"check"}, &errOut); code != 1 {
		t.Fatalf("check exited %d, want 1", code)
	}
	for _, want := range []string{clientFile, "doesn't match", "line 2", "update"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("message %q lacks %q", errOut.String(), want)
		}
	}
}

func TestCheckMissingFiles(t *testing.T) {
	tl, _, _ := newTool(t, nil, nil, http.StatusOK, contract)
	if err := tl.check(); err == nil || !strings.Contains(err.Error(), specFile) {
		t.Errorf("missing copy: got %v", err)
	}

	tl, _, _ = newTool(t, ptr(contract), nil, http.StatusOK, contract)
	if err := tl.check(); err == nil || !strings.Contains(err.Error(), clientFile) {
		t.Errorf("missing client: got %v", err)
	}
}

func TestCheckFetchAndGeneratorErrors(t *testing.T) {
	tl, _, _ := newTool(t, ptr(contract), ptr(generated), http.StatusInternalServerError, "")
	if err := tl.check(); err == nil {
		t.Error("expected an error when the fetch fails")
	}

	tl, _, _ = newTool(t, ptr(contract), ptr(generated), http.StatusOK, contract)
	tl.generate = func(string, string) error { return os.ErrInvalid }
	if err := tl.check(); err == nil {
		t.Error("expected an error when the generator fails")
	}

	// A generator that writes nothing leaves no client to compare.
	tl.generate = func(string, string) error { return nil }
	if err := tl.check(); err == nil {
		t.Error("expected an error when the generator produced no client")
	}
}

func TestRunUsage(t *testing.T) {
	tl, _, _ := newTool(t, nil, nil, http.StatusOK, contract)
	for _, args := range [][]string{nil, {"bogus"}, {"update", "extra"}} {
		var errOut bytes.Buffer
		if code := tl.run(args, &errOut); code != 2 {
			t.Errorf("run(%v) exited %d, want 2", args, code)
		}
		if !strings.Contains(errOut.String(), "usage:") {
			t.Errorf("run(%v) printed %q", args, errOut.String())
		}
	}
}

func TestFirstDifference(t *testing.T) {
	tests := []struct{ have, want, out string }{
		{"a\nb\nc", "a\nx\nc", "line 2"},
		{"a\nb", "a\nb\nc", "2 lines here, 3 expected"},
		{"a\nb\nc", "a\nb", "3 lines here, 2 expected"},
	}
	for _, tt := range tests {
		if got := firstDifference([]byte(tt.have), []byte(tt.want)); !strings.Contains(got, tt.out) {
			t.Errorf("firstDifference(%q, %q) = %q, want it to contain %q", tt.have, tt.want, got, tt.out)
		}
	}
}

func TestFindRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	got, err := findRoot()
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(root)
	if gotResolved, _ := filepath.EvalSymlinks(got); gotResolved != want {
		t.Errorf("findRoot() = %q, want %q", got, root)
	}
}
