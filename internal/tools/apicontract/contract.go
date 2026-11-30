package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const (
	// defaultBaseURL serves the raw files of build-bruh-api's repository.
	defaultBaseURL = "https://raw.githubusercontent.com/esistegalaber/build-bruh-api"
	defaultRef     = "main"
	contractPath   = "src/main/resources/openapi/build-bruh-api.yaml"

	// Paths relative to the repository root.
	specFile   = "api/build-bruh-api.yaml"
	apiDir     = "internal/api"
	configFile = "internal/api/oapi-codegen.yaml"
	clientFile = "client.gen.go"

	// generatorPackage is the tool line in go.mod.
	generatorPackage = "github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen"
)

const usage = `usage: go run ./internal/tools/apicontract <update|check>

  update  replace ` + specFile + ` with the contract from build-bruh-api and regenerate the client
  check   fail when the copy differs from build-bruh-api's contract or the client doesn't match the copy

API_CONTRACT_REF selects the build-bruh-api branch, tag or commit to read (default ` + defaultRef + `).`

// tool holds what update and check need, so tests can replace the network and the generator.
type tool struct {
	root     string
	baseURL  string
	ref      string
	client   *http.Client
	generate func(root, outDir string) error
	out      io.Writer
}

// run executes the command in args and returns the exit code: 0 on success, 1 when a step failed or the
// copy is stale, 2 for wrong usage. Messages for the user go to errOut.
func (t *tool) run(args []string, errOut io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintln(errOut, usage)
		return 2
	}
	var err error
	switch args[0] {
	case "update":
		err = t.update()
	case "check":
		err = t.check()
	default:
		_, _ = fmt.Fprintln(errOut, usage)
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintln(errOut, "apicontract:", err)
		return 1
	}
	return 0
}

// contractURL is where the contract of the given build-bruh-api ref lives. An empty ref means main.
func contractURL(baseURL, ref string) string {
	if ref == "" {
		ref = defaultRef
	}
	return baseURL + "/" + ref + "/" + contractPath
}

func (t *tool) refName() string {
	if t.ref == "" {
		return defaultRef
	}
	return t.ref
}

// fetch downloads the contract. Anything but a 200 answer is an error.
func (t *tool) fetch() ([]byte, error) {
	url := contractURL(t.baseURL, t.ref)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", url, err)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching %s: %s (does the ref %q exist and is it pushed?)", url, resp.Status, t.refName())
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", url, err)
	}
	return body, nil
}

// update replaces the copy of the contract and regenerates the client from it.
func (t *tool) update() error {
	contract, err := t.fetch()
	if err != nil {
		return err
	}
	spec := filepath.Join(t.root, specFile)
	if err := os.MkdirAll(filepath.Dir(spec), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(spec, contract, 0o644); err != nil {
		return err
	}
	if err := t.generate(t.root, filepath.Join(t.root, apiDir)); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(t.out, "Updated %s from build-bruh-api (%s) and regenerated %s/%s\n", specFile, t.refName(), apiDir, clientFile)
	return nil
}

// check fails when the copy of the contract differs from build-bruh-api's, or when generating the client
// from the copy gives something other than the committed client.
func (t *tool) check() error {
	contract, err := t.fetch()
	if err != nil {
		return err
	}
	local, err := os.ReadFile(filepath.Join(t.root, specFile))
	if err != nil {
		return fmt.Errorf("reading %s: %w", specFile, err)
	}
	if !bytes.Equal(local, contract) {
		return fmt.Errorf("%s differs from build-bruh-api's contract (%s): %s\n%s", specFile, t.refName(), firstDifference(local, contract), fixHint)
	}

	tmp, err := os.MkdirTemp("", "apicontract-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := t.generate(t.root, tmp); err != nil {
		return err
	}
	generated, err := os.ReadFile(filepath.Join(tmp, clientFile))
	if err != nil {
		return fmt.Errorf("reading the generated client: %w", err)
	}
	committed, err := os.ReadFile(filepath.Join(t.root, apiDir, clientFile))
	if err != nil {
		return fmt.Errorf("reading %s/%s: %w", apiDir, clientFile, err)
	}
	if !bytes.Equal(generated, committed) {
		return fmt.Errorf("%s/%s doesn't match %s: %s\n%s", apiDir, clientFile, specFile, firstDifference(committed, generated), fixHint)
	}
	_, _ = fmt.Fprintf(t.out, "%s matches build-bruh-api (%s) and %s/%s matches it\n", specFile, t.refName(), apiDir, clientFile)
	return nil
}

const fixHint = "Fix it with: go run ./internal/tools/apicontract update (then fix what no longer compiles)"

// firstDifference says where two files first differ: "line N" for the first differing line, or the
// difference in length when one is a prefix of the other.
func firstDifference(have, want []byte) string {
	haveLines := bytes.Split(have, []byte("\n"))
	wantLines := bytes.Split(want, []byte("\n"))
	for i := 0; i < len(haveLines) && i < len(wantLines); i++ {
		if !bytes.Equal(haveLines[i], wantLines[i]) {
			return fmt.Sprintf("first difference at line %d", i+1)
		}
	}
	return fmt.Sprintf("%d lines here, %d expected", len(haveLines), len(wantLines))
}

// runGenerator builds oapi-codegen (the Go tool pinned in go.mod), runs it on the copy of the contract and
// writes the client into outDir, using the same config as go generate. Building first, instead of
// "go tool oapi-codegen", lets it run in outDir, which may lie outside the module.
func runGenerator(root, outDir string) error {
	binDir, err := os.MkdirTemp("", "apicontract-bin-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(binDir) }()
	bin := filepath.Join(binDir, "oapi-codegen")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, generatorPackage)
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("building oapi-codegen: %w\n%s", err, out)
	}
	gen := exec.Command(bin, "-config", filepath.Join(root, configFile), filepath.Join(root, specFile))
	gen.Dir = outDir
	if out, err := gen.CombinedOutput(); err != nil {
		return fmt.Errorf("oapi-codegen failed: %w\n%s", err, out)
	}
	return nil
}

// findRoot returns the repository root: the nearest directory upwards from the working directory that
// holds go.mod.
func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod found: run it inside the repository")
		}
		dir = parent
	}
}
