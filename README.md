# kube-calc

[![CI](https://github.com/sh05/kube-calc/actions/workflows/ci.yml/badge.svg)](https://github.com/sh05/kube-calc/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE)

A lightweight CLI parser (and optional `kubectl calc` plugin) that parses Kubernetes manifests and accurately calculates CPU, memory, and extended resource `requests` and `limits`.

## Why `kube-calc`?

`kubectl get -o yaml` combined with `jq` or `yq` falls short when calculating Kubernetes compute resources:

- **Unit arithmetic**: `jq`/`yq` cannot add or compare `250m` with `1`, or `128Mi` with `1Gi`.
- **Pod semantics**: Effective Pod resources are not a simple sum of containers. You have to account for regular `initContainers`, Native Sidecars (`restartPolicy: Always`, KEP-753), Pod-level `spec.resources` (KEP-2837), and `spec.overhead`.
- **Workloads & CRDs**: Extracting PodSpecs and multiplying by `spec.replicas` differs across `Pod`, `Deployment`, `StatefulSet`, `DaemonSet`, `Job`, `CronJob`, and Custom Resources like Argo Rollouts.

`kube-calc` fills the gap between `kubectl get` / `helm template` / `kustomize build` and `jq` / spreadsheets / PR reviews—built on Go's `k8s.io/apimachinery/pkg/api/resource` with **no kubeconfig, no cluster credentials, and no RBAC permissions required**.

## Features

- **Pure offline / Unix-pipe CLI**: Only 3 direct Go dependencies (`cobra`, `k8s.io/apimachinery`, `sigs.k8s.io/yaml`). Ships as both standalone `kube-calc` and `kubectl-calc` plugin (`kubectl calc`).
- **Multi-document YAML & `List` support**: Handles `---` streams, empty/comment-only documents, `kind: List`, and `*List` recursively. Non-Kubernetes YAML files (`values.yaml`, CR config lists) are skipped cleanly with a single summary line on stderr (use `-v/--verbose` for per-object details).
- **Built-in Kubernetes workloads** (matched by `(Group, Kind)` so CRDs reusing built-in Kind names are not misclassified):
  - `Pod` (`""/Pod`: `spec`)
  - `Deployment`, `StatefulSet`, `DaemonSet`, `ReplicaSet` (`apps/*`, `extensions/*`: `spec.template.spec`)
  - `ReplicationController` (`""/ReplicationController`: `spec.template.spec`)
  - `Job` (`batch/Job`: `spec.template.spec`)
  - `CronJob` (`batch/CronJob`: `spec.jobTemplate.spec.template.spec`)
- **Modern Pod resource semantics**: Regular `initContainers`, Native Sidecars (KEP-753), Pod-level `spec.resources` (KEP-2837), `spec.overhead`, and optional `--default-requests-from-limits`.
- **Multiple output formats**: Compact `table` (default), `wide`, `json` / `yaml` (with normalized `value` and `milliValue` fields for `jq`), `markdown` (`md`), and RFC 4180 `csv`.
- **Flexible analysis**: `--per-pod`, `--detail`, `--cpu-unit`, `--memory-unit`, `--group-by namespace`, `--sort-by`, `-n/--namespace`, `--kind`, and `--total`.

## Installation

### `go install`

```bash
# Standalone CLI (primary)
go install github.com/sh05/kube-calc/cmd/kube-calc@latest

# Optional kubectl plugin (`kubectl calc`)
go install github.com/sh05/kube-calc/cmd/kubectl-calc@latest
```

Make sure `$(go env GOPATH)/bin` is in your `PATH`.

### Build from source

```bash
git clone https://github.com/sh05/kube-calc.git
cd kube-calc
make install   # installs both kube-calc and kubectl-calc
```

### Krew (template)

A Krew plugin manifest template for `kubectl calc` is provided at [plugins/calc.yaml](plugins/calc.yaml).

## Usage

```bash
# Live cluster via kubectl pipe (no credentials needed by kube-calc)
kubectl get deploy,sts,ds -A -o yaml | kube-calc --total

# Or invoke via the kubectl plugin
kubectl get deploy -A -o yaml | kubectl calc --total

# Helm chart rendering to Markdown for PR comments
helm template my-release ./chart | kube-calc --group-by namespace --total -o md

# Kustomize build to jq-ready JSON
kustomize build overlays/prod | kube-calc --total -o json
```

### Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-f, --filename` | stdin | Manifest files, directories, or `-` for stdin (repeatable) |
| `-R, --recursive` | `false` | Recurse into directories specified with `-f`/`--filename` |
| `-c, --config` | XDG default | Path to custom resource config file |
| `-o, --output` | `table` | Output format: `table`, `wide`, `json`, `yaml`, `markdown` (`md`), `csv` |
| `--detail` | `false` | Show detailed resource breakdown (`initContainers`, sidecars, containers, pod-level, overhead) |
| `--per-pod` | `false` | Display per-pod effective resources instead of replica-scaled workload totals |
| `--cpu-unit` | `raw` | CPU unit for table/markdown output: `raw`, `auto`, `milli`, `core` |
| `--memory-unit` | `raw` | Memory unit for table/markdown output: `raw`, `auto`, `Mi`, `Gi`, `bytes` |
| `--group-by` | `""` | Group aggregated results by: `namespace` |
| `-n, --namespace` | `""` | Filter workloads by `metadata.namespace` |
| `--kind` | `""` | Filter workloads by resource `Kind` (case-insensitive) |
| `--sort-by` | `""` | Sort workloads by: `name`, `cpu-requests`, `memory-requests`, `cpu-limits`, `memory-limits` |
| `--total` | `false` | Include a grand total across all aggregated workloads |
| `--strict` | `false` | Return an error on unsupported resource kinds or non-Kubernetes YAML instead of skipping |
| `-v, --verbose` | `false` | Print per-object skip reasons to stderr |
| `--default-requests-from-limits` | `false` | Default missing container/pod-level requests to their limits |
| `--exclude-overhead` | `false` | Exclude Pod `spec.overhead` from effective resources |
| `--version` | - | Print version information |

## Examples & `jq` Recipes

Sample manifests and CR config live under [`examples/`](examples/). All outputs below were captured verbatim from running `kube-calc` / `kubectl calc`.

### 1. Compact table with `--total` (and `kubectl calc`)

```bash
kube-calc -f examples/basic-deployment.yaml --total
# Same output via kubectl plugin:
# kubectl calc -f examples/basic-deployment.yaml --total
```

```text
NAMESPACE    WORKLOAD             REPLICAS  CPU (REQ/LIM)  MEM (REQ/LIM)
prod         Deployment/web       3         750m / 1500m   384Mi / 768Mi
kube-system  DaemonSet/log-agent  per-node  100m / -       200Mi / 200Mi
-            TOTAL                -         850m / 1500m   584Mi / 968Mi
Note: TOTAL counts DaemonSet workloads as 1 pod (per-node).
Skipped 2 non-workload document(s) (use -v/--verbose for details)
```

### 2. Recursive scan, Custom Resource (`Rollout`), sorting, and unit normalization

```bash
kube-calc -f examples/ -R -c examples/custom-resources/cr-config.yaml --total --sort-by cpu-requests --cpu-unit auto --memory-unit auto
```

```text
NAMESPACE    WORKLOAD              REPLICAS  CPU (REQ/LIM)  MEM (REQ/LIM)    OTHER
ml           Pod/inference-worker  1         2 / 4          4Gi / 8Gi        nvidia.com/gpu=1/1
prod         Rollout/checkout      4         2 / 4          2Gi / 4Gi        -
prod         Deployment/web        3         750m / 1.5     384Mi / 768Mi    -
prod         Pod/payment-api       1         550m / 1.05    352Mi / 672Mi    -
kube-system  DaemonSet/log-agent   per-node  100m / -       200Mi / 200Mi    -
-            TOTAL                 -         5.4 / 10.55    6.91Gi / 13.6Gi  nvidia.com/gpu=1/1
Note: TOTAL counts DaemonSet workloads as 1 pod (per-node).
Skipped 3 non-workload document(s) (use -v/--verbose for details)
```

### 3. Native Sidecar (KEP-753) and `spec.overhead` breakdown with `--detail`

```bash
kube-calc -f examples/native-sidecar-pod.yaml --detail
```

```text
prod/Pod/payment-api (replicas=1):
cpu:
  InitMax Requests: 500m
  Sidecar Requests: 100m
  Container Requests: 300m
  Effective Request: 550m
  InitMax Limits:   1
  Sidecar Limits:   200m
  Container Limits:   600m
  Effective Limit:  1050m
  Overhead:         50m

memory:
  InitMax Requests: 320Mi
  Sidecar Requests: 64Mi
  Container Requests: 256Mi
  Effective Request: 352Mi
  InitMax Limits:   640Mi
  Sidecar Limits:   128Mi
  Container Limits:   512Mi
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

### 4. Namespace rollup as Markdown (`--group-by namespace -o md`)

```bash
kube-calc -f examples/ -R -c examples/custom-resources/cr-config.yaml --group-by namespace --total -o md
```

```markdown
| NAMESPACE | WORKLOADS | CPU (REQ/LIM) | MEM (REQ/LIM) | OTHER |
| --- | ---: | --- | --- | --- |
| kube-system | 1* | 100m / - | 200Mi / 200Mi | - |
| ml | 1 | 2 / 4 | 4Gi / 8Gi | nvidia.com/gpu=1/1 |
| prod | 3 | 3300m / 6550m | 2784Mi / 5536Mi | - |
| **TOTAL** | - | **5400m / 10550m** | **7080Mi / 13928Mi** | **nvidia.com/gpu=1/1** |

Note: `*` indicates namespace includes DaemonSet workload(s) counted as 1 pod (per-node).
```

### 5. `jq`-ready JSON with normalized numeric values (`value` / `milliValue`)

```bash
kube-calc -f examples/custom-resources/argo-rollout.yaml -c examples/custom-resources/cr-config.yaml -o json --detail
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
        "cpu": {
          "raw": "500m",
          "value": 0.5,
          "milliValue": 500
        },
        "memory": {
          "raw": "512Mi",
          "value": 536870912,
          "milliValue": 536870912000
        }
      },
      "podLimits": {
        "cpu": {
          "raw": "1",
          "value": 1,
          "milliValue": 1000
        },
        "memory": {
          "raw": "1Gi",
          "value": 1073741824,
          "milliValue": 1073741824000
        }
      },
      "workloadRequests": {
        "cpu": {
          "raw": "2",
          "value": 2,
          "milliValue": 2000
        },
        "memory": {
          "raw": "2Gi",
          "value": 2147483648,
          "milliValue": 2147483648000
        }
      },
      "workloadLimits": {
        "cpu": {
          "raw": "4",
          "value": 4,
          "milliValue": 4000
        },
        "memory": {
          "raw": "4Gi",
          "value": 4294967296,
          "milliValue": 4294967296000
        }
      },
      "breakdown": {
        "containerRequests": {
          "cpu": {
            "raw": "500m",
            "value": 0.5,
            "milliValue": 500
          },
          "memory": {
            "raw": "512Mi",
            "value": 536870912,
            "milliValue": 536870912000
          }
        },
        "containerLimits": {
          "cpu": {
            "raw": "1",
            "value": 1,
            "milliValue": 1000
          },
          "memory": {
            "raw": "1Gi",
            "value": 1073741824,
            "milliValue": 1073741824000
          }
        }
      }
    }
  ]
}
```

#### `jq` recipes

Filter workloads requesting at least `750m` CPU:

```bash
kube-calc -f examples/ -R -c examples/custom-resources/cr-config.yaml --total -o json | \
  jq '.workloads[] | select(.workloadRequests.cpu.milliValue >= 750) | {workload: "\(.namespace)/\(.kind)/\(.name)", cpuMilli: .workloadRequests.cpu.milliValue, memBytes: .workloadRequests.memory.value}'
```

```json
{
  "workload": "prod/Deployment/web",
  "cpuMilli": 750,
  "memBytes": 402653184
}
{
  "workload": "prod/Rollout/checkout",
  "cpuMilli": 2000,
  "memBytes": 2147483648
}
{
  "workload": "ml/Pod/inference-worker",
  "cpuMilli": 2000,
  "memBytes": 4294967296
}
```

Fail CI if total requested CPU exceeds 8 cores (`8000m`):

```bash
kube-calc -f examples/ -R -c examples/custom-resources/cr-config.yaml --total -o json | \
  jq -e '.grandTotal.requests.cpu.milliValue <= 8000'
```

### 6. CSV export (`-o csv`)

```bash
kube-calc -f examples/ -R -c examples/custom-resources/cr-config.yaml -o csv --total
```

```csv
namespace,kind,name,replicas,per_node,cpu_request,cpu_request_milli,cpu_limit,cpu_limit_milli,memory_request,memory_request_bytes,memory_limit,memory_limit_bytes,other_requests,other_limits
prod,Deployment,web,3,false,750m,750,1500m,1500,384Mi,402653184,768Mi,805306368,,
kube-system,DaemonSet,log-agent,1,true,100m,100,,,200Mi,209715200,200Mi,209715200,,
prod,Rollout,checkout,4,false,2,2000,4,4000,2Gi,2147483648,4Gi,4294967296,,
prod,Pod,payment-api,1,false,550m,550,1050m,1050,352Mi,369098752,672Mi,704643072,,
ml,Pod,inference-worker,1,false,2,2000,4,4000,4Gi,4294967296,8Gi,8589934592,nvidia.com/gpu=1,nvidia.com/gpu=1
,TOTAL,,,true,5400m,5400,10550m,10550,7080Mi,7423918080,13928Mi,14604566528,nvidia.com/gpu=1,nvidia.com/gpu=1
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

By default, `kube-calc` loads `$XDG_CONFIG_HOME/kube-calc/config.yaml` (falling back to `~/.config/kube-calc/config.yaml`) if it exists. Override with `-c / --config`.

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
make build    # builds bin/kube-calc and bin/kubectl-calc
```

## License

See [LICENSE](LICENSE).
