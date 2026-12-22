# Changelog

All notable changes to this project are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.2.2] - 2026-12-22

A scan can report more than before, so a CI job that passed can fail with this version.

### Added

- `java-version`, `ruby-version`, `dotnet-version`, `bun-version` and `deno-version` of setup actions are in the inventory.

### Fixed

These were missed without a warning, or with a note only:

- A runtime that a `RUN` heredoc installs after a text with an apostrophe (`Don't`) in a nested heredoc.
- The versioned packages of Wolfi and Chainguard images: `apk add nodejs-26 php-8.2 python-3.12`.
- A Kubernetes version inside an object that a module or Terragrunt is called with, such as that of a node group.
- Terraform code that Terragrunt writes with `generate`: its providers, modules and resources.
- A `lookup()` in `each.value` or in a table with an unknown key: every value it can give is reported as possible.
- A module with a database `engine` but no version, which is now an entry with an unknown version, and one with
  `engine_version` but no engine, which is a note.
- Images, charts and feature gates that a patch sets: JSON 6902 operations in a file or inline, and strategic-merge
  patches in a string, of Kustomize, Argo CD, Flux, Kyverno and Cluster API.
- What follows the end of a YAML document without a `---`, such as a second JSON value or a line with less indentation.
  The file is now reported as invalid and read line by line.
- An image behind a variable without braces, as in GitLab CI: `$CI_REGISTRY/node:26.1.0`. The variable is unknown, as
  `${CI_REGISTRY}` was. `node:26-$VARIANT` no longer counts as version 26.

Also fixed:

- `--org ""` next to `--repos`, or the reverse, is an error. The empty one was ignored, so that an unset variable in a CI
  job looked like a clean scan.
- A remote scan gives a note for each submodule, which it does not read, and a warning when GitHub leaves out repositories
  of an organisation because the token is not authorised for its single sign-on. It reads the default branch also when a
  tag has the same name.
- An apt pin such as `nodejs=26.1*` stands for 26.10 to 26.19 too.
- A byte order mark in CODEOWNERS no longer disables its first line.
- The warning about an unknown YAML anchor does not repeat its name, which can be a secret (`password: *hunter2`).
- The Action cuts a job summary that GitHub would drop because it has more than 1 MiB, and sets the output `sarif-file`
  only when there is a report.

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

[Unreleased]: https://github.com/alexremn/fleet-bom/compare/v0.2.2...HEAD
[0.2.2]: https://github.com/alexremn/fleet-bom/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/alexremn/fleet-bom/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/alexremn/fleet-bom/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/alexremn/fleet-bom/releases/tag/v0.1.0
