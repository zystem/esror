# Governance

esror is a small project run by two maintainers. This file says how it is run, so that a contributor knows what to
expect and the project can go on if one of the two cannot.

## Members and roles

| Member | Role | Access to sensitive resources |
|---|---|---|
| `zystem` (the owner of the repository) | maintainer: decides, reviews and merges, makes releases, answers security reports, holds the settings of the repository (branch protection, security settings, Dependabot), the container and chart packages and the badge entry | admin of the repository and the packages; the CI has no long-lived secret (the release job uses the token of its own run) |
| `Juliesergienko` | second maintainer: reviews and merges pull requests, triages and closes issues, makes releases (a tag starts the release workflow) | write access to the repository (the most that a collaborator of a personal repository can have) |
| contributors | anyone who sends a pull request or an issue | none |

This is the complete list of members with access to sensitive resources. It is changed in this file when a
permission is granted or removed.

## How the project is run

- **Decisions** are made by the maintainers, in the open: in issues and pull requests, with the reasons in the commit
  message or in the README. When the two disagree, the owner decides.
- **Contributions** come as pull requests and follow [CONTRIBUTING.md](CONTRIBUTING.md).
- **Escalated permissions** (write access, the right to publish releases or packages, access to the settings) are
  given only to a person who has contributed accepted changes over time, whose identity is known to the owner, and
  who uses two-factor authentication. The owner reviews the list of collaborators when a release is made.
- **Releases** are made by `.github/workflows/release.yml` when a maintainer pushes a tag `vMAJOR.MINOR.PATCH`
  (see Releases in the [README](README.md)).
- **Review of changes**: every change to `main` is a pull request whose required checks must pass (tests, build,
  image, chart, govulncheck, golangci-lint, fuzz, release dry run, scripts). The maintainers review each other's
  changes by convention. An approval by a person other than the author is **not** enforced: there is one active
  author, and a rule that demands another person's approval would stop every merge.
- **Security reports** go as in [SECURITY.md](SECURITY.md).

## If one maintainer cannot go on

The project must be able to create and close issues, accept changes and release a version within a week of the loss
of either maintainer. What each task needs, and who can do it:

| Task | What it needs | Who can do it |
|---|---|---|
| create and close issues, label and answer | write access | either |
| review and merge a pull request | write access; the required checks pass | either |
| make a release | write access to push a tag; the steps in Releases of the README; the workflow builds, attests and publishes with the token of its own run | either |
| update the dependencies | Dependabot opens the pull requests; merge them | either |
| change the settings of the repository, the branch protection, the security settings, the packages, give or take access | admin | the owner only (a personal repository has no role between write and owner) |
| read private vulnerability reports | admin or security manager | the owner only |

Nothing else is needed: the CI keeps no secret that a person could lose, the project has no domain name, and the
licence (MIT) lets anyone who has the repository carry on.
