# Secrets and credentials

The policy of the project for the secrets it uses. Few are used.

| Secret | Where it lives | Who can read it | Rotation |
|---|---|---|---|
| The webhook URL of a user | A file named by `-webhook-url-file`, or `ESROR_WEBHOOK_URL`; never a flag (a process list shows flags) | The user who runs esror | The user replaces the file and restarts esror |
| The token of a release (`GITHUB_TOKEN`) | The release job only, for the length of the run | The job itself | It expires with the run; no long-lived secret exists |
| The maintainer's signing key (SSH) | The maintainer's machine | The maintainer | See Signed tags in [SECURITY.md](../SECURITY.md) |

- **Storing**: no secret is committed. GitHub secret scanning and push protection are on for the repository. A
  value that looks like a secret in a test is made up.
- **Accessing**: CI has no secret except the token of the run; a pull request run has read-only permissions and no
  secret.
- **Rotating**: a secret that leaks is replaced at once: for a webhook URL, by a new URL at its service; for the
  signing key, by a new key announced in the release notes and signed with the old one. A leak in the repository is
  reported as in [SECURITY.md](../SECURITY.md).
- **In the messages**: the dropped event can hold secrets, so it is sent only with `-include-sample`
  ([webhook.md](webhook.md)).
