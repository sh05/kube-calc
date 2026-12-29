# kubectl-container-resource-aggregator

[![CI](https://github.com/sh05/kubectl-container-resource-aggregator/actions/workflows/ci.yml/badge.svg)](https://github.com/sh05/kubectl-container-resource-aggregator/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE)

A lightweight Kubernetes manifest parser and `kubectl` plugin that aggregates container `resources.requests` and `resources.limits` into effective Pod-level and workload-level totals.

Designed as a pure offline/Unix-pipe tool: it requires **no kubeconfig, no cluster credentials, and no RBAC permissions**. Pipe manifests directly from `kubectl get -o yaml`, `helm template`, or `kustomize build`, or pass local files and directories with `-f`.

## Features

- **Zero cluster dependencies**: Pure manifest parser with only 3 direct Go dependencies (`cobra`, `k8s.io/apimachinery`, `sigs.k8s.io/yaml`).
- **Multi-document YAML & `List` support**: Handles `---` streams, empty/comment-only documents, `kind: List`, and `*List` (`DeploymentList`, `PodList`, etc.) recursively. Non-Kubernetes YAML files (such as `values.yaml` or CR config lists) are skipped in default mode during recursive directory scans.
- **Built-in Kubernetes workloads** (matched by `(Group, Kind)` so CRDs reusing built-in Kind names are not misclassified):
  - `Pod` (`""/Pod`: `spec`)
  - `Deployment`, `StatefulSet`, `DaemonSet`, `ReplicaSet` (`apps/*`, `extensions/*`: `spec.template.spec`)
  - `ReplicationController` (`""/ReplicationController`: `spec.template.spec`)
  - `Job` (`batch/Job`: `spec.template.spec`)
  - `CronJob` (`batch/CronJob`: `spec.jobTemplate.spec.template.spec`)
- **Modern Pod resource semantics**:
  - Regular `initContainers` (sequential peak)
  - Native Sidecar containers (`initContainers[].restartPolicy: Always`, KEP-753)
  - Pod-level `spec.resources` overrides (KEP-2837)
  - RuntimeClass `spec.overhead`
  - Optional `limits` → `requests` defaulting (`--default-requests-from-limits`)
- **Replica scaling, filtering, sorting & Grand Total**: Multiplies per-Pod effective resources by `spec.replicas` (defaulting to `1`, preserving explicit `0`, treating `DaemonSet` as `per-node`), with `--total`, `-n/--namespace`, `--kind`, `--sort-by`, and `--detail`.
- **Custom Resource (CR) support**: Map arbitrary GVKs (including version wildcards) to custom `podSpecPath` and optional `replicasPath` via YAML config.
- **Structured outputs**: `table` (default), `json`, and `yaml`.

## Installation

### `go install`

```bash
go install github.com/sh05/kubectl-container-resource-aggregator/cmd/kubectl-container_resource_aggregator@latest
```

Make sure `$(go env GOPATH)/bin` is in your `PATH`. Because the binary name uses underscores for hyphens inside the plugin name (`kubectl-container_resource_aggregator`), Kubernetes automatically recognizes it as:

```bash
kubectl container-resource-aggregator --help
```

### Build from source

```bash
git clone https://github.com/sh05/kubectl-container-resource-aggregator.git
cd kubectl-container-resource-aggregator
make install
```

### Krew (template)

A Krew plugin manifest template is provided at [plugins/container-resource-aggregator.yaml](plugins/container-resource-aggregator.yaml) for future Krew index distribution.

## Usage

### Pipe from live cluster, Helm, or Kustomize

```bash
# Live cluster via kubectl pipe (no credentials needed by this plugin)
kubectl get deploy,sts,ds -A -o yaml | kubectl container-resource-aggregator --total

# Helm chart rendering
helm template my-release ./chart | kubectl container-resource-aggregator --total

# Kustomize build
kustomize build overlays/prod | kubectl container-resource-aggregator --total -o json
```

### Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-f, --filename` | stdin | Manifest files, directories, or `-` for stdin (repeatable) |
| `-R, --recursive` | `false` | Recurse into directories specified with `-f`/`--filename` |
| `-c, --config` | XDG default | Path to custom resource config file |
| `-o, --output` | `table` | Output format: `table`, `json`, or `yaml` |
| `--detail` | `false` | Show detailed resource breakdown (`initContainers`, sidecars, containers, pod-level, overhead) |
| `-n, --namespace` | `""` | Filter workloads by `metadata.namespace` |
| `--kind` | `""` | Filter workloads by resource `Kind` (case-insensitive) |
| `--sort-by` | `""` | Sort workloads by: `name`, `cpu-requests`, `memory-requests`, `cpu-limits`, or `memory-limits` |
| `--total` | `false` | Include a grand total across all aggregated workloads |
| `--strict` | `false` | Return an error on unsupported resource kinds or non-Kubernetes YAML instead of skipping |
| `--default-requests-from-limits` | `false` | Default missing container/pod-level requests to their limits |
| `--exclude-overhead` | `false` | Exclude Pod `spec.overhead` from effective resources |
| `--version` | - | Print version information |

## Examples

Sample manifests and CR config live under [`examples/`](examples/). All outputs below were captured directly by running the installed `kubectl` plugin against those files.

### 1. Multi-document YAML with `--total`

[`examples/basic-deployment.yaml`](examples/basic-deployment.yaml) mixes `Service`, `ConfigMap`, `Deployment` (`replicas: 3`), and `DaemonSet`.

```bash
kubectl container-resource-aggregator -f examples/basic-deployment.yaml --total
```

```text
Skipping Service/web: unsupported resource kind: Service
Skipping ConfigMap/web-config: unsupported resource kind: ConfigMap
NAMESPACE    WORKLOAD             REPLICAS  POD REQUESTS            POD LIMITS              TOTAL REQUESTS          TOTAL LIMITS
prod         Deployment/web       3         cpu=250m, memory=128Mi  cpu=500m, memory=256Mi  cpu=750m, memory=384Mi  cpu=1500m, memory=768Mi
kube-system  DaemonSet/log-agent  per-node  cpu=100m, memory=200Mi  memory=200Mi            cpu=100m, memory=200Mi  memory=200Mi
-            TOTAL                -         -                       -                       cpu=850m, memory=584Mi  cpu=1500m, memory=968Mi
Note: TOTAL counts DaemonSet workloads as 1 pod (per-node).
```

### 2. Native Sidecar (KEP-753) and `spec.overhead` breakdown with `--detail`

[`examples/native-sidecar-pod.yaml`](examples/native-sidecar-pod.yaml) defines `envoy-sidecar` (`restartPolicy: Always`), `db-migrate` (regular init container), `api` (main container), and Pod `overhead`.

```bash
kubectl container-resource-aggregator -f examples/native-sidecar-pod.yaml --detail
```

```text
prod/Pod/payment-api (replicas=1):
cpu:
  InitMax Requests: 500m
  Sidecar Requests: 100m
  Total Requests:   300m
  Effective Request: 550m
  InitMax Limits:   1
  Sidecar Limits:   200m
  Total Limits:     600m
  Effective Limit:  1050m
  Overhead:         50m

memory:
  InitMax Requests: 320Mi
  Sidecar Requests: 64Mi
  Total Requests:   256Mi
  Effective Request: 352Mi
  InitMax Limits:   640Mi
  Sidecar Limits:   128Mi
  Total Limits:     512Mi
  Effective Limit:  672Mi
  Overhead:         32Mi

Workload Total (replicas=1):
cpu:
  Requests: 550m
  Limits:   1050m

memory:
  Requests: 352Mi
  Limits:   672Mi
```

### 3. Recursive directory scan, Custom Resource (`Rollout`), and `--sort-by`

Scans all of `examples/` recursively using [`examples/custom-resources/cr-config.yaml`](examples/custom-resources/cr-config.yaml) (which is itself automatically skipped as non-Kubernetes YAML) and sorts workloads numerically descending by total CPU requests. Includes [`examples/pod-level-resources.yaml`](examples/pod-level-resources.yaml) (KEP-2837) and [`examples/custom-resources/argo-rollout.yaml`](examples/custom-resources/argo-rollout.yaml).

```bash
kubectl container-resource-aggregator -f examples/ -R -c examples/custom-resources/cr-config.yaml --total --sort-by cpu-requests
```

```text
Skipping examples/custom-resources/cr-config.yaml: not a Kubernetes object
Skipping Service/web: unsupported resource kind: Service
Skipping ConfigMap/web-config: unsupported resource kind: ConfigMap
NAMESPACE    WORKLOAD              REPLICAS  POD REQUESTS                         POD LIMITS                           TOTAL REQUESTS                              TOTAL LIMITS
ml           Pod/inference-worker  1         cpu=2, memory=4Gi, nvidia.com/gpu=1  cpu=4, memory=8Gi, nvidia.com/gpu=1  cpu=2, memory=4Gi, nvidia.com/gpu=1         cpu=4, memory=8Gi, nvidia.com/gpu=1
prod         Rollout/checkout      4         cpu=500m, memory=512Mi               cpu=1, memory=1Gi                    cpu=2, memory=2Gi                           cpu=4, memory=4Gi
prod         Deployment/web        3         cpu=250m, memory=128Mi               cpu=500m, memory=256Mi               cpu=750m, memory=384Mi                      cpu=1500m, memory=768Mi
prod         Pod/payment-api       1         cpu=550m, memory=352Mi               cpu=1050m, memory=672Mi              cpu=550m, memory=352Mi                      cpu=1050m, memory=672Mi
kube-system  DaemonSet/log-agent   per-node  cpu=100m, memory=200Mi               memory=200Mi                         cpu=100m, memory=200Mi                      memory=200Mi
-            TOTAL                 -         -                                    -                                    cpu=5400m, memory=7080Mi, nvidia.com/gpu=1  cpu=10550m, memory=13928Mi, nvidia.com/gpu=1
Note: TOTAL counts DaemonSet workloads as 1 pod (per-node).
```

### 4. Structured JSON output with `--detail`

```bash
kubectl container-resource-aggregator -f examples/custom-resources/argo-rollout.yaml -c examples/custom-resources/cr-config.yaml -o json --detail
```

```json
{
  "workloads": [
    {
      "apiVersion": "argoproj.io/v1alpha1",
      "kind": "Rollout",
      "namespace": "prod",
      "name": "checkout",
      "replicas": 4,
      "podRequests": {
        "cpu": "500m",
        "memory": "512Mi"
      },
      "podLimits": {
        "cpu": "1",
        "memory": "1Gi"
      },
      "totalRequests": {
        "cpu": "2",
        "memory": "2Gi"
      },
      "totalLimits": {
        "cpu": "4",
        "memory": "4Gi"
      },
      "breakdown": {
        "containerRequests": {
          "cpu": "500m",
          "memory": "512Mi"
        },
        "containerLimits": {
          "cpu": "1",
          "memory": "1Gi"
        }
      }
    }
  ]
}
```

## Effective Resource Calculation

1. **Initialization phase (`initContainers`, in declaration order — KEP-753)**:
   - If `restartPolicy == "Always"` (Native Sidecar):
     - `sidecarSum += req(i)`
     - `initPeak = max(initPeak, sidecarSum)`
   - Otherwise (regular init container):
     - `initPeak = max(initPeak, sidecarSum + req(i))`
2. **Steady-state phase (`containers` + Native Sidecars)**:
   - `runningSum = sum(containers) + sidecarSum`
3. **Combined container effective value**:
   - `effective = max(runningSum, initPeak)` (computed independently per resource key and for both `requests` and `limits`)
4. **Pod-level resources (KEP-2837)**:
   - Any non-zero key in `spec.resources.requests` / `spec.resources.limits` overrides the container-aggregated effective value for that key while preserving other keys (e.g., extended resources like `nvidia.com/gpu`).
5. **Pod overhead**:
   - Unless `--exclude-overhead` is set, `spec.overhead` is added only to existing non-zero effective entries (matching `k8s.io/component-helpers/resource`).
6. **Replica scaling & `DaemonSet` handling**:
   - `Deployment`, `StatefulSet`, `ReplicaSet`, `ReplicationController` (and CRs with `replicasPath`) multiply effective resources by `spec.replicas` (omitted → `1`, explicit `0` → `0`).
   - `DaemonSet` scales with cluster node count, so its row is displayed as `per-node` and `--total` counts it as 1 Pod with an explanatory note.

## Custom Resource Configuration

By default, the plugin loads `$XDG_CONFIG_HOME/kubectl-container-resource-aggregator/config.yaml` (falling back to `~/.config/kubectl-container-resource-aggregator/config.yaml`) if it exists. Override with `-c / --config`.

### Schema

Each list item supports:

- `group` (string): API group of the custom resource.
- `version` (string, optional): API version. Omit to match all versions of `(group, kind)`. Exact `(group, version, kind)` matches take precedence over version wildcards.
- `kind` (string, required): Resource kind.
- `podSpecPath` / `containerPath` (string, required; `containerPath` is kept as an alias): Slash-delimited path to the PodSpec map (e.g. `spec/template/spec`).
- `replicasPath` (string, optional): Slash-delimited path to the replica count integer field (e.g. `spec/replicas`).

See [`examples/custom-resources/cr-config.yaml`](examples/custom-resources/cr-config.yaml) for a complete example covering Argo Rollouts and `HogeDeployment`.

## Development

```bash
make vet      # go vet ./...
make test     # go test -race -cover ./...
make lint     # golangci-lint run ./...
make build    # builds bin/kubectl-container_resource_aggregator
```

## License

See [LICENSE](LICENSE).
