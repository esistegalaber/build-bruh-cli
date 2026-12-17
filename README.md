# build-bruh-cli

`bruh` is the command-line client for [Build Bruh](https://github.com/esistegalaber/build-bruh-api), the
data lake for your CI artefacts. CI pipelines will use it to talk to a Build Bruh server from any CI
system, on Linux, macOS and Windows. What it will do is described in
[esistegalaber/build-bruh-api#41](https://github.com/esistegalaber/build-bruh-api/issues/41).

**Status:** all command groups work: `bruh build-number`, `bruh build`, `bruh build-set` and `bruh deployment`.

## Install

**A release binary**, no Go and no sign-in needed. Chosen versions are public as
[releases of build-bruh-releases](https://github.com/esistegalaber/build-bruh-releases/releases) `bruh-vX.Y.Z`; only
those versions can be downloaded this way (a version is private until the maintainer publishes it, see "Releasing").
Each has `bruh` for linux, darwin and windows, each for amd64 and arm64 (`bruh-<os>-<arch>`, `.exe` on Windows), and
`SHA256SUMS`:

```sh
base=https://github.com/esistegalaber/build-bruh-releases/releases/download/bruh-vX.Y.Z
curl -fsSLO "$base/bruh-linux-amd64"
curl -fsSLO "$base/SHA256SUMS"
sha256sum --ignore-missing -c SHA256SUMS    # on macOS: shasum -a 256 --ignore-missing -c SHA256SUMS
chmod +x bruh-linux-amd64
./bruh-linux-amd64 --version                # prints X.Y.Z
```

With access to the private build-bruh-cli and `gh` signed in (`gh auth login`), you can instead download any
[release](https://github.com/esistegalaber/build-bruh-cli/releases) `vX.Y.Z`, published or not, then verify,
`chmod +x` and run `--version` as above:

```sh
gh release download vX.Y.Z -R esistegalaber/build-bruh-cli -p bruh-linux-amd64 -p SHA256SUMS
```

**With [Go 1.27](https://go.dev/dl/)**, which, like building from source, needs access to the private repositories
(set up as in "API contract"):

```sh
go install github.com/esistegalaber/build-bruh-cli/cmd/bruh@<version>
```

`<version>` is a release tag (`vX.Y.Z`), `latest` for the newest one, or `main` for the current state of the
repository. To build it from source instead, clone the repository and run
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
| `3` | unavailable: connection failed, timeout, a 5xx (e.g. a 502 while the API starts), or a conflict that persists (see below) | yes |

`bruh` retries one thing itself: when the API answers `409` with the key `conflict` (a write that lost to a concurrent
change of the same data, e.g. two pipelines merging data into one build at once; nothing was stored), it sends the same
request once more after a short pause (100 to 300 ms), silently. If that succeeds, the command succeeds as usual. If it
answers a conflict again, the command exits `3` with the API's message. Any other `409`, every other 4xx and every 5xx or
connection error is not retried: a pipeline that wants to retries on exit code `3`. The retry can't be switched off or
configured.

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

A pipeline registers a build under a number it has drawn, merges data into it as it passes checks and looks builds up.
A build's `data` is a free JSON object (the git commit, the Docker image, test results). It is given one way per call:

- `--data key=value`, repeatable: string values. It splits at the first `=` (a value may contain `=`), and a dot in
  the key is a path: `--data git.sha=x --data git.committer=y` sends `{"git":{"sha":"x","committer":"y"}}`. A key given
  twice, a key that is both a value and an object (`a=x` with `a.b=y`) and an empty segment (`.a`, `a.`, `a..b`) exit
  `2`. Nothing needs quoting JSON in bash, `cmd` or PowerShell.
- `--data-json '{"tests":{"passed":120},"ok":true}'`: one JSON object, with its types and nesting. Typed values and
  keys with a literal dot go this way (or through `--data-file`).
- `--data-file <path>`, or `--data-file -` for standard input: a JSON object from a file.

More than one of the three, a JSON value that isn't an object, invalid JSON, a pair without `=` or with an empty key
exits `2`. The API refuses more than 64 KiB of data (exit code `1`).

```sh
# Register a build; it prints the new build's id (-o json: the whole build)
N=$(bruh build-number next --url https://bruh.example.com --project backend --branch "$CI_COMMIT_BRANCH")
ID=$(bruh build register --url https://bruh.example.com --project backend --branch "$CI_COMMIT_BRANCH" \
  --build-number "$N" --data git-sha="$CI_COMMIT_SHA" --data docker-image=backend:"$N")

# Merge data into it, by id or by project, branch and build number (it prints the id)
bruh build merge-data --url https://bruh.example.com --id "$ID" --data qa=passed
bruh build merge-data --url https://bruh.example.com --project backend --branch main --build-number 17 \
  --data-json '{"tests":{"passed":120}}'

# The latest build of a branch whose data contains qa=passed: one line "project branch number id", tab-separated
bruh build search --url https://bruh.example.com --project backend --branch main --data qa=passed --limit 1

# Builds 40 to 50, oldest first, every page; -o json prints one JSON array
bruh build search --url https://bruh.example.com --project backend --from 40 --to 50 --order asc --all
```

- **`build register`** needs `--project`, `--branch` and `--build-number`. A build with the same project, branch and
  number is refused (exit code `1`).
- **`build merge-data`** needs exactly one way to choose the build: `--id`, or all of `--project`, `--branch` and
  `--build-number` (exit code `1`, `bruh: no build ...`, if there is none), and some data to merge. Keys sent overwrite,
  nested objects merge, other keys stay.
- **`build search`** has the filters `--project`, `--branch` and the data flags, which match builds whose `data`
  contains **all** of the filter, at any depth, with exact values (case-sensitive strings, types count). `--from` and `--to` are inclusive build numbers. Results are sorted by
  `--sort` (default `buildNumber`) and `--order asc|desc` (default `desc`). `--limit N` (default `10`) caps the
  number of builds and `--all` prints every match. No match prints nothing (`[]` with `-o json`) and exits `0`.
- **`--file <path>`**, or `--file -` for standard input, takes JSON in the API's shape instead of the field flags:
  an `IBuild` for `register` and an `IBuildSearch` for `search`, whose `page` and
  `pageSize` pick the one page fetched. A file together with field flags (data flags included) is a usage error
  (exit code `2`). `merge-data` has no `--file`: `--data-file` is its file.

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
  --template project=backend,branch=main,data.qa=passed \
  --template project=ui,branch=main,build-number=3
```

- **Templates:** a `--template` is `project=<p>,branch=<b>[,build-number=<n>][,data.<key>=<value>...]`, split at the
  commas, then each field at its first `=`, so a data value may contain `=`. `project` and `branch` are required;
  `build-number` pins a build, otherwise the latest build of the branch whose data contains all the `data.` fields is
  selected. An unknown key (`label.<key>` too), a missing field, a repeated data key, a data key that is both a
  value and an object or one with an empty segment exits `2`. The data values are strings, and a dot in a data key nests
  (`data.git.sha=x` selects `{"git":{"sha":"x"}}`); typed values and keys with a literal dot go through `--file`.
- **No commas in values:** `--template` can't carry a comma in a value. For that, `--file <path>` (`--file -` reads
  stdin) takes a JSON list of the API's `IBuildTemplate` instead of `--template`; giving both exits `2`.
  The file is `[{"project": "backend", "branch": "main", "data": {"note": "a,b", "tests": {"passed": 120}}}]`.
- **Missing projects:** the API leaves out a template that matches no build, so a pipeline could deploy an incomplete
  set. `bruh` names each such project on stderr, `bruh: warning: no build matches the template for project <project>`,
  and still exits `0`. With `--require-all` each one is an error line instead, `bruh: no build matches the template for
  project <project>`: the exit code is `1` and nothing is printed on stdout.
- **One template per project:** two templates for the same project exit `2`, with `--template` or `--file`, because
  the result has one build per project.

### Deployments

After deploying, a pipeline records which builds went to which server; after its tests it merges data into the deployed builds.
The builds are given by their ids (`bruh build search` and `bruh build-set resolve` print them).

```sh
# Record a deployment and keep its id. The builds come from --build-id (repeatable), --builds-from (a JSON array of
# builds, or an object with "builds"; - reads stdin) or both, without duplicates. --data (or --data-json, --data-file)
# is the data of the deployment itself.
D=$(bruh deployment record --url https://bruh.example.com --server prod-01 --build-id 12 --build-id 13 --data triggered-by=release)

# Deploy a build set: resolve it, record what it resolved to
bruh build-set resolve --url https://bruh.example.com --name staging -o json \
  | bruh deployment record --url https://bruh.example.com --server staging-01 --builds-from -

# Redeploy what runs on staging to prod
bruh deployment current --url https://bruh.example.com --server staging-01 -o json \
  | bruh deployment record --url https://bruh.example.com --server prod-01 --builds-from -

# What a server runs now: one line per build, sorted by project: project, branch, build number, build id (tab-separated).
# A server without a deployment makes it exit 1.
bruh deployment current --url https://bruh.example.com --server staging-01

# After the tests: merge data into every build of the deployment, chosen by --id or by --server (its current deployment)
bruh deployment merge-data --url https://bruh.example.com --server staging-01 --data qa=passed
bruh deployment merge-data --url https://bruh.example.com --id "$D" --data qa=passed --data suite=smoke
```

- `record` and `merge-data` print the deployment's id; with `-o json` the deployment. `current -o json` prints the
  whole deployment (`id`, `deployedAt`, `builds`, `data`).
- **The API skips a build id it doesn't know**, and still records the deployment. `record` names each skipped id on
  stderr (`bruh: warning: build 13 not found, not recorded`) and exits `0`; with `--require-all` it prints
  `bruh: build 13 not found, not recorded` for each and exits `1`, with nothing on stdout. Either way the deployment is recorded.
- The data flags work as for builds (see Builds): `--data` (repeatable, a key once, dots nest), `--data-json`, `--data-file`, one
  way per call. `merge-data` merges into the data of every build of the deployment.
- `record --file` takes the whole deployment as JSON (`serverName`, `builds`, `data`) instead of the flags; it can't be
  combined with them (the data flags included). `--file -` reads stdin. `merge-data` has no `--file`.

## Prerequisites

- [Go 1.27](https://go.dev/dl/) (the version in `go.mod`)
- Read access to the private [build-bruh-contract](https://github.com/esistegalaber/build-bruh-contract) module, set up as in "API contract"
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

## Coverage gate

`go test -race -coverprofile=coverage.out ./...` writes the coverage of the unit tests. On every push and PR, the `build` job converts it to Cobertura with `go tool gocover-cobertura` (a `tool` line in `go.mod`) and runs the Coverage gate stage, [diff-cover](https://github.com/Bachmann1234/diff_cover) on the result. The run fails when **less than 80% of the changed lines** are covered. Only files in the report count: the tests don't, and a change without such lines passes. Integration tests don't feed the gate: a line that only they reach counts as uncovered and needs a unit test. The changed lines are those of the range the run covers: a push's `before..after`, `origin/main` on a new branch or when `before` is all zeros (or unknown), a PR's base to head. Tag and hand-started runs skip the gate. The figure and each file's uncovered lines are on the run's summary page, pass or fail.

Run it locally after the tests. diff-cover compares against the ref and counts the staged and unstaged changes of tracked files too, but leaves new untracked files out, so `git add` a new file first:

```sh
go test -coverprofile=coverage.out ./...
go tool gocover-cobertura < coverage.out > coverage.xml
pipx run --spec diff-cover==12.0.0 diff-cover coverage.xml \
  --compare-branch origin/main --fail-under 80
```

The stage sets the diff-cover version, which Dependabot doesn't update; use the same version here (the stage's README in [build-bruh-workflows](https://github.com/esistegalaber/build-bruh-workflows) names it). `gocover-cobertura` is bumped by Dependabot's `gomod` updates.

## Security checks

Every push and PR runs these checks in CI. Semgrep and gitleaks run in the `security` job of `check.yml` (the Security stage), Trivy `fs` and `govulncheck` in its `build` job (the Dependency scan stage, and a local step, both after the tests; Trivy reads `go.mod` and `go.sum`, so it needs no build):

| Check | What | Fails the run on |
|---|---|---|
| Semgrep CE | the code in `cmd/` and `internal/` (free rules `p/default` and `p/golang`), without the tests and `internal/itest/` | a finding of severity ERROR |
| gitleaks | the commits of the run: a push's `before..after`, a PR's base to head, `origin/main` on a new branch; the checkout on hand-started runs | any secret |
| Trivy `fs` | the Go modules that `go.mod` lists (`go.sum` is read too), test-only ones included; it doesn't look at the code | a HIGH or CRITICAL finding that has a fix |
| `govulncheck` | the vulnerabilities in the Go vulnerability database that the code can call, in a module or in the standard library of the Go version in `go.mod` | any such vulnerability |

A false positive of Semgrep, gitleaks or Trivy is suppressed only through the tool's ignore file in the repo root (`.semgrepignore`, `.gitleaksignore`, `.trivyignore`), and every entry carries a comment that says why. `govulncheck` is the exception: the Go vulnerability database has no severities and `govulncheck` has no ignore file, so it fails on any vulnerability the code calls, and the fix is to upgrade the module (or the `go` line, for the standard library).

Run a check locally, for example:

```sh
go tool govulncheck ./...
docker run --rm -v "$PWD:/repo" ghcr.io/gitleaks/gitleaks:v8.30.1 git /repo   # in a clone: a git worktree's .git file points outside the mount
```

The Go tools (`govulncheck`, `gocover-cobertura`) are `tool` lines in `go.mod`, so Dependabot's `gomod` updates bump them. The scanners' versions are set in the shared stages, not here.

## CI

CI is built from the shared stages of [build-bruh-workflows](https://github.com/esistegalaber/build-bruh-workflows) (its README lists each stage and its inputs), plus the Go steps only this repo needs: golangci-lint, the tests, `govulncheck`, the cross-compile and the macOS and Windows tests. Every stage only calls this repo's own commands, so each build, test and check also runs locally without that repo. The stages are pinned to a release by its full commit SHA (`# vX.Y.Z` names the version); Dependabot's `github-actions` updates bump the pin. Because that repo is private, the `github-actions` entry in `.github/dependabot.yml` reads it through a `git` registry, with the Dependabot secret `BUILD_BRUH_WORKFLOWS_TOKEN` (Settings → Secrets and variables → Dependabot; not an Actions secret): a fine-grained token with Contents read-only on build-bruh-workflows and build-bruh-contract only (the `gomod` entry reads the contract module through the same registry, but ignores the module: a new contract version is bumped by hand). When it expires, Dependabot's `github_actions` run fails with "Either the repo doesn't exist, or Dependabot doesn't have access to it" and bumps nothing: create a new token with the same scope and replace the secret's value, then trigger the run (Insights → Dependency graph → Dependabot → Check for updates). Until then, bump the pin by hand as that README's "Moving to a new version" says. Tool versions (Trivy, gitleaks, Semgrep, actionlint, zizmor, diff-cover) are set only there. golangci-lint's version is set in `check.yml` and bumped by hand.

The jobs that run `go` (`build` and `test` in `check.yml`, `integration.yml`) set `GOPRIVATE` and, before the first `go` command, tell git to read build-bruh-contract with the Actions secret `CONTRACT_REPO_TOKEN`: a fine-grained token with Contents read-only on build-bruh-contract only (Settings → Secrets and variables → Actions). When it expires, those jobs fail fetching the module: create a new one with the same scope and replace the secret's value.

| Workflow | Runs on | What |
|---|---|---|
| `check.yml` | pushes to `main`, PRs (and `workflow_call`, from `release.yml`) | `build`: golangci-lint, the tests with coverage, the Coverage gate, `govulncheck`, Dependency scan, the cross-compile, the coverage artifact; `test`: build and tests on macOS and Windows; `security`: the Security stage; `workflow-lint`: the Workflow lint stage |
| `release.yml` | a tag `v*` | `check.yml`, then the binaries are attached to the release (see "Releasing"), then the Register build stage, which registers the build in Build Bruh (Actions secret `BRUH_TOKEN`, a Team token `build-bruh-cli`; only warns when Build Bruh fails) |
| `integration.yml` | by hand | the integration tests (see "Build, test, lint") |

A new push to a PR cancels its running `check.yml`. A finding of the workflow lint is fixed, or suppressed with a reason in `.github/zizmor.yml`.

## Releasing

A release is made by hand, from `main` once its `check.yml` run is green:

```sh
gh release create vX.Y.Z --generate-notes -R esistegalaber/build-bruh-cli
```

The tag it creates runs `release.yml`, which calls `check.yml`: the cross-compile there builds the six binaries with
the version `X.Y.Z` (the tag without the `v`) and writes `SHA256SUMS` (`sha256sum` format). When every job of `check.yml`
(the security scan included) passed, the `release` job verifies the checksums and attaches exactly those seven files to
the release. So a binary is the one the checks ran with. After the binaries are attached, the run registers its build in
Build Bruh, with the release URL as `artifact`.

The release is private until the maintainer publishes it with `./publish.sh bruh vX.Y.Z` in build-bruh-releases (see
its README), which copies its files to the public release `bruh-vX.Y.Z` there.

- **A tag that isn't `vX.Y.Z`** (`v1.2`, `v1.0.0-rc1`) fails the `release` job with an error and attaches nothing.
- **An asset that exists already is never overwritten:** the upload has no `--clobber` and fails. To fix a bad release,
  delete it and its tag and release a new version.
- **Check the result:** download as under "Install" (the public steps once published, otherwise `gh`), verify and run
  `--version`.

## API contract

`bruh` talks to the Build Bruh API through the Go client of
[build-bruh-contract](https://github.com/esistegalaber/build-bruh-contract), which holds the API contract and
publishes the client with each release. The client is the module `github.com/esistegalaber/build-bruh-contract`
(package `api`), pinned in `go.mod`; this repo holds neither a copy of the contract nor generated code.

**Setup**, once per machine: the repo is private, so Go must fetch the module from git and git needs credentials for
github.com. Without them `go build` fails with `terminal prompts disabled` or `404`.

```sh
go env -w GOPRIVATE=github.com/esistegalaber/build-bruh-contract
gh auth setup-git    # or any other git credential for github.com that can read the repo
```

The same holds for `go install github.com/esistegalaber/build-bruh-cli/cmd/bruh@<version>`.

- **Move to a new contract version** by hand (Dependabot never proposes it):
  `go get github.com/esistegalaber/build-bruh-contract@vX.Y.Z`, then `go mod tidy` and the tests.
- **A major release** (`v2` and up) gives the module the path `github.com/esistegalaber/build-bruh-contract/v2`: the
  import `.../build-bruh-contract/api` becomes `.../build-bruh-contract/v2/api` in every importing file.
- **Try an unreleased contract locally** with a workspace, which changes neither `go.mod` nor `go.sum`. `go.work`
  and `go.work.sum` are gitignored:

  ```sh
  go work init . ../build-bruh-contract
  ```

  A `replace github.com/esistegalaber/build-bruh-contract => ../build-bruh-contract` line in `go.mod` does the same,
  but is easy to commit by mistake: never commit it.
- **Try it in a PR** with a release candidate: `go get github.com/esistegalaber/build-bruh-contract@vX.Y.Z-rc.N`
  (a pre-release the contract repo publishes by hand from a branch). Move the pin to `vX.Y.Z` before the PR merges.

## Version

`bruh --version` prints the version the binary was built as. CI and releases set it with
`-ldflags "-X github.com/esistegalaber/build-bruh-cli/internal/cli.version=<version>"`: `ci-<sha7>` on pushes and
PRs, `X.Y.Z` on a release tag `vX.Y.Z`. Without that,
`go install …@vX.Y.Z` builds print the module version, and a local `go build` prints `dev`.

## License

MIT, from the release after `v0.9.1` on: see [LICENSE](LICENSE). Releases up to `v0.9.1` were published under Apache-2.0.
