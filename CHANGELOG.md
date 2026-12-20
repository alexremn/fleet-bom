# Changelog

All notable changes to this project are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.2.1] - 2026-12-20

### Security

- A token that stands as the user name of an image or chart reference is left out of all outputs also when the host is a
  short name (`FROM token@registry/node:26.1.0`) or when nothing follows the host (`repo: token@charts.example.com`).
  `FROM token@ghcr.io` was reported as an image with the token as its name; it names no image and is now a note.
- The same for a token with a `/` in it, also in a workflow (`uses: docker://to/ken@ghcr.io/node:26.1.0`).

## [0.2.0] - 2026-12-19

### Added

- `GHA-DEPRECATED-NODE` knows 62 more actions, such as `softprops/action-gh-release`, `github/codeql-action/*` and
  `google-github-actions/auth`. The rule covers a list of common actions; the report and the README now say so.
- The charts that Argo CD, Flux, Kustomize (`helmCharts`) and Terraform (`helm_release`) install are in the inventory as
  `helm-chart`, and the images that an Argo CD source gives to Kustomize as `image`.
- The date of the built-in rules in `catalog list` (`built_in_as_of` in JSON).
- `fleet-bom --version`.

### Changed

- **Breaking: the GitHub Action is at the root of the repository.** Change `uses: alexremn/fleet-bom/action@v0.1.0` to
  `uses: alexremn/fleet-bom@v0.2.0`. Workflows pinned to v0.1.0 keep working. A Dependabot update keeps the old
  path and then fails, so edit the line by hand.
- `fleet-bom version` prints a second line, the date of the built-in rules.
- `PHP-8.2-EOL` is `high` for PHP 8.2 too, which was `medium`. Its text holds before and after 2026-12-31.

### Security

- A user name, password or query in an address of a scanned file, such as the `repository` of a chart dependency or
  `FROM user:password@host/node:26.1.0`, was printed in reports, notes and warnings. All outputs now leave it out.
  Text that is not a valid address can still keep it, and so can a user name without `https://` before a host without a
  dot or port (`token@registry/node:26`) or without a path (`token@charts.example.com`).

### Fixed

- A YAML file without `apiVersion` that cannot be parsed, such as a broken Compose file, makes the scan incomplete (exit
  code 1 when nothing matches). It was called a template, and the scan exited with 0. Templates are still a note: those
  with `{{ }}`, `{% %}`, `<% %>`, `%{ }`, `[% %]`, `[[ ]]`, `@NAME@` or `%NAME%`. A template in another style that is not
  valid YAML, such as `<< >>` or Velocity, now makes the scan incomplete; put it in an ignore file.
- `imageName`, `imageRepository` and `imageRepo` with `imageTag` (and `image_name` with `image_tag`, and so on) in values
  and other YAML files are read as an image.
- `node:krypton`, `lts/krypton` and the other codenames of Node.js stand for their major version. They were possible
  matches of every rule about Node.js.
- `EKS-EOL-VERSIONS` gave 1.30 and older the end date of 1.31.

## [0.1.0] - 2026-12-19

First release.

### Added

- `fleet-bom scan`: every place that a rule of the catalog selects, in Dockerfiles, Kubernetes manifests, Helm
  charts, Terraform and Terragrunt files, GitHub Actions workflows and runtime manifests, with its owner from
  CODEOWNERS.
- `fleet-bom query`: the same search for one component, feature gate or advisory, without a rule.
- `fleet-bom catalog list` and `catalog validate`; custom rules with `--catalog`.
- Built-in rules: `EKS-EOL-VERSIONS`, `GHA-DEPRECATED-NODE`, `K8S-1.38-REMOVED-GATES`, `NODE-26-JSON-PARSE`,
  `PHP-8.2-EOL`.
- Output as human text, JSON, Markdown, CSV, SARIF and GitHub workflow commands. Text from Helm values and Terraform
  variables that could be a secret is not printed.
- `--org` and `--repos`: repositories read through the GitHub API, without cloning.
- A GitHub Action in `action/`.

[Unreleased]: https://github.com/alexremn/fleet-bom/compare/v0.2.1...HEAD
[0.2.1]: https://github.com/alexremn/fleet-bom/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/alexremn/fleet-bom/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/alexremn/fleet-bom/releases/tag/v0.1.0
