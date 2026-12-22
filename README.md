# fleet-bom

[![release](https://img.shields.io/github/v/release/alexremn/fleet-bom?sort=semver&color=blue)](https://github.com/alexremn/fleet-bom/releases)
[![CI](https://github.com/alexremn/fleet-bom/actions/workflows/ci.yml/badge.svg)](https://github.com/alexremn/fleet-bom/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/alexremn/fleet-bom.svg)](https://pkg.go.dev/github.com/alexremn/fleet-bom)
[![License](https://img.shields.io/github/license/alexremn/fleet-bom)](LICENSE)

> Where, across our repositories, does this affected runtime, deprecated cloud version or removed Kubernetes
> feature gate actually run, and who owns each place?

fleet-bom parses the files of one or many repositories and lists every place that an advisory or a query selects,
as `repository:file:line` with the owner from CODEOWNERS. It reads:

- **Dockerfiles and Containerfiles** (`Dockerfile-dev` and similar names too): base images with `ARG` defaults,
  `COPY --from` images, runtimes installed with `apk` and `apt`.
- **Kubernetes and Helm**: images (init containers and sidecars included), feature gates, `apiVersion`s, charts,
  templates, values files of any name, the version in an eksctl `ClusterConfig`, Kustomize `images:` and `helmCharts:`.
  The charts of Argo CD Applications and ApplicationSets and of Flux HelmReleases.
- **Other YAML files**: the `image` keys, for example of docker-compose, GitLab CI and CircleCI. In any YAML file, values
  files included, also the pairs `repository` and `tag`, and `imageName`, `imageRepository` or `imageRepo` and `imageTag`.
- **Terraform, OpenTofu and Terragrunt** (`*.tf`, `*.tofu`, `*.hcl`, with `*.tfvars` and `*.tfvars.json`): provider
  constraints, EKS, RDS and Aurora versions, the charts of `helm_release`, Lambda runtimes, ECS and Cloud Run images, feature gates in user data.
  Module and Terragrunt inputs with an image: `image`, `image_uri`, `*_image`, or a name and tag pair such as
  `image_name` and `image_tag`. For container definitions and user data, the files named by `file()` and `templatefile()` are read too.
- **GitHub Actions**: `uses:`, the inputs `node-version`, `go-version`, `python-version`, `php-version`, `java-version`,
  `ruby-version`, `dotnet-version`, `bun-version` and `deno-version` with their matrix, job and service containers,
  local actions.
- **Runtime manifests**: `package.json`, `.nvmrc`, `.node-version`, `go.mod`, `pyproject.toml`,
  `.python-version`, `composer.json`, `.tool-versions`.

It scans directories offline. Only `--org` and `--repos` use the network. It runs nothing that it finds.

![fleet-bom listing the EKS clusters out of standard support and the places that use an affected Node.js version, each with its owner](docs/demo.gif)

## Install

Homebrew, on macOS and Linux:

```bash
brew install alexremn/tap/fleet-bom
```

With Go 1.26.8 or later:

```bash
go install github.com/alexremn/fleet-bom/cmd/fleet-bom@latest
```

Or download the archive for Linux, macOS or Windows (amd64 and arm64) from the
[releases page](https://github.com/alexremn/fleet-bom/releases).

### Verify a download

Each release has a `checksums.txt` with a keyless [cosign](https://github.com/sigstore/cosign) signature, an SBOM for
each archive, and build provenance that GitHub attests:

```bash
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github\.com/alexremn/fleet-bom/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --check --ignore-missing checksums.txt    # macOS: shasum -a 256 --check --ignore-missing checksums.txt
gh attestation verify fleet-bom_*.tar.gz --repo alexremn/fleet-bom
```

## Quickstart

[`examples/fleet/`](examples/fleet) holds four small repositories. From the root of this one:

```console
$ fleet-bom scan --only EKS-EOL-VERSIONS examples/fleet/*
HIGH  EKS-EOL-VERSIONS  Amazon EKS Kubernetes version out of standard support
  confirmed  platform-infra:terraform/eks/main.tf:5  platform eks 1.31 (var.cluster_version)  @acme/platform
             Out of support: extended support ended on 2026-11-26 for 1.31, and earlier for older versions. AWS upgrades such control planes automatically.
  fix: Upgrade the cluster to a version in standard support (1.35, 1.36 or 1.37 as of 2026-12-19), one minor version at a time.

MEDIUM  EKS-EOL-VERSIONS  Amazon EKS Kubernetes version out of standard support
  confirmed  platform-infra:live/prod/eks/terragrunt.hcl:27  platform eks 1.32  @acme/platform
             In extended support, billed per cluster-hour. Extended support ends on 2027-03-23 for 1.32, 2027-07-29 for 1.33 and 2027-12-02 for 1.34.
  confirmed  platform-infra:terraform/eks/main.tf:63         platform eks 1.33  @acme/platform
             In extended support, billed per cluster-hour. Extended support ends on 2027-03-23 for 1.32, 2027-07-29 for 1.33 and 2027-12-02 for 1.34.

3 findings (3 confirmed, 0 possible) in 4 repositories: 0 critical, 1 high, 2 medium, 0 low
note: 1 reference could not be resolved statically (see -o json)
$ echo $?
2
```

Without `--only` every rule of the catalog is evaluated; [`examples/expected/`](examples/expected) has that report
in all formats.

`fleet-bom scan ./repos` over a directory of clones scans each clone as a repository of its own. Directories without
`.git` count as one repository, named after the argument, so their own workflows and CODEOWNERS files are not found.
Pass each of them, as with `examples/fleet/*` above.

## Queries

`fleet-bom query <expression> [paths...]` searches without a rule. Quote the expression: the shell reads `<` and
`>` as redirections.

| Expression | Selects |
|------------|---------|
| `node@>=26.0.0 <26.15.1` | a component by name and version, whatever its kind: images, `.nvmrc`, `engines`, setup-node, Lambda |
| `image:node@26.*` | one kind only |
| `k8s-feature-gate:DisableCloudProviders` | a feature gate, set to true or to false |
| `K8S-1.38-REMOVED-GATES` | what that rule of the catalog selects |

```console
$ fleet-bom query "node@>=26.0.0 <26.15.1" examples/fleet/* 2>/dev/null | tail -n 1
13 findings (8 confirmed, 5 possible) in 4 repositories
$ fleet-bom query "image:node@26.*" examples/fleet/* 2>/dev/null | tail -n 1
7 findings (7 confirmed, 0 possible) in 4 repositories
$ fleet-bom query "k8s-feature-gate:DisableCloudProviders" examples/fleet/*
QUERY  k8s-feature-gate:DisableCloudProviders
  confirmed  platform-infra:k8s/control-plane/kube-controller-manager.yaml:23  k8s-feature-gate DisableCloudProviders=false (--feature-gates flag)  @acme/platform @acme/sre

1 finding (1 confirmed, 0 possible) in 4 repositories
note: 1 reference could not be resolved statically (see -o json)
$ fleet-bom query K8S-1.38-REMOVED-GATES examples/fleet/* 2>/dev/null | tail -n 1
8 findings (8 confirmed, 0 possible) in 4 repositories: 0 critical, 8 high, 0 medium, 0 low
```

- The kinds are `runtime`, `image`, `gha-action`, `gha-runtime`, `k8s-feature-gate`, `k8s-api`, `platform`,
  `terraform-provider` and `helm-chart`. Further examples: `platform:eks@<1.35`, `gha-action:actions/*@<5`,
  `k8s-api:policy/v1beta1/*`, `terraform-provider:hashicorp/aws@<6`.
- A name may contain `*`, which stops at `/`. An image goes by its last path segment (`node` finds
  `registry.example.com/base/node`) and by any longer end of its path.
- Versions take `=`, `!=`, `<`, `<=`, `>`, `>=`, `^`, `~`, `~>`, `26.x`, a space or comma for AND and `||` for OR.
- Without `@` every version matches, so `fleet-bom query node` is an inventory.

A query that finds nothing says on stderr what does have that name, so that a wrong kind or a range that is too
narrow is not mistaken for "not used":

```console
$ fleet-bom query "php@>=9" examples/fleet/*
no findings in 4 repositories (45 files, 91 components)
note: 1 reference could not be resolved statically (see -o json)
note: 8 components are named "php", but not with the kind and version of the query: 6 runtime, 2 image
```

## Confirmed and possible

A declaration often stands for many versions: `node:26-alpine`, `^8.2`, `lts/*`.

- **confirmed**: every version it can resolve to is selected.
- **possible**: some are and some are not, or the version cannot be read from the file. The report says which.

A declared range does not match a prerelease unless it names one: `>=26.15.1` is not affected by a rule that also
selects alphas of 27.0.0, `>=27.0.0-alpha.0` possibly is.

A possible finding counts for the exit code like a confirmed one: an unknown version is not a clean one.

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | everything was read and nothing matched (for `scan`: nothing at or above `--fail-on`) |
| 2 | at least one match (for `scan`: at or above `--fail-on`) |
| 1 | an error, or the scan was incomplete and 2 does not apply |

A scan is incomplete when a file cannot be read or parsed, when a size cap is reached, or when a remote repository
cannot be fetched in full. The caps are 10 MiB for a file, 256 MiB for a remote repository, and a limit on the
Terraform code of one directory. The report is still printed, with a warning for each problem on stderr. Put files
that need no scan in an ignore file. Finding nothing that could be scanned is an error too.

A template is often not valid YAML before a tool fills it in. Outside of values files, a template is read line by line,
which gives a note and not an incomplete scan. These styles are recognised, where YAML cannot hold them:

- `{{ }}` of Helm, Go templates, Jinja and Mustache, at the start of a line or value or after a closed value;
- `{% %}` and `{# #}` of Jinja, `<% %>` of ERB, `%{ if }` and a line with only `${ }` of `templatefile()`;
- `[% %]` on a line of its own, and `[[ ]]` with a statement of Go templates (`[[ if .x ]]`, `[[ end ]]`);
- the placeholders `@NAME@` and `%NAME%` as a value.

A file in another style, such as `<< >>` or Velocity, that is not valid YAML is reported as a broken one and makes the
scan incomplete: put it in an ignore file. A broken YAML file that names no image, chart, `apiVersion` or feature gate
is not parsed and gives no warning.

An image name that cannot be resolved is a note, and so is a directory that looks like a repository of its own.
Notes are counted on stderr, listed by `-o json`, and do not change the exit code.

`scan` has two thresholds, both `low` by default:

- `--severity <level>` hides findings below the level.
- `--fail-on <level>` sets which of the **reported** findings lead to exit code 2. A hidden finding never does.

## Catalog

```console
$ fleet-bom catalog list
ID                      SEVERITY  CATEGORY      SOURCE    TITLE
EKS-EOL-VERSIONS        high      eol           embedded  Amazon EKS Kubernetes version out of standard support
GHA-DEPRECATED-NODE     high      deprecation   embedded  Common GitHub Actions that run on Node.js 20 or older
K8S-1.38-REMOVED-GATES  high      feature-gate  embedded  Feature gates removed in Kubernetes 1.38
NODE-26-JSON-PARSE      critical  cve           embedded  Node.js 26 JSON.parse memory corruption, remote code execution (CVE-2026-143945)
PHP-8.2-EOL             high      eol           embedded  PHP 8.2 and older get no security fixes after 2026-12-31

The built-in rules state the facts as of 2026-12-19.
```

Deprecated Kubernetes `apiVersion`s are in the inventory, but no built-in rule selects them: use a custom rule like
the one in [`examples/catalog/acme.yaml`](examples/catalog/acme.yaml).

`--only <id,...>` evaluates only the rules named. `--catalog <file-or-directory>` adds your own and may be
repeated; a rule with the ID of a built-in one replaces it.

```yaml
schema_version: 1
rules:
  - id: ACME-REDIS-6                # upper case, digits, "." "-" "_"
    title: Redis 6 images are no longer allowed
    severity: medium                # low, medium, high, critical
    category: eol                   # cve, deprecation, feature-gate, eol
    matchers:                       # one match is enough
      - kind: image                 # optional; without it any kind matches
        names: [redis, "acme/redis-*"]
        version: "<7"               # optional; without it every version matches
        severity: high              # optional; overrides the severity of the rule
        note: Shown with the finding.
    remediation: Move to the platform team's Redis 7 image.
    references:
      - https://example.com/policies/redis
```

Check the file before you use it; [`examples/catalog/acme.yaml`](examples/catalog/acme.yaml) is a working one:

```console
$ fleet-bom catalog validate examples/catalog/acme.yaml
ok: examples/catalog/acme.yaml (1 rule)
```

A misspelt key, a bad version range and an ID that is used twice are errors. [`catalog/schema.json`](catalog/schema.json)
is the JSON Schema for editors. The built-in rules state the facts as of 2026-12-19 and are updated with fleet-bom
itself, not over the network.

## Choosing files

- `.gitignore` files are honoured, except for the global one of the machine.
- `.fleet-bom-ignore` at the root of a repository leaves out more, in the same syntax. `--ignore-file <file>`
  applies one such file to every repository of the run.
- `.git`, `node_modules`, `vendor`, `.terraform` and `.terragrunt-cache` are never read.

Owners come from the first of `.github/CODEOWNERS`, `CODEOWNERS` and `docs/CODEOWNERS`, by GitHub's rules: the last
matching line wins. A file without an owner shows `-`.

## Scanning GitHub without cloning

```bash
export GITHUB_TOKEN=...   # GH_TOKEN works as well
fleet-bom scan --org acme
fleet-bom query "node@26" --repos acme/api,acme/web
```

This reads the default branch through the REST API. `--org` skips archived repositories; `--repos` reads whatever it
names. For a fine-grained token, read-only **Contents** and **Metadata** are enough. Set `GITHUB_API_URL` for GitHub
Enterprise Server (`https://host/api/v3`).

The cost is one request per repository and one per file that is read: a repository with 30 such files costs 31
requests. `--repos` needs one more per repository, `--org` one per 100 repositories of the organisation. A personal token has 5,000 requests per hour, which is about 160 repositories of that size. When the limit
is reached, each repository that was not finished gets a warning and the scan is incomplete; a new run starts from
the beginning. For a larger organisation, scan clones.

## Output

`-o`, `--output`: `human` (default), `json`, `markdown`, `csv`, `sarif` or `github` (annotations in a workflow log).
The report goes to stdout, warnings and notes to stderr. The same input gives the same bytes: no time stamps and no
absolute paths.

Helm values and Terraform variables can hold secrets. A version that comes from one is printed only when it looks like
a version. An image name from a values or variable file is replaced by the expression that refers to it, for example
`${var.repo}`, unless it is a well-known image or the value of a Helm key that is reported anyway, such as
`repository`. Queries and rules still match the real name.

User name, password, query and fragment are removed from every address, wherever it comes from:
`https://user:password@host/x?token=...` is shown as `https://host/x`. Text that is not a valid address can keep them, such as
`//user:password@host/x`, a password with a space, `"` or `<` in it, or an image without a
registry path, such as `token@node:26`.

- `json` has a `schema_version`, and is the only format that gives the text of each note.
- `csv` does not say that a scan was incomplete; check the exit code. A cell that starts with `=`, `+`, `-` or `@`,
  as every owner does, gets a leading apostrophe, because a spreadsheet could run it as a formula. Scripts should
  read `json`.
- `sarif` has one run per repository, with paths relative to its root.
- `github` prints every finding, but GitHub shows at most 10 error, 10 warning and 10 notice annotations for a step and
  50 for a job ([limits](https://github.com/actions/toolkit/blob/main/docs/problem-matchers.md#limitations)). The job
  summary of the Action has all findings up to 1 MB, which is several thousand; a longer one is cut and says so.

A report tells where outdated software runs. Treat it accordingly; see [SECURITY.md](SECURITY.md).

## GitHub Action

```yaml
name: fleet-bom
on: pull_request
permissions:
  contents: read
jobs:
  scan:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version: "1.26"
          check-latest: true
          cache: false
      - uses: alexremn/fleet-bom@v0.2.2 # better: the full commit SHA of the release
        with:
          fail-on: critical
```

The Action builds fleet-bom from its own source at the ref you pin, hence the Go step; `binary` names an existing
executable instead. It writes the report to the job summary, annotates the lines, and ends with the exit code of the
scan. It does not upload anything: the output `sarif-file` is the path for `github/codeql-action/upload-sarif`. All
inputs are in [`action.yml`](action.yml).

In v0.1.0 the Action has another path: `uses: alexremn/fleet-bom/action@v0.1.0`. Dependabot changes the version and not
the path, so a workflow with the old path needs an edit by hand.

## Limits

fleet-bom reads files; it does not render charts, plan Terraform or ask a registry what a tag points to. These are
not covered, and most of them give no warning.

Not read at all:

- `*.gotmpl`, `*.tf.json`, `.terraform.lock.hcl`, `go.work`, `mise.toml`.
- Kubernetes manifests and kubelet configurations in JSON, systemd drop-ins and environment files of the kubelet.
- The strings in a GitLab CI `services` list.
- Values files: an image under a key that names neither an image nor a repository (`container: node:26`), and a plain
  list of images (`images: [node:26]`).
- Files that Terraform passes to any other argument than container definitions and user data, with the feature gates
  in them. Hidden and ignored files and symbolic links are not read there either, which gives a note.
- Terraform and Terragrunt inputs of the form `image = { repository = ..., tag = ... }`. They give no note.
- In Terraform modules and Terragrunt inputs: a nested argument that is not known at all
  (`eks_managed_node_groups = var.groups` without a default), versions in `yamldecode()` or behind a splat, `engine` and
  `engine_version` in a nested object. They give no note.
- Files that Terragrunt generates under another name than `*.tf` or `*.tofu`. `contents` from a function such as
  `templatefile()` give a note.
- Images named only in container arguments or environment variables of Kubernetes manifests, and manifests in the `data`
  of a ConfigMap or Secret.
- Helm values that an Argo CD or Flux object holds as a string (`values: |`); an image in one is counted in a note.
  Argo CD `helm.parameters` are not read and give no note.
- Patches: an operation whose whole path is templated or that stands in a list under a key without "patch" in its name,
  inline `transformers` and `generators` of Kustomize, patch files in JSON, and an operation that sets only the version
  of a chart. An operation that sets only an image tag is a note.
- Charts of Helmfile, of the Flux `OCIRepository` that a HelmRelease names in `chartRef`, of an Argo CD source without
  `chart` (a chart in a Git repository), and of commands such as `helm install`.
- Runtimes installed with `dnf`, `yum`, `microdnf` or `curl`.
- The runtime in an image of another name: `wordpress:6.8-php8.2-apache` is `wordpress`, not PHP.
- `volta` and `devEngines` in `package.json`, `require-dev` in `composer.json`, Poetry group dependencies.
- Workflow files outside `.github/workflows` at the root of the repository.
- Directories named `vendor` and the others under [Choosing files](#choosing-files), with any repository in them.
- Symbolic links. A note counts them, except for links to directories in a remote scan.

Read only in part:

- At most 200,000 components and notes each from the Dockerfiles, the workflows and actions, the other YAML files, the
  Terraform files and the runtime manifests of a repository, and 16 MiB of workflows and actions; beyond that the scan
  is incomplete.
- An image whose registry or path is not resolved matches a query that names a registry as possible only.
- Terraform variables are resolved within one directory. A version that a module receives from its caller is
  reported as possible inside the module.
- A `cluster_version` input of a module, where nothing names the platform, is assumed to be EKS if it has the form
  `1.NN`. It is reported as possible, with the reason "assumed to be EKS".
- Code that Terragrunt generates is read also with `disable = true`, and with both sides of a `%{ if }`. Its variables
  are not filled from `inputs`.
- An RDS or Lambda version that is not resolved is a note, while an unresolved EKS version is a possible finding.
- Values that set only an image tag, as an umbrella chart does for its dependencies, are a note: the image is unknown.
- `--build-arg` values are unknown; the `ARG` default is used.
- The lines of a heredoc in `RUN` are read as commands, because they can be a script. An install command in a text that is
  only written to a file is reported too.
- Hyphen ranges (`1.2 - 1.4`) are not understood: possible when declared, an error in a rule or query.
- Options that allow prereleases without naming one (`allow-prereleases: true` of setup-python, an open Composer or
  PEP 440 range) are treated as releases only, so a rule or query that selects only prereleases does not match them.
- In a workflow, `container: ${{ matrix.x }}` where `x` is an object is a note. What workflows of other
  repositories pass to a reusable workflow is not known.
- `GHA-DEPRECATED-NODE` knows the common actions listed in [its file](catalog/gha-deprecated-node.yaml). Any other
  published action is in the inventory, but is not reported and gives no note. It compares major versions: an old exact
  tag within a current major can still use an old Node.js.

Local and remote scans differ:

- A tracked file that matches `.gitignore` is skipped locally and scanned remotely.
- Scripts and JSON files named by `file()` and `templatefile()` are read locally only; a remote scan gives a note.
- Submodules are read locally when they are checked out. A remote scan skips them, which gives a note.
- Scanning a sub-directory of a repository loses the CODEOWNERS and `.gitignore` files above it, and paths are
  relative to that sub-directory. Scan the root.
- `--org` cannot tell that the token does not see a private repository; it is simply missing.
- GitHub rejects a SARIF file with more than 20 runs, which is more than 20 repositories here.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) and the [Code of Conduct](CODE_OF_CONDUCT.md). Changes are in [CHANGELOG.md](CHANGELOG.md).

## License

[Apache-2.0](LICENSE). The release archives hold the licences of the linked modules in `third_party_licenses/`. One of
them, [hashicorp/hcl](https://github.com/hashicorp/hcl), is under MPL-2.0; its source is at that link, unmodified.
