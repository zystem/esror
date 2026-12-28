# Security policy

## Report a vulnerability

Use GitHub's private report: <https://github.com/zystem/esror/security/advisories/new>
(the "Security" tab, "Report a vulnerability"). Please do not open a public issue for a vulnerability.

Say which version it is (`esror version` or the image tag), what you did, and what happened.
You get an answer in 7 days. A fix is released as a new version, and the advisory names it.

## Disclosure and publication

A report is answered within 7 days. A fix for a vulnerability of medium severity or higher is released within
60 days of the report (a critical one as soon as it can be made and tested); the reporter is asked to keep the
report private until the fix is released. When it is released, a GitHub security advisory is published with the
affected versions, the fixed version and the credit to the reporter (unless the reporter asks to stay unnamed).
The advisories of the repository are the public record of the vulnerabilities that were found:
<https://github.com/zystem/esror/security/advisories>. None has been reported so far.

## What is in scope

esror reads log files that other programs write, so its parsers read text it does not control (see
"Fuzzing" in the README). A crash, a hang or a wrong finding that an attacker can cause with a crafted log line is
a vulnerability. So is a leak of the webhook URL (a secret) or of a dropped event that `-include-sample` was not
asked to send. The chart runs the pods as root with a read-only `hostPath` of `/var/log/pods`; that is documented
in the README, and a way out of that limit is a vulnerability too.

## Supported versions

Only the latest release gets fixes: a version is supported from the day it is released until the next release is
made, and then it gets no security updates any more. To be fixed, upgrade to the latest release (the chart
`--version` and the image tag are the same number).

## How findings are handled

- **A vulnerability in a dependency** (found by hand, by Scorecard, by `govulncheck` or by a report): of critical
  or high severity, it is fixed within 14 days (an update, or a change of the code that does not use the faulty
  part); of medium severity, within 60 days. esror uses the Go standard library only, so the dependencies are the
  Go toolchain and the base image. A release is **not** made while a known finding of medium severity or higher
  in a dependency is unfixed.
- **A finding of analysis** (`golangci-lint`, `govulncheck`, the race detector in the tests, fuzzing): any finding
  is mended in the same pull request or the next one; a crash found by fuzzing is a fault, mended with a regression
  test before the change is merged. No finding is switched off; a `//nolint` needs its reason written next to it.

## Verify a release

The archives, the image and the chart have a signed build provenance (GitHub artifact attestations, SLSA Build L2),
`SHA256SUMS` is signed with cosign, and a release made after 0.2.0 has an SPDX SBOM. The signer is the shared
workflow `zystem/ci/.github/workflows/release-program.yml`. How to check it, and how to check 0.1.0 and 0.2.0
(signed by the earlier workflow of this repository), is in the README, section "Releases".

### Signed tags

Release tags are signed with the maintainer's SSH key (`git tag -s`), from 0.2.1 on; the tags
`v0.1.0` and `v0.2.0` are not signed. The public key is in [docs/allowed_signers](docs/allowed_signers) (key type
ed25519, fingerprint `SHA256:lW4afK66UsIcTD4xXiwz2vutEsLvEYqYk+pTx+MuPHo`) and in the maintainer's GitHub account
(as a signing key, so that GitHub shows "Verified" on the tag). To check one yourself:

```bash
git clone https://github.com/zystem/esror && cd esror
git -c gpg.ssh.allowedSignersFile=docs/allowed_signers tag -v vX.Y.Z
```

The file holds a second key, of the second maintainer (ed25519, fingerprint
`SHA256:CJ6sDaGpNVxXxgfEprcfe2dzmDGtEaJmmhc2vsnVSgU`), so that she can make a release when the owner cannot. Its
principal is `*`, so the file does not name an e-mail address, and the line has `namespaces="git"`, so the key counts only for git signatures; the fingerprint in the output tells whose key signed.
Not run: no tag has been signed with the second key yet, and it has not been checked with `git tag -v`; the first tag
signed with it is to be checked before it is relied on.

The output must say `Good "git" signature` and show one of the fingerprints above. Compare the fingerprint with the one on the
maintainer's GitHub profile, since the file in the repository is only as trustworthy as the repository. A change of
the key is announced in the release notes and made in a commit that the previous key signed. The release workflow does
not check the signature of the tag yet (not run: whether `actions/checkout` keeps the tag object of a tag push).
