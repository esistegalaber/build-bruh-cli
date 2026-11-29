# build-bro-cli

`bruh` is the command-line client for [Build Bruh](https://github.com/esistegalaber/build-bro-api), the
data lake for your CI artefacts. CI pipelines will use it to talk to a Build Bruh server from any CI
system, on Linux, macOS and Windows. What it will do is described in
[esistegalaber/build-bro-api#41](https://github.com/esistegalaber/build-bro-api/issues/41).

**Status:** `bruh build-number` works; the commands for builds, build sets and deployments follow.

## Install

With [Go 1.27](https://go.dev/dl/):

```sh
go install github.com/esistegalaber/build-bro-cli/cmd/bruh@<version>
```

`<version>` is a release tag (`vX.Y.Z`), `latest` for the newest one, or `main` for the current state of the
repository (there is no release yet). To build it from source instead, clone the repository and run
`go build ./cmd/bruh`, which builds `bruh` (`bruh.exe` on Windows) in the current folder (see "Build, test, lint").

## Configuration

Every command needs the instance it talks to. A flag beats its environment variable.

| What | Flag | Environment variable | Default |
|---|---|---|---|
| Root URL of the instance, e.g. `https://bruh.example.com` (a subpath behind a proxy is fine, a trailing slash too) | `--url` | `BRUH_URL` | none, required |
| Output: `text` or `json` | `-o`, `--output` | | `text` |
| CA certificate (PEM file) to trust in addition to the system's, e.g. your company's | `--ca-cert` | `BRUH_CA_CERT` | none |
| How long to wait for the API before giving up | `--timeout` | | `30s` |

- **Proxies** come from the usual environment variables (`HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`); there is no flag.
- **Certificates:** `bruh` trusts the operating system's certificates. On Linux, `SSL_CERT_FILE` and `SSL_CERT_DIR` work
  as Go supports them.
- **Text output** is the result alone on stdout, so `N=$(bruh build-number next ...)` sets `N` to the number. `-o json`
  prints the API's answer, indented. Errors are one line on stderr in both cases.

## Exit codes

| Code | Meaning | Retry helps |
|---|---|---|
| `0` | success | |
| `1` | refused: the API answered 4xx (its message and description go to stderr), or sent an answer `bruh` can't parse | no |
| `2` | usage or configuration: bad flags, no or a bad instance URL, an unreadable `--ca-cert`, a TLS certificate that is rejected | no |
| `3` | unavailable: connection failed, timeout, or a 5xx (e.g. a 502 while the API starts) | yes |

`bruh` doesn't retry. A pipeline that wants to retries on exit code `3`.

## Commands

`bruh --help` and `bruh <command> --help` are the full reference.

### Build numbers

Every project and branch has its own counter. `--project` and `--branch` are required.

```sh
# Draw the next number (the first call for a project and branch prints 1)
N=$(bruh build-number next --url https://bruh.example.com --project backend --branch "$CI_COMMIT_BRANCH")

# Read the current number without changing it (0 if none has been handed out)
bruh build-number current --url https://bruh.example.com --project backend --branch main

# Continue an existing numbering: the next call prints 42
bruh build-number set --url https://bruh.example.com --project backend --branch main --number 41

# The API's full answer
bruh build-number next -o json --url https://bruh.example.com --project backend --branch main
```

## Prerequisites

- [Go 1.27](https://go.dev/dl/) (the version in `go.mod`)
- [golangci-lint v2](https://golangci-lint.run/welcome/install/) to run the lint locally

## Build, test, lint

```sh
go build ./cmd/bruh     # builds ./bruh (bruh.exe on Windows)
go test ./...           # runs the unit tests
golangci-lint run       # lint and gofmt check (.golangci.yml)
```

The integration tests run every command against a real Build Bruh API, which they start from its published image
together with MariaDB, so they need Docker:

```sh
go test -tags integration ./...
```

`BRUH_ITEST_API_IMAGE` tests another API image, e.g. `ghcr.io/esistegalaber/build-bro-api:pr-42`.

## API contract

`bruh` talks to the Build Bruh API through a client generated from the API's OpenAPI contract. The CLI keeps a
copy of the contract in `api/build-bro-api.yaml` and the generated client in `internal/api/`. Both are checked in
and must match [build-bro-api](https://github.com/esistegalaber/build-bro-api)'s `main`. After a contract change
is merged there, refresh them:

```sh
go run ./internal/tools/apicontract update   # fetch the contract and regenerate the client
go run ./internal/tools/apicontract check    # what CI runs: fails when either is out of date
```

To try an API change that is pushed but not merged, set `API_CONTRACT_REF` to its branch:
`API_CONTRACT_REF=<branch> go run ./internal/tools/apicontract update`.

## Version

`bruh --version` prints the version the binary was built as. CI and releases set it with
`-ldflags "-X github.com/esistegalaber/build-bro-cli/internal/cli.version=<version>"`. Without that,
`go install …@vX.Y.Z` builds print the module version, and a local `go build` prints `dev`.

## License

See [LICENSE](LICENSE).
