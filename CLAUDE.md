# CLAUDE.md: build-bro-cli

`bruh`, the Build Bruh command-line client, in Go 1.27 with [cobra](https://github.com/spf13/cobra).
For CI pipelines on Linux, macOS and Windows (x64 and arm64). So far a skeleton: `--help` and
`--version`, no Build Bruh commands (#3), plus the API client generated from the contract (#5). The first
increments are #1 and #2, for esistegalaber/build-bro-api#41.

## Commands

- `go build ./cmd/bruh`: builds `bruh` (`bruh.exe` on Windows) in the repo root (ignored by git)
- `go test ./...`: the tests. CI runs `go test -race -coverprofile=coverage.out ./...`.
- `go run ./internal/tools/apicontract check|update`: checks or refreshes the copy of the API contract and the
  generated client (see "The API contract" below). CI runs `check` before the lint.
- `golangci-lint run`: lint (golangci-lint v2, standard linters plus the `gofmt` check, `.golangci.yml`).
  Run it and the tests after every change; CI fails on any finding. `gofmt -w .` fixes formatting.
- No Makefile (Windows has no `make`); the `go` commands are the build.

## Layout

- `cmd/bruh/`: the `main` package only. It runs the root command and exits 1 on an error.
  `main` lives here, not in the repo root, so `go install …/cmd/bruh@…` names the binary `bruh`.
- `internal/cli/`: the cobra command tree. `NewRootCommand()` builds it fresh on every call, so tests
  run it with `SetArgs`/`SetOut` and check the output (`root_test.go`).
- `internal/cli/version.go`: `version` is set by `-ldflags "-X github.com/esistegalaber/build-bro-cli/internal/cli.version=<v>"`.
  Without it, the version comes from `debug.ReadBuildInfo` (set by `go install …@vX.Y.Z`); pseudo-versions
  and `+dirty` (what a local `go build` stamps from git) and `(devel)` fall back to `dev`.
- `api/build-bro-api.yaml`: the CLI's copy of build-bro-api's contract
  (`src/main/resources/openapi/build-bro-api.yaml`). Never edit it by hand.
- `internal/api/`: package `api`, the client generated from that copy by oapi-codegen: models and
  `ClientWithResponses`, no server code. `client.gen.go` is generated and committed; `oapi-codegen.yaml` is
  its config and `generate.go` holds the `go:generate` line, so `go generate ./...` rebuilds it too. No command
  uses it yet (#6 adds the first).
- `internal/tools/apicontract/`: the `update` and `check` program. A thin `main`; the logic in `contract.go`
  is unit-tested against an `httptest` server and a fake generator.

## The API contract

The contract in build-bro-api is the source of truth, as for the UI. A contract change flows: merge it in
build-bro-api, then run `go run ./internal/tools/apicontract update` here and fix what no longer compiles.

- `update` fetches the contract from build-bro-api's `main` (or the branch, tag or commit in
  `API_CONTRACT_REF`, which must be pushed) into `api/build-bro-api.yaml` and regenerates `internal/api/client.gen.go`.
- `check` exits non-zero when the copy differs from build-bro-api's `main` or the generated client doesn't match
  the copy. CI runs it in the `Build` job, before the lint, so after a contract change is merged in build-bro-api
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
| `SonarCloud` | after `Build`; scans with `coverage.out` (`sonar-project.properties`, project `esistegalaber_build-bro-cli`). Skipped for Dependabot PRs, which get no secrets |

`Build`, `Test (macos-latest)` and `Test (windows-latest)` are required on `main`. The Sonar quality gate
reports through SonarCloud's own PR status. Merges are squash only; the branch is deleted after the merge.
