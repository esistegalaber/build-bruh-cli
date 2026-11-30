# CLAUDE.md: build-bruh-cli

`bruh`, the Build Bruh command-line client, in Go 1.27 with [cobra](https://github.com/spf13/cobra).
For CI pipelines on Linux, macOS and Windows (x64 and arm64). So far: `--help`, `--version` (#3), the API client
generated from the contract (#5), `bruh build-number next|current|set` with the shared configuration, output
and error handling (#6), `bruh build register|label|search` (#7), `bruh build-set resolve|verify` (#8) and
`bruh deployment record|current|label-builds` (#9). The first increments are #1 and #2, for esistegalaber/build-bruh-api#41.

## Commands

- `go build ./cmd/bruh`: builds `bruh` (`bruh.exe` on Windows) in the repo root (ignored by git)
- `go test ./...`: the unit tests (macOS and Windows CI run just these).
- `go test -tags integration ./...`: also the integration tests, which start MariaDB and the published API image
  (`ghcr.io/esistegalaber/build-bruh-api:main`, or `BRUH_ITEST_API_IMAGE`) in Docker, so they **need Docker**. The
  image is amd64 only and starts emulated on Apple Silicon (about a minute). CI's `Build` job runs
  `go test -race -tags integration -coverprofile=coverage.out ./...`.
- `go run ./internal/tools/apicontract check|update`: checks or refreshes the copy of the API contract and the
  generated client (see "The API contract" below). CI runs `check` before the lint.
- `golangci-lint run`: lint (golangci-lint v2, standard linters plus the `gofmt` check, `.golangci.yml`).
  Run it and the tests after every change; CI fails on any finding. `gofmt -w .` fixes formatting.
- No Makefile (Windows has no `make`); the `go` commands are the build.

## Layout

- `cmd/bruh/`: the `main` package only: `os.Exit(cli.Run(...))`.
  `main` lives here, not in the repo root, so `go install …/cmd/bruh@…` names the binary `bruh`.
- `internal/cli/`: the cobra command tree. `NewRootCommand()` builds it fresh on every call, so tests
  run it with `SetArgs`/`SetOut`. `Run(args, stdout, stderr)` runs it, prints an error as one line on stderr and
  returns the exit code; most tests go through it (`buildnumber_test.go`).
  - `root.go`, `options.go`: the root command and its persistent flags (`--url`/`BRUH_URL`, `-o/--output`,
    `--ca-cert`/`BRUH_CA_CERT`, `--timeout`). `options.connect` validates them and builds the HTTP client
    (proxies from the environment, the system CA pool plus `--ca-cert`, the timeout) and the generated API client.
    A flag beats its variable. A command calls `connect` first in its `RunE`.
  - `instance.go`: `instance.check` maps a response or transport error to a typed error; `printJSON` is `-o json`.
  - `buildnumber.go`: `build-number next|current|set`. Every later command follows its shape: required flags,
    `connect`, one call, `check`, print on stdout.
  - `build.go`, `labels.go`, `input.go`, `output_builds.go`: `build register|label|search`. `--label key=value` is parsed in
    `labels.go` (a duplicate key is a usage error where the API takes a map); `--file <path|->` in `input.go`, which
    also enforces that a file and the field flags exclude each other; `output_builds.go` prints a build's id or a list
    of builds (`project`, `branch`, `buildNumber`, `id`, tab-separated; a JSON array with `-o json`).
  - `buildset.go`, `buildset_templates.go`, `buildset_output.go`: `build-set resolve|verify`. `--template` parsing and
    `--file` reading, the check for projects without a build (a warning on stderr, an error with `--require-all`) and the
    multi-build output (lines `project<TAB>branch<TAB>buildNumber<TAB>id` sorted by project, or a JSON array of `IBuild`).
  - `deployment.go`: `deployment record|current|label-builds`. `record` sends a deployment built from
    `--server`/`--build-id`/`--builds-from`/`--label`, or the whole of `--file`, and compares the builds the API
    answers with the ids it sent (the API skips unknown ids silently): a warning each, an error with `--require-all`.
    `label-builds` looks up the server's current deployment when it gets `--server` instead of `--id`.
  - `buildsfrom.go`: what `deployment` needs on top of `labels.go`, `input.go` and `output_builds.go`: reading
    `--builds-from` (an array of builds or an object with `builds`, from a file or stdin, read leniently since it is
    the API's own output), comparing the ids sent with the builds recorded, and sorting builds by project for
    `printBuilds`.
  - `errors.go`: `ExitError` carries the exit code; `Run` falls back to a usage error (2) for the errors cobra
    itself returns (unknown flag or command, missing required flag).
- `internal/itest/`: the integration test harness (build tag `integration`). A test package's `TestMain` calls
  `itest.Run(m)`, which starts MariaDB and the API once on one Docker network (aliases `db`/`api`), waits on
  `/actuator/health/readiness` and gives the tests `itest.URL()`. Tests create their own data under unique names
  (`itest.Name("t")`). The command tests are in `internal/cli/*_integration_test.go`, calling `cli.Run` in-process,
  so coverage counts them.
- `internal/cli/version.go`: `version` is set by `-ldflags "-X github.com/esistegalaber/build-bruh-cli/internal/cli.version=<v>"`.
  Without it, the version comes from `debug.ReadBuildInfo` (set by `go install …@vX.Y.Z`); pseudo-versions
  and `+dirty` (what a local `go build` stamps from git) and `(devel)` fall back to `dev`.
- `api/build-bruh-api.yaml`: the CLI's copy of build-bruh-api's contract
  (`src/main/resources/openapi/build-bruh-api.yaml`). Never edit it by hand.
- `internal/api/`: package `api`, the client generated from that copy by oapi-codegen: models and
  `ClientWithResponses`, no server code. `client.gen.go` is generated and committed; `oapi-codegen.yaml` is
  its config and `generate.go` holds the `go:generate` line, so `go generate ./...` rebuilds it too. No command
  is used by `internal/cli`.
- `internal/tools/apicontract/`: the `update` and `check` program. A thin `main`; the logic in `contract.go`
  is unit-tested against an `httptest` server and a fake generator.

## Exit codes and output

| Code | Meaning |
|---|---|
| `0` | success |
| `1` | refused: the API answered 4xx (`bruh: <message> (<description>)`), or a response `bruh` can't parse |
| `2` | usage or configuration: flags, `--url`, `--ca-cert`, a rejected TLS certificate (`bruh: <problem>` plus a hint line) |
| `3` | unavailable: connection failed, timeout, a 5xx (`bruh: cannot reach <url>: <cause>`, `bruh: <url> answered 502 Bad Gateway`) |

A command returns a typed error (`refused`, `unavailable`, `usageError` in `errors.go`) and never prints one itself.
The result goes to stdout alone (`-o text`: the bare value; `-o json`: the API's answer, indented); errors stay text on
stderr. cobra's own error print is off (`SilenceErrors`). A new command's tests cover every code, as `buildnumber_test.go`
does.

## The API contract

The contract in build-bruh-api is the source of truth, as for the UI. A contract change flows: merge it in
build-bruh-api, then run `go run ./internal/tools/apicontract update` here and fix what no longer compiles.

- `update` fetches the contract from build-bruh-api's `main` (or the branch, tag or commit in
  `API_CONTRACT_REF`, which must be pushed) into `api/build-bruh-api.yaml` and regenerates `internal/api/client.gen.go`.
- `check` exits non-zero when the copy differs from build-bruh-api's `main` or the generated client doesn't match
  the copy. CI runs it in the `Build` job, before the lint, so after a contract change is merged in build-bruh-api
  every CLI PR fails until the copy is updated.
- oapi-codegen is a Go tool pinned in `go.mod` (`go tool oapi-codegen`), bumped by Dependabot's Go module updates.
  Regenerate with `update` afterwards; a new version can change `client.gen.go` and fail `check`.
- `.gitattributes` pins the copy and `*.gen.go` to LF line endings, because `check` compares byte for byte.
- `**/*.gen.go` is excluded from Sonar; golangci-lint skips generated files by itself.

## Conventions

- Command name `bruh`; environment variables start with `BRUH_`.
- Static binaries: `CGO_ENABLED=0` for every target. Don't add a dependency that needs cgo
  (the generated client's only runtime dependency is `github.com/oapi-codegen/runtime`, which doesn't).
- Keep dependencies few. No viper; configuration is settled in #1.

## CI

`.github/workflows/build.yml` on every PR and push to `main`. Every action is pinned by SHA with its version
in a comment; Dependabot (`.github/dependabot.yml`) bumps them weekly and the Go modules monthly (minor and
patch grouped). The Go version comes from `go.mod` (`go-version-file`), so raising `go` there raises it in CI.

| Job | Does |
|---|---|
| `Build` (ubuntu) | the API contract check, golangci-lint (version pinned in the workflow, bumped by hand), tests with coverage, cross-compiles the six targets into `dist/` with version `ci-<sha7>` (and builds `./...` for each, so the generated client is compiled too), uploads `coverage.out` |
| `Test (macos-latest)`, `Test (windows-latest)` | `go build ./cmd/bruh` and `go test ./...` natively |
| `SonarCloud` | after `Build`; scans with `coverage.out` (`sonar-project.properties`, project `esistegalaber_build-bruh-cli`). Skipped for Dependabot PRs, which get no secrets |

`Build`, `Test (macos-latest)` and `Test (windows-latest)` are required on `main`. The Sonar quality gate
reports through SonarCloud's own PR status. Merges are squash only; the branch is deleted after the merge.
