# fleet-bom scan

6 findings (4 confirmed, 2 possible) in 2 repositories: 2 critical, 1 high, 1 medium, 1 low

**SCAN INCOMPLETE: 1 problem, see the warnings**

## CRITICAL: NODE-26-JSON-PARSE: Node.js 26 JSON.parse memory corruption (CVE-2026-143945)

> Upgrade to Node.js 26.15.1 or later. Rebuild every image that bundles Node.js.

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `payments-api:Dockerfile:5` | image `node` | `26.1.0-alpine` | `@acme/payments` | `ARG NODE_VERSION` |
| possible | `payments-api:Dockerfile:12` | image `node` | `26-alpine` | `@acme/platform` `@acme/payments` | `"26-alpine" can resolve to versions inside and outside the selected range` |

References:

- <https://nodejs.org/en/blog/vulnerability/>
- <https://example.com/advisory?id=1&lang=en>

## HIGH: EKS-EOL-VERSIONS: EKS versions out of standard support

> Upgrade the control plane one minor version at a time.

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `platform-infra:terraform/eks/main.tf:7` | platform `eks` | `1.31` | `@acme/platform` | `var.cluster_version`; extended support ended |

References:

- <https://docs.aws.amazon.com/eks/latest/userguide/kubernetes-versions.html>

## MEDIUM: EKS-EOL-VERSIONS: EKS versions out of standard support

> Upgrade the control plane one minor version at a time.

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| possible | `platform-infra:live/prod/eks/terragrunt.hcl:21` | platform `eks` | - | - | in extended support, billed extra; `version unknown: not resolved statically` |

References:

- <https://docs.aws.amazon.com/eks/latest/userguide/kubernetes-versions.html>

## LOW: ACME-OLD\_CHART: Charts from the \*old\* registry

> Use the new registry.

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `payments-api:deploy/chart/Chart.yaml:9` | helm-chart `redis` | `17.0.0` | `dev@example.com` | - |

References:

- <https://wiki.example.com/charts>

## QUERY: `gha-action:actions/*@<5`

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `platform-infra:.github/workflows/plan.yml:14` | gha-action `actions/checkout` | `v4` | - | - |

## Warnings

- `platform-infra:k8s/broken.yaml:4`: `yaml: did not find expected key` (parse-error)

## Notes

- unresolved: 1
