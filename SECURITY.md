# Security Policy

## Supported Versions

Until the first stable release, only the latest tagged release receives
security fixes.

| Version | Supported |
|---------|-----------|
| latest release | yes |
| older tags | no |

## Reporting a Vulnerability

Please report security issues **privately** via GitHub Security Advisories
("Report a vulnerability" on the repository's Security tab), or by email to
`security@doneright.dev` if advisories are unavailable.

Do **not** open a public issue for a vulnerability.

**Response SLA:**

- Acknowledgement within **3 business days**.
- Triage and initial assessment within **10 business days**.
- Coordinated disclosure once a fix is available; we credit reporters who want it.

## Scanned Repositories Are Untrusted Input

fleet-bom reads repositories that other people write. It only parses their
files: it does not run their code, build their images, render their charts with
Helm, or run Terraform. Text taken from them (names, versions, paths, owners) is
escaped for the format it is written to: terminal control and bidirectional
characters in `human` and `markdown`, formulas in `csv`, and workflow commands
in `github`.

A file that makes fleet-bom crash, hang, execute something, read outside the
scanned directories, or smuggle a command into a report is a vulnerability.
Please report it.

## The GitHub Token

- Scans of local directories need no token and make no network request.
- `--org` and `--repos` read `GITHUB_TOKEN` (or `GH_TOKEN`) from the environment.
  It is sent only to the GitHub API at `GITHUB_API_URL` (default
  `https://api.github.com`) and never written to a report or a log. If it goes
  anywhere else, that is a vulnerability.
- Reading is all fleet-bom does. Use a fine-grained token with read-only
  **Contents** and **Metadata** access to the repositories you scan.

## Reports

A report lists which outdated versions run where, and who owns them. It quotes
image references, versions and feature gates as they are written in the scanned
files, so it is as sensitive as the repositories it covers. Mind where a workflow
puts it: the job summary, the annotations and uploaded files are visible to everyone
who can see the workflow run.

## The GitHub Action

The action builds fleet-bom from its own source at the ref you pin, never from
the workspace, and passes inputs to the shell only through environment
variables. Pin it to a full commit SHA. It needs no permission beyond reading the
checked-out code; it uploads nothing itself.

**A pull request can hide files from the scan.** The `.fleet-bom-ignore` and
`.gitignore` files of the workspace are honoured, and in a pull request they are
the pull request's own. fleet-bom also skips a file that `.gitignore` matches
even if it is committed. Where the check must not be bypassed, list both names
in `CODEOWNERS` and turn on "Require review from Code Owners" for the branch:

```
.fleet-bom-ignore  @org/security
.gitignore         @org/security
```
