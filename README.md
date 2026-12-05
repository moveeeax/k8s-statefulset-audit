# k8s-statefulset-audit

[![ci](https://github.com/moveeeax/k8s-statefulset-audit/actions/workflows/ci.yml/badge.svg)](https://github.com/moveeeax/k8s-statefulset-audit/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/go-1.22%2B-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![License: MIT](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

Audits StatefulSet manifests offline and reports the configuration mistakes that only
hurt during a rolling update or a node loss.

A misconfigured Deployment gets rescheduled and forgotten. A misconfigured StatefulSet
loses data or wedges halfway through a rollout. StatefulSets carry the guarantees nothing
else does - stable network identity, stable storage, ordered rollout - and every one of
them depends on configuration that Kubernetes will not enforce for you. `serviceName` can
point at a Service that does not exist, and pod DNS silently never resolves. `OnDelete`
means a rollout applies and then waits forever for a human. A `partition` left above zero
pins the lower ordinals to the old image. None of it shows up in `kubectl get sts`.

This reads the YAML already in git. No cluster, no kubeconfig, no `terraform`-style init.

## Install

```sh
go install github.com/moveeeax/k8s-statefulset-audit/cmd/k8s-statefulset-audit@latest
```

Or build from a checkout:

```sh
go build -o k8s-statefulset-audit ./cmd/k8s-statefulset-audit
```

## Usage

```sh
k8s-statefulset-audit --from-files manifests/
k8s-statefulset-audit --from-files manifests/,overlays/prod --json --fail-on high
k8s-statefulset-audit --from-files manifests/ --only no-pdb,ondelete-strategy
```

Against the manifests in `examples/`:

```console
$ k8s-statefulset-audit --from-files examples/manifests
SEVERITY  CHECK                      OBJECT           DETAIL
HIGH      missing-headless-service   streaming/kafka  spec.serviceName "kafka" resolves to a Service with clusterIP "10.43.88.4", not a headless Service
HIGH      no-pdb                     streaming/kafka  no PodDisruptionBudget in namespace "streaming" selects labels app=kafka
HIGH      missing-headless-service   streaming/redis  spec.serviceName "redis-headless" names no Service in the input
HIGH      ondelete-strategy          streaming/redis  updateStrategy.type is OnDelete: applying a change leaves every pod on the old spec until a human deletes it
HIGH      single-replica             streaming/redis  spec.replicas is 1: the workload goes down for the whole duration of any node drain or rollout
MEDIUM    parallel-pod-management    streaming/kafka  podManagementPolicy is Parallel: pods are created and deleted all at once, which drops the ordering guarantee that is the reason to use a StatefulSet
MEDIUM    partition-left-set         streaming/kafka  rollingUpdate.partition is 2: ordinals 0-1 stay on the old spec forever, which is a canary nobody finished
...

12 finding(s) across 2 StatefulSet(s) in 2 file(s): 6 high, 4 medium, 2 low.
```

## Checks

| Check | Severity | What it catches |
| --- | --- | --- |
| `missing-headless-service` | high | `spec.serviceName` names no Service in the input, or names one whose `clusterIP` is not `None`. Pod DNS never resolves and the peers never find each other. |
| `ondelete-strategy` | high | `updateStrategy.type: OnDelete`. The rollout applies and then waits for a human forever, so the change looks shipped and is not. |
| `no-pdb` | high | No PodDisruptionBudget selects these pods. A routine node drain can take the quorum. |
| `single-replica` | high | `replicas: 1` (or unset). A stateful workload with no redundancy goes down for every drain. |
| `missing-readiness-probe` | medium | Without a readinessProbe the ordered rollout treats a starting pod as ready and moves to the next ordinal. |
| `parallel-pod-management` | medium | `podManagementPolicy: Parallel` discards the ordering guarantee that was the reason to pick a StatefulSet. |
| `no-volume-claim-templates` | medium | No `volumeClaimTemplates` and no PVC volume. The stable-storage guarantee is unused; this probably wanted a Deployment. |
| `partition-left-set` | medium | `rollingUpdate.partition` above zero - a canary nobody finished. |
| `missing-resource-requests` | low | A container with no requests lands in BestEffort and is evicted first under pressure. |
| `default-termination-grace` | low | `terminationGracePeriodSeconds` unset leaves 30 seconds to flush and close a WAL. |

`--list-checks` prints the same list from the binary.

## How it works

`--from-files` takes a directory or a comma-separated list of files and directories. It
walks `*.yaml` and `*.yml`, handles multi-document files, unwraps `v1 List` objects, and
keeps three kinds: StatefulSet, Service and PodDisruptionBudget. The Services and PDBs are
there because two of the four high-severity checks are cross-object questions - does a
headless Service with this name exist, does any budget's selector match these pod labels.

Selector matching implements `matchLabels` plus `matchExpressions` with `In`, `NotIn`,
`Exists` and `DoesNotExist`. An empty PDB selector matches nothing here on purpose: a
budget with no selector is a mistake, not a budget that covers everything.

Nothing talks to a cluster. Parsing is `gopkg.in/yaml.v3` into a hand-written subset of the
API types, so there is no `client-go` dependency and no kubeconfig to misconfigure.

## Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--from-files` | - | Directory or comma-separated list of files/directories (required) |
| `--json` | `false` | Emit JSON instead of a table |
| `--only` | all | Comma-separated check ids to run |
| `--ignore-name` | - | Skip StatefulSets whose name matches this regular expression |
| `--namespace` | all | Only audit this namespace |
| `--fail-on` | `high` | Exit 1 at or above this severity: `high`, `medium`, `low`, `none` |
| `--list-checks` | - | Print the checks and exit |
| `--version` | - | Print the version and exit |

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | No findings at or above `--fail-on` |
| 1 | Findings at or above `--fail-on` |
| 2 | Usage or input error |

That makes it a CI gate on a manifest repo:

```yaml
- name: Audit StatefulSets
  run: k8s-statefulset-audit --from-files manifests/ --fail-on high
```

## Development

```sh
go build ./...
go vet ./...
go test ./...
```

Fixtures live in `testdata/`. Every check has a positive fixture and the `clean/` fixture
must stay at zero findings; a test asserts that every registered check fires on at least
one fixture, so a rule cannot rot unnoticed.

## License

MIT - see [LICENSE](LICENSE).
