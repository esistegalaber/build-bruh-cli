# build-bruh-cli

`bruh` is the command-line client for [Build Bruh](https://github.com/esistegalaber/build-bruh-api), the
data lake for your CI artefacts. CI pipelines will use it to talk to a Build Bruh server from any CI
system, on Linux, macOS and Windows. What it will do is described in
[esistegalaber/build-bruh-api#41](https://github.com/esistegalaber/build-bruh-api/issues/41).

**Status:** all command groups work: `bruh build-number`, `bruh build`, `bruh build-set` and `bruh deployment`.

## Install

With [Go 1.27](https://go.dev/dl/):

```sh
go install github.com/esistegalaber/build-bruh-cli/cmd/bruh@<version>
```

`<version>` is a release tag (`vX.Y.Z`), `latest` for the newest one, or `main` for the current state of the
repository (there is no release yet). To build it from source instead, clone the repository and run
`go build ./cmd/bruh`, which builds `bruh` (`bruh.exe` on Windows) in the current folder (see "Build, test, lint").

## Configuration

Every command needs the instance it talks to and the token of a Team (see "Token"). A flag beats its environment variable.

| What | Flag | Environment variable | Default |
|---|---|---|---|
| Root URL of the instance, e.g. `https://bruh.example.com` (a subpath behind a proxy is fine, a trailing slash too) | `--url` | `BRUH_URL` | none, required |
| Output: `text` or `json` | `-o`, `--output` | | `text` |
| The Team's token, to send with every call: the file's content, whitespace around it trimmed (see "Token") | `--token-file` | `BRUH_TOKEN` (the token itself) | none, required |
| CA certificate (PEM file) to trust in addition to the system's, e.g. your company's | `--ca-cert` | `BRUH_CA_CERT` | none |
| How long to wait for the API before giving up | `--timeout` | | `30s` |

- **Proxies** come from the usual environment variables (`HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`); there is no flag.
- **Certificates:** `bruh` trusts the operating system's certificates. On Linux, `SSL_CERT_FILE` and `SSL_CERT_DIR` work
  as Go supports them.
- **Text output** is the result alone on stdout, so `N=$(bruh build-number next ...)` sets `N` to the number. `-o json`
  prints the API's answer, indented. Errors are one line on stderr in both cases.

## Token

Every call to the API carries the token of a Team (`Authorization: Bearer <token>`), and the data a command reads
or writes belongs to that Team.

- **Get a token** on the Tokens page of the Build Bruh UI, signed in as a member of the Team. The secret is shown
  once, when the token is created.
- **Pass it** in the variable `BRUH_TOKEN`, or in a file with `--token-file <path>`; the file's content is the
  token, whitespace around it is trimmed. The file beats the variable. There is no `--token` flag with the secret as its
  value, because it would leak into `ps`, the shell history and CI logs.
- **Keep it** in your CI's secret variables, e.g. `BRUH_TOKEN: ${{ secrets.BRUH_TOKEN }}` in GitHub Actions. `bruh`
  never prints it, not even in an error.
- **Without a token** a command exits `2` before it calls the API: `bruh: no token: set BRUH_TOKEN or pass
  --token-file`. An unreadable or empty `--token-file` exits `2` too and names the path. A token the API
  doesn't know or has revoked exits `1` with the API's message.

`bruh --version` needs no token.

## Exit codes

| Code | Meaning | Retry helps |
|---|---|---|
| `0` | success | |
| `1` | refused: the API answered 4xx, e.g. 401 for an unknown or revoked token (its message and description go to stderr), or sent an answer `bruh` can't parse | no |
| `2` | usage or configuration: bad flags, no or a bad instance URL, no token or an unreadable or empty `--token-file`, an unreadable `--ca-cert`, a TLS certificate that is rejected | no |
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

`bruh build-number current` doesn't work yet for a branch whose name contains a `/` (e.g. `feature/login`): the API
rejects the encoded slash in the path
([esistegalaber/build-bruh-api#42](https://github.com/esistegalaber/build-bruh-api/issues/42)). `next` and `set` are
not affected.

### Builds

A pipeline registers a build under a number it has drawn, labels it as it passes checks and looks builds up.
All input comes as flags, so nothing needs quoting JSON in bash, `cmd` or PowerShell. `--label key=value` splits
at the first `=` (a value may contain `=`) and may be repeated.

```sh
# Register a build; it prints the new build's id (-o json: the whole build)
N=$(bruh build-number next --url https://bruh.example.com --project backend --branch "$CI_COMMIT_BRANCH")
ID=$(bruh build register --url https://bruh.example.com --project backend --branch "$CI_COMMIT_BRANCH" \
  --build-number "$N" --label git-sha="$CI_COMMIT_SHA" --label docker-image=backend:"$N")

# Add labels to it, by id or by project, branch and build number (it prints the id)
bruh build label --url https://bruh.example.com --id "$ID" --label qa=passed
bruh build label --url https://bruh.example.com --project backend --branch main --build-number 17 --label qa=passed

# The latest build of a branch that carries qa=passed: one line "project branch number id", tab-separated
bruh build search --url https://bruh.example.com --project backend --branch main --label qa=passed --limit 1

# Builds 40 to 50, oldest first, every page; -o json prints one JSON array
bruh build search --url https://bruh.example.com --project backend --from 40 --to 50 --order asc --all
```

- **`build register`** needs `--project`, `--branch` and `--build-number`. A build with the same project, branch and
  number is refused (exit code `1`).
- **`build label`** needs exactly one way to choose the build: `--id`, or all of `--project`, `--branch` and
  `--build-number` (exit code `1`, `bruh: no build ...`, if there is none). A label key may be given once, since the
  API keeps one value per key.
- **`build search`** has the filters `--project`, `--branch` and `--label`, which matches builds that carry **any** of
  the labels given, not all of them. `--from` and `--to` are inclusive build numbers. Results are sorted by
  `--sort` (default `buildNumber`) and `--order asc|desc` (default `desc`). `--limit N` (default `10`) caps the
  number of builds and `--all` prints every match. No match prints nothing (`[]` with `-o json`) and exits `0`.
- **`--file <path>`**, or `--file -` for standard input, takes JSON in the API's shape instead of the field flags:
  an `IBuild` for `register`, an object of keys and values for `label` (the build is still chosen with
  `--id` or `--project`, `--branch` and `--build-number`) and an `IBuildSearch` for `search`, whose `page` and
  `pageSize` pick the one page fetched. A file together with field flags is a usage error (exit code `2`).

### Build sets

`bruh build-set resolve` prints the builds a build set resolves to, `bruh build-set verify` the builds ad-hoc
templates would select, without saving them. Both print one line per build, sorted by project, with tab-separated
fields: project, branch, build number, build id. So a script reads them line by line. `-o json` prints a JSON array
of builds (the same shape as `bruh build search`) instead.

```sh
# The builds of a build set; an unknown name exits 1 with the API's message
bruh build-set resolve --url https://bruh.example.com --name staging

# Read it line by line
bruh build-set resolve --name staging | while IFS=$'\t' read -r project branch number id; do
  echo "deploy $project $branch #$number (build id $id)"
done

# What would these templates select? One --template per project
bruh build-set verify \
  --template project=backend,branch=main,label.qa=passed \
  --template project=ui,branch=main,build-number=3
```

- **Templates:** a `--template` is `project=<p>,branch=<b>[,build-number=<n>][,label.<key>=<value>...]`, split at the
  commas, then each field at its first `=`, so a label value may contain `=`. `project` and `branch` are required;
  `build-number` pins a build, otherwise the latest build of the branch carrying all the labels is selected. An unknown
  key, a missing field or a repeated label key exits `2`.
- **No commas in values:** `--template` can't carry a comma in a value. For that, `--file <path>` (`--file -` reads
  stdin) takes a JSON list of the API's `IBuildTemplate` instead of `--template`; giving both exits `2`.
  The file is `[{"project": "backend", "branch": "main", "labels": {"note": "a,b"}}]`.
- **Missing projects:** the API leaves out a template that matches no build, so a pipeline could deploy an incomplete
  set. `bruh` names each such project on stderr, `bruh: warning: no build matches the template for project <project>`,
  and still exits `0`. With `--require-all` each one is an error line instead, `bruh: no build matches the template for
  project <project>`: the exit code is `1` and nothing is printed on stdout.
- **One template per project:** two templates for the same project exit `2`, with `--template` or `--file`, because
  the result has one build per project.

### Deployments

After deploying, a pipeline records which builds went to which server; after its tests it labels the deployed builds.
The builds are given by their ids (`bruh build search` and `bruh build-set resolve` print them).

```sh
# Record a deployment and keep its id. The builds come from --build-id (repeatable), --builds-from (a JSON array of
# builds, or an object with "builds"; - reads stdin) or both, without duplicates. --label labels the deployment itself.
D=$(bruh deployment record --url https://bruh.example.com --server prod-01 --build-id 12 --build-id 13 --label triggered-by=release)

# Deploy a build set: resolve it, record what it resolved to
bruh build-set resolve --url https://bruh.example.com --name staging -o json \
  | bruh deployment record --url https://bruh.example.com --server staging-01 --builds-from -

# Redeploy what runs on staging to prod
bruh deployment current --url https://bruh.example.com --server staging-01 -o json \
  | bruh deployment record --url https://bruh.example.com --server prod-01 --builds-from -

# What a server runs now: one line per build, sorted by project: project, branch, build number, build id (tab-separated).
# A server without a deployment makes it exit 1.
bruh deployment current --url https://bruh.example.com --server staging-01

# After the tests: label every build of the deployment, chosen by --id or by --server (its current deployment)
bruh deployment label-builds --url https://bruh.example.com --server staging-01 --label qa=passed
bruh deployment label-builds --url https://bruh.example.com --id "$D" --label qa=passed --label suite=smoke
```

- `record` and `label-builds` print the deployment's id; with `-o json` the deployment. `current -o json` prints the
  whole deployment (`id`, `deployedAt`, `builds`, `labels`).
- **The API skips a build id it doesn't know**, and still records the deployment. `record` names each skipped id on
  stderr (`bruh: warning: build 13 not found, not recorded`) and exits `0`; with `--require-all` it prints
  `bruh: build 13 not found, not recorded` for each and exits `1`, with nothing on stdout. Either way the deployment is recorded.
- `--label` splits at the first `=`, so a value may contain `=`. A key given twice is sent twice.
- `--file` takes the whole deployment as JSON (`record`: `serverName`, `builds`, `labels`) or the labels (`label-builds`:
  `[{"key":"qa","value":"passed"}]` or `{"qa":"passed"}`) instead of the flags; it can't be combined with them. `--file -`
  reads stdin.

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
together with PostgreSQL 18, so they need Docker. The API has to be a version with auth (`main` once the `auth` branch
is merged): the tests insert a user, a Team and a token with a random secret into the database and pass the secret in
`BRUH_TOKEN`. They run by hand, not on every push: in CI with the
`integration.yml` workflow, or locally:

```sh
gh workflow run integration.yml -R esistegalaber/build-bruh-cli [-f api_tag=sha-1a2b3c4]
go test -count=1 -tags integration ./...
```

`-count=1` makes Go run the tests instead of replaying a cached result, because the image behind a tag changes
without Go noticing. `BRUH_ITEST_API_IMAGE` (or the workflow's `api_tag`) tests another API image: `main`, `sha-<7>`
or a release, e.g. `ghcr.io/esistegalaber/build-bruh-api:1.2.3`. An image that exists locally (e.g. one built from a
branch of the API) is used as it is, without a pull or a platform, when `BRUH_ITEST_API_IMAGE` names it.

## API contract

`bruh` talks to the Build Bruh API through a client generated from the API's OpenAPI contract. The CLI keeps its
own copy of the contract in `api/build-bruh-api.yaml` and the generated client in `internal/api/`. Both are checked in.
After the copy changes, regenerate the client:

```sh
go generate ./internal/api   # regenerates internal/api/client.gen.go from the copy, without network access
```

CI runs the same command and fails when the committed client differs from the result.

## Version

`bruh --version` prints the version the binary was built as. CI and releases set it with
`-ldflags "-X github.com/esistegalaber/build-bruh-cli/internal/cli.version=<version>"`. Without that,
`go install …@vX.Y.Z` builds print the module version, and a local `go build` prints `dev`.

## License

See [LICENSE](LICENSE).
