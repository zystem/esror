# Dependencies

How esror selects, obtains and tracks what it depends on. Today there is almost nothing to track.

- **Selects**: the program uses the Go standard library only; `go.mod` lists no third-party module. A new
  dependency needs a reason in its pull request, and a license that the OSI approves.
- **Obtains**: Go modules, fetched by the `go` tool by the versions in `go.mod` and checked by `go.sum`. The Go
  version is the one in `go.mod`; the Dockerfile uses the same version of the `golang` image, pinned by digest. The
  actions of the workflows are pinned by commit hash. The tools run in CI (`golangci-lint`, `gotestsum`) are pinned by
  version.
- **Tracks**: Dependabot opens a pull request for a new version of a module or an action each week;
  `govulncheck` runs on every pull request and on a schedule, and a finding fails the run; the Scorecard
  workflow looks at pinning. The deadlines for a finding are in [SECURITY.md](../SECURITY.md).
- **The base image**: the image is built `FROM scratch` and holds the program and the CA certificates of the build
  image. Nothing else is in it.
