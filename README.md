# build-bro-cli

`bruh` is the command-line client for [Build Bruh](https://github.com/esistegalaber/build-bro-api), the
data lake for your CI artefacts. CI pipelines will use it to talk to a Build Bruh server from any CI
system, on Linux, macOS and Windows. What it will do is described in
[esistegalaber/build-bro-api#41](https://github.com/esistegalaber/build-bro-api/issues/41).

**Status:** a skeleton. `bruh --help` and `bruh --version` work; there are no Build Bruh commands yet.

## Prerequisites

- [Go 1.27](https://go.dev/dl/) (the version in `go.mod`)
- [golangci-lint v2](https://golangci-lint.run/welcome/install/) to run the lint locally

## Build, test, lint

```sh
go build ./cmd/bruh     # builds ./bruh (bruh.exe on Windows)
go test ./...           # runs the tests
golangci-lint run       # lint and gofmt check (.golangci.yml)
```

Install it from source with:

```sh
go install github.com/esistegalaber/build-bro-cli/cmd/bruh@latest
```

## Version

`bruh --version` prints the version the binary was built as. CI and releases set it with
`-ldflags "-X github.com/esistegalaber/build-bro-cli/internal/cli.version=<version>"`. Without that,
`go install …@vX.Y.Z` builds print the module version, and a local `go build` prints `dev`.

## License

See [LICENSE](LICENSE).
