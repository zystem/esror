# Contributing

- **Bugs and ideas**: open an issue. **Security problems**: not in an issue; see [SECURITY.md](SECURITY.md).
- **Build and test**: `go build ./...`, `go vet ./...`, `go test -race ./...`. The scripts have tests too:
  `python3 -I tools/ci/pytests.py tools/release results/release-junit.xml` (also `tools/tests`).
- **Coding standard**: [Effective Go](https://go.dev/doc/effective_go) and the
  [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments), with `gofmt` formatting. It is enforced by
  CI (`go-checks`): `golangci-lint` (the linters are listed in `.golangci.yml`; a finding is mended, a `//nolint` needs its reason
  written next to it) and `govulncheck` must pass.
- **Tests**: a change of behaviour comes with a test that fails without it. A parser of a shipper's log comes with
  a line in the matching file under `internal/shipperlog/testdata/` and, if it reads new input, a fuzz target.
- **Fuzzing**: `python3 -I tools/fuzz.py --seconds 60 --corpus DIR --crashes DIR --junit FILE` runs every `FuzzXxx`;
  a crash is mended and its input is added under `testdata/fuzz` as a regression case.
- **Commits**: a short subject saying what changed and why. The [CHANGELOG](CHANGELOG.md) holds the user-visible
  changes.
- **Conduct**: [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md). **Governance and roles**: [GOVERNANCE.md](GOVERNANCE.md).
- **Sign-off (DCO)**: every commit carries a `Signed-off-by: Name <email>` line (`git commit -s`), which says that you have the right to submit the work under the project's license, as in [DCO.md](DCO.md). The `dco` workflow (the shared workflow of `zystem/ci`) checks every commit of a pull request (bots are exempt); a commit without the line fails it.
- **License**: by contributing you agree that your work is under the MIT license of the project.

## When and how the tests run

- **By you, before a pull request**: `go vet ./...` and `go test -race ./...`.
- **Automatically**: on every pull request and every push to `main`, `.github/workflows/ci.yml` runs the tests with
  the race detector, the build, the image and chart builds, a short fuzz run, a dry run of the
  release and the tests of the scripts; `go-checks.yml` (govulncheck and golangci-lint, the shared workflow of `zystem/ci`) runs on pull requests, on pushes and on a schedule; the short fuzz run on a pull request and `scorecard.yml` are shared workflows too; `codeql.yml` runs CodeQL on pull requests, pushes and weekly; `fuzz.yml` is the
  long fuzz run; `scorecard.yml` runs the OpenSSF Scorecard. A release (a tag `v*`) runs the release workflow.
- **A change of behaviour** adds or updates a test; a pull request without one is asked to add it.
