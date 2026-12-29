# kubectl-container-resource-aggregator

A lightweight Kubernetes manifest parser and `kubectl` plugin that aggregates container `resources.requests` and `resources.limits` into effective Pod-level and workload-level totals.

Designed as a pure offline/Unix-pipe tool: it requires **no kubeconfig, no cluster credentials, and no RBAC permissions**. Pipe manifests directly from `kubectl get -o yaml`, `helm template`, or `kustomize build`, or pass local files and directories with `-f`.

## Features

- **Zero cluster dependencies**: Pure manifest parser with only 3 direct Go dependencies (`cobra`, `k8s.io/apimachinery`, `sigs.k8s.io/yaml`).
- **Multi-document YAML & `List` support**: Handles `---` streams, empty/comment-only documents, `kind: List`, and `*List` (`DeploymentList`, `PodList`, etc.) recursively.
- **Built-in Kubernetes workloads**:
  - `Pod` (`spec`)
  - `Deployment`, `StatefulSet`, `DaemonSet`, `ReplicaSet`, `ReplicationController`, `Job` (`spec.template.spec`)
  - `CronJob` (`spec.jobTemplate.spec.template.spec`)
- **Modern Pod resource semantics**:
  - Regular `initContainers` (sequential peak)
  - Native Sidecar containers (`initContainers[].restartPolicy: Always`, KEP-753)
  - Pod-level `spec.resources` overrides (KEP-2837)
  - RuntimeClass `spec.overhead`
  - Optional `limits` → `requests` defaulting (`--default-requests-from-limits`)
- **Replica scaling & Grand Total**: Multiplies per-Pod effective resources by `spec.replicas` (defaulting to `1`, preserving explicit `0`, treating `DaemonSet` as `per-node`), with `--total` for a cross-workload sum.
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

### Read local files and directories

```bash
# Single file
kubectl container-resource-aggregator -f testdata/manifests/deployment.yaml

# Directory (recursive with -R) and custom resource rules
kubectl container-resource-aggregator -f testdata/manifests/ -R -c testdata/config/cr-path.yaml --total

# JSON or YAML output
kubectl container-resource-aggregator -f testdata/manifests/deployment.yaml -o json
kubectl container-resource-aggregator -f testdata/manifests/deployment.yaml -o yaml
```

### Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-f, --filename` | stdin | Manifest files, directories, or `-` for stdin (repeatable) |
| `-R, --recursive` | `false` | Recurse into directories specified with `-f`/`--filename` |
| `-c, --config` | XDG default | Path to custom resource config file |
| `-o, --output` | `table` | Output format: `table`, `json`, or `yaml` |
| `--total` | `false` | Include a grand total across all aggregated workloads |
| `--strict` | `false` | Return an error on unsupported resource kinds instead of skipping |
| `--default-requests-from-limits` | `false` | Default missing container/pod-level requests to their limits |
| `--exclude-overhead` | `false` | Exclude Pod `spec.overhead` from effective resources |
| `--version` | - | Print version information |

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

### Examples

```yaml
# Matching testdata/manifests/cr-based-on-deployment.yaml
- group: hogecustomresource
  version: v1
  kind: HogeDeployment
  containerPath: spec/hoge/spec/template/spec

# Argo Rollouts (matches any version)
- group: argoproj.io
  kind: Rollout
  podSpecPath: spec/template/spec
  replicasPath: spec/replicas
```

## Development

```bash
make vet      # go vet ./...
make test     # go test -race -cover ./...
make lint     # golangci-lint run ./...
make build    # builds bin/kubectl-container_resource_aggregator
```

## License

See [LICENSE](LICENSE).
