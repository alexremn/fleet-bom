# Examples

- [`fleet/`](fleet): four small repositories with outdated versions in realistic places. `ledger-batch` is clean.
- [`catalog/acme.yaml`](catalog/acme.yaml): a custom rule.
- [`expected/`](expected): the reports of the commands below, and `findings.tsv`, the list of what a scan has to
  find. That list was derived from the files, not from a report; the tests compare every reported line with it.

Run the commands from the root of this repository. The shell expands `examples/fleet/*` to the four directories, and
each one is a repository named after its directory.

## Scan with the built-in rules

```console
$ fleet-bom scan examples/fleet/* 2>/dev/null | tail -n 1
36 findings (30 confirmed, 6 possible) in 4 repositories: 13 critical, 21 high, 2 medium, 0 low
```

The whole report: [human](expected/scan.txt), [JSON](expected/scan.json), [Markdown](expected/scan.md),
[CSV](expected/scan.csv), [SARIF](expected/scan.sarif), [workflow commands](expected/scan.github.txt).

The files hold what goes to stdout. The notes that the commands print on stderr, here
`note: 1 reference could not be resolved statically (see -o json)`, are left out. The version in the JSON and SARIF
reports is `dev`, where a release has its number.

What is *not* in it matters as much: `node:26.15.1-bookworm` has the fix, `quay.io/calico/node` is not Node.js,
PHP 8.3 is supported, and `DisableCloudProviders` was removed in Kubernetes 1.33, not 1.38.

## Scan with a custom rule

```console
$ fleet-bom scan --catalog examples/catalog --only ACME-K8S-REMOVED-APIS examples/fleet/*
HIGH  ACME-K8S-REMOVED-APIS  Kubernetes API versions that current clusters no longer serve
  confirmed  platform-infra:k8s/apps/pdb.yaml:1  k8s-api policy/v1beta1/PodDisruptionBudget -  @acme/platform @acme/sre
             Not served since Kubernetes 1.25.
  fix: Move PodDisruptionBudget to policy/v1 and CronJob to batch/v1. Both replacements have been served since Kubernetes 1.21. PodSecurityPolicy has no replacement in policy/v1: use Pod Security Admission instead.

1 finding (1 confirmed, 0 possible) in 4 repositories: 0 critical, 1 high, 0 medium, 0 low
note: 1 reference could not be resolved statically (see -o json)
$ echo $?
2
```

## Query

| Command | Report |
|---------|--------|
| `fleet-bom query "node@>=26.0.0 <26.3.1" examples/fleet/*` | [query-node-range.txt](expected/query-node-range.txt) |
| `fleet-bom query "image:node@26.*" examples/fleet/*` | [query-node-images.txt](expected/query-node-images.txt) |
| `fleet-bom query "k8s-feature-gate:DisableCloudProviders" examples/fleet/*` | [query-feature-gate.txt](expected/query-feature-gate.txt) |
| `fleet-bom query K8S-1.38-REMOVED-GATES examples/fleet/*` | [query-advisory.txt](expected/query-advisory.txt) |
| `fleet-bom query "node@>=30" examples/fleet/*` | [query-unknown-versions.txt](expected/query-unknown-versions.txt) |

The last one finds `lts/*`: nobody can tell from the file which version that is.

## Update the reports

After a change in fleet-bom that is meant to change them (the target runs in Docker):

```bash
make test PKG="./cmd/fleet-bom -update"
```

This also rewrites the output in the two READMEs. Read the diff: the tests on `findings.tsv` still have to pass.
