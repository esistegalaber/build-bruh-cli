# CLAUDE.md

`bruh`, the Build Bruh command-line client: Go 1.27 with cobra, for CI pipelines on Linux, macOS and Windows. Build, test, lint and the API contract: see `README.md`.

## Gotchas

- **Run `golangci-lint run` and the tests after every change.** CI fails on any finding; `gofmt -w .` fixes formatting.
- **New commands follow `buildnumber.go`:** required flags, `options.connect` first in `RunE`, one API call, `instance.check`, then print on stdout.
- **Commands never print errors themselves.** They return a typed error from `errors.go` (`refused` 1, `usageError` 2, `unavailable` 3), and `Run` prints it as one line on stderr. A new command's tests cover every exit code, as `buildnumber_test.go` does.
- **stdout carries only the result** (`-o text`: the bare value; `-o json`: the API's answer). Warnings and errors go to stderr.
- **Tests go through `cli.Run`** (fresh command tree each time). Integration tests create their own data under unique names (`itest.Name(...)`).
- **The API client is a public module,** `github.com/esistegalaber/build-bruh-contract`, pinned in `go.mod` (`api` package, imported as `github.com/esistegalaber/build-bruh-contract/api`). Go fetches it through the module proxy: no Go env setting, no git credentials (README, "API contract"). Never copy the contract or the client here. A new contract version is a hand-made `go get`; a major one (`v2`) changes the import path to `.../build-bruh-contract/v2/api` in every importing file. Dependabot ignores the module.
- **No cgo:** every target builds with `CGO_ENABLED=0`, so don't add a dependency that needs cgo. Keep dependencies few (no viper).
- No Makefile, because Windows has no `make`: the `go` commands are the build.
- **The Team's token** comes from `BRUH_TOKEN` or `--token-file` and is sent as a Bearer token by `options.connect`, so a command adds nothing. Never print it, and never take it as a flag value (it would leak into `ps` and CI logs). Integration tests get theirs from `itest.Token()`, which needs an API image with auth.
- **Suppress a false positive only in the tool's ignore file** (`.semgrepignore`, `.gitleaksignore`, `.trivyignore`), each entry with a comment that says why. `govulncheck` has none: upgrade the module instead. CI's `security` job (a shared stage) runs Semgrep and gitleaks, the `build` job Trivy `fs` (a shared stage) and `govulncheck` (a `go tool` line in `go.mod`; README, "Security checks").
- **New code needs 80% unit-test coverage on its changed lines:** `check.yml`'s `build` job converts `coverage.out` with `go tool gocover-cobertura` and runs the shared Coverage gate (README "Coverage gate"). Integration tests don't count, and `cmd/bruh/main.go` has no unit test.
- **CI is the shared stages of build-bruh-workflows,** pinned by commit SHA in `check.yml` (pushes, PRs) and `release.yml`; no scanner version is set here (the `build` job's Sonar stage reads `sonar-project.properties` and `SONAR_TOKEN`; Sonar's gate is informational, the Coverage gate blocks), and the Go steps stay local (README, "CI"). `gocover-cobertura` and `govulncheck` are `tool` lines in `go.mod`, bumped by Dependabot's `gomod`; golangci-lint's version in `check.yml` is bumped by hand. A stage's change reaches this repo by bumping the pin. The workflows are linted by the Workflow lint stage (actionlint, zizmor; exceptions in `.github/zizmor.yml`, if any).
- **Release binaries are `check.yml`'s cross-compile,** stamped from the tag (`release.yml` only attaches them, then registers the build with the Register build stage, secret `BRUH_TOKEN`; that job never fails the release): a new target goes in that loop. The release is public once the run attached the files: no `publish.sh`.
- Environment variables start with `BRUH_`; a flag beats its variable.
