# Changelog

All notable changes to this project are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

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

[Unreleased]: https://github.com/alexremn/fleet-bom/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/alexremn/fleet-bom/releases/tag/v0.1.0
