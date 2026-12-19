# fleet-bom scan

36 findings (30 confirmed, 6 possible) in 4 repositories: 13 critical, 16 high, 7 medium, 0 low

## CRITICAL: NODE-26-JSON-PARSE: Node.js 26 JSON.parse memory corruption, remote code execution (CVE-2026-143945)

> Upgrade to Node.js 26.15.1 or later (27.0.0-alpha.0.4.0 for the 27 alphas) and rebuild every image. Rebuild images that use a floating tag such as node:26 as well: the tag only picks up the fix when the image is pulled again. Catching the exception around JSON.parse does not help. Node.js 24 and 22 are not affected.

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `payments-api:.github/workflows/ci.yml:22` | runtime `node` | `26.14.0` | `@acme/platform` `@acme/payments` | `matrix.node` |
| possible | `payments-api:.github/workflows/ci.yml:22` | runtime `node` | `26.x` | `@acme/platform` `@acme/payments` | `matrix.node`; `"26.x" can resolve to versions inside and outside the selected range` |
| confirmed | `payments-api:.nvmrc:1` | runtime `node` | `26.1.0` | `@acme/payments` | - |
| confirmed | `payments-api:Dockerfile:3` | image `node` | `26.1.0-alpine` | `@acme/payments` | `ARG NODE_VERSION` |
| possible | `payments-api:Dockerfile:11` | image `node` | `26-alpine` | `@acme/payments` | `"26-alpine" can resolve to versions inside and outside the selected range` |
| confirmed | `payments-api:deploy/chart/templates/deployment.yaml:92` | image `node` | `26.2.0-alpine` | `@acme/platform` | - |
| confirmed | `payments-api:deploy/chart/values.yaml:18` | image `node` | `26.14.1` | `@acme/platform` | - |
| possible | `payments-api:package.json:9` | runtime `node` | `>=26.0.0 <27` | `@acme/payments` | `">=26.0.0 <27" can resolve to versions inside and outside the selected range` |
| confirmed | `platform-infra:k8s/apps/report-cron.yaml:25` | image `node` | `26.0.0` | `@acme/platform` `@acme/sre` | - |
| confirmed | `platform-infra:terraform/services/ecs.tf:18` | image `node` | `26.9.0-slim` | `@acme/platform` | - |
| possible | `platform-infra:terraform/services/lambda.tf:5` | runtime `node` | `26` | `@acme/platform` | `lambda runtime`; `"26" can resolve to versions inside and outside the selected range` |
| possible | `web-frontend:.github/workflows/test.yml:39` | runtime `node` | `lts/*` | `@acme/web` | `version unknown: "lts/*" is an alias, not a pinned version` |
| confirmed | `web-frontend:docker/Dockerfile:11` | runtime `node` | `26.3.0-r0` | `@acme/platform` | `apk add` |

References:

- <https://nodejs.org/en/blog/vulnerability/december-2026-json-parse-vulnerability>
- <https://www.cve.org/CVERecord?id=CVE-2026-143945>

## HIGH: EKS-EOL-VERSIONS: Amazon EKS Kubernetes version out of standard support

> Upgrade the cluster to a version in standard support (1.35, 1.36 or 1.37 as of 2026-12-19), one minor version at a time.

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `platform-infra:terraform/eks/main.tf:5` | platform `eks` | `1.31` | `@acme/platform` | `var.cluster_version`; Out of support: extended support for 1.31 ended on 2026-11-26. AWS upgrades such control planes automatically. |

References:

- <https://docs.aws.amazon.com/eks/latest/userguide/kubernetes-versions.html>

## HIGH: GHA-DEPRECATED-NODE: Common GitHub Actions that run on Node.js 20 or older

> Move each action to the major version named in the finding's note, or later. For an action of your own, set runs.using to node24. Node.js 24 has been the runner default since 2026-06-16 and Node.js 20 was scheduled for removal from the runner on 2026-09-23. The rule compares major versions only: an older exact tag inside a current major can still run on an older Node.js, so check the action's action.yml when a workflow pins one. An action that is not in the rule's list is not reported.

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `payments-api:.github/workflows/ci.yml:37` | gha-action `actions/checkout` | `11bd71901bbe5b1630ceea73d27597364c9af683` | `@acme/platform` `@acme/payments` | `version from the comment after the pinned commit`; First major on Node.js 24: v5. |
| confirmed | `payments-api:.github/workflows/ci.yml:69` | gha-action `docker/build-push-action` | `v6` | `@acme/platform` `@acme/payments` | First major on Node.js 24: v7. |
| confirmed | `platform-infra:.github/workflows/plan.yml:24` | gha-action `hashicorp/setup-terraform` | `v3` | `@acme/platform` | First major on Node.js 24: v4. |
| confirmed | `web-frontend:.github/workflows/test.yml:25` | gha-action `actions/cache` | `v4` | `@acme/web` | First major on Node.js 24: v5. |
| confirmed | `web-frontend:.github/workflows/test.yml:37` | gha-action `actions/setup-node` | `v4` | `@acme/web` | First major on Node.js 24: v5. |

References:

- <https://blog.github.com/changelog/2025-09-19-deprecation-of-node-20-on-github-actions-runners/>

## HIGH: K8S-1.38-REMOVED-GATES: Feature gates removed in Kubernetes 1.38

> Remove these gates from every --feature-gates flag and featureGates map before upgrading to Kubernetes 1.38. A component that is given a gate it does not know refuses to start, whether the gate is set to true or to false.

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `platform-infra:k8s/control-plane/kube-apiserver.yaml:26` | k8s-feature-gate `DynamicResourceAllocation` | `true` | `@acme/platform` `@acme/sre` | `--feature-gates flag` |
| confirmed | `platform-infra:k8s/control-plane/kube-apiserver.yaml:26` | k8s-feature-gate `ServiceAccountTokenJTI` | `true` | `@acme/platform` `@acme/sre` | `--feature-gates flag` |
| confirmed | `platform-infra:k8s/control-plane/kube-controller-manager.yaml:23` | k8s-feature-gate `SeparateTaintEvictionController` | `true` | `@acme/platform` `@acme/sre` | `--feature-gates flag` |
| confirmed | `platform-infra:k8s/kubeadm/cluster.yaml:16` | k8s-feature-gate `CRDValidationRatcheting` | `true` | `@acme/platform` `@acme/sre` | `feature-gates argument` |
| confirmed | `platform-infra:k8s/kubeadm/cluster.yaml:28` | k8s-feature-gate `JobManagedBy` | `true` | `@acme/platform` `@acme/sre` | `feature-gates argument` |
| confirmed | `platform-infra:k8s/nodes/kubelet-config.yaml:17` | k8s-feature-gate `InPlacePodVerticalScaling` | `true` | `@acme/platform` `@acme/sre` | `featureGates map` |
| confirmed | `platform-infra:terraform/eks/main.tf:32` | k8s-feature-gate `KubeletTracing` | `false` | `@acme/platform` | `--feature-gates flag` |
| confirmed | `platform-infra:terraform/eks/main.tf:32` | k8s-feature-gate `NodeSwap` | `true` | `@acme/platform` | `--feature-gates flag` |

References:

- <https://github.com/kubernetes/kubernetes/blob/master/CHANGELOG/CHANGELOG-1.38.md>

## HIGH: PHP-8.2-EOL: PHP 8.2 reaches end of life on 2026-12-31

> Move to PHP 8.3 or later (8.3 has security support until 2027-12-31).

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `web-frontend:.github/workflows/test.yml:17` | runtime `php` | `8.1` | `@acme/web` | `matrix.php`; Already end of life, no security fixes (8.1 ended on 2025-12-31). |
| confirmed | `web-frontend:docs/examples/Dockerfile:2` | image `php` | `8.1-apache` | - | Already end of life, no security fixes (8.1 ended on 2025-12-31). |

References:

- <https://www.php.net/supported-versions.php>

## MEDIUM: EKS-EOL-VERSIONS: Amazon EKS Kubernetes version out of standard support

> Upgrade the cluster to a version in standard support (1.35, 1.36 or 1.37 as of 2026-12-19), one minor version at a time.

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `platform-infra:live/prod/eks/terragrunt.hcl:27` | platform `eks` | `1.32` | `@acme/platform` | In extended support, billed per cluster-hour. Extended support ends on 2027-03-23 for 1.32, 2027-07-29 for 1.33 and 2027-12-02 for 1.34. |
| confirmed | `platform-infra:terraform/eks/main.tf:63` | platform `eks` | `1.33` | `@acme/platform` | In extended support, billed per cluster-hour. Extended support ends on 2027-03-23 for 1.32, 2027-07-29 for 1.33 and 2027-12-02 for 1.34. |

References:

- <https://docs.aws.amazon.com/eks/latest/userguide/kubernetes-versions.html>

## MEDIUM: PHP-8.2-EOL: PHP 8.2 reaches end of life on 2026-12-31

> Move to PHP 8.3 or later (8.3 has security support until 2027-12-31).

| Match | Location | Component | Version | Owners | Notes |
|---|---|---|---|---|---|
| confirmed | `web-frontend:.github/workflows/test.yml:17` | runtime `php` | `8.2` | `@acme/web` | `matrix.php`; Security support ends on 2026-12-31. |
| confirmed | `web-frontend:.tool-versions:1` | runtime `php` | `8.2.27` | `@acme/web` | Security support ends on 2026-12-31. |
| possible | `web-frontend:composer.json:7` | runtime `php` | `^8.2` | `@acme/web-leads` | Security support ends on 2026-12-31.; `"^8.2" can resolve to versions inside and outside the selected range` |
| confirmed | `web-frontend:composer.json:32` | runtime `php` | `8.2.27` | `@acme/web-leads` | `config.platform`; Security support ends on 2026-12-31. |
| confirmed | `web-frontend:docker/Dockerfile:9` | image `php` | `8.2-fpm-alpine` | `@acme/platform` | Security support ends on 2026-12-31. |

References:

- <https://www.php.net/supported-versions.php>

## Notes

- unresolved: 1
