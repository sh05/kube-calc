package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sh05/kube-calc/internal/output"
	"sigs.k8s.io/yaml"
)

func TestRootCommandStdinFormats(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "manifests", "deployment.yaml"))
	if err != nil {
		t.Fatalf("failed to read deployment.yaml: %v", err)
	}

	for _, format := range []string{"table", "json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			cmd := NewRootCommand()
			var stdout, stderr bytes.Buffer
			cmd.SetIn(bytes.NewReader(data))
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			cmd.SetArgs([]string{"-o", format})

			if err := cmd.Execute(); err != nil {
				t.Fatalf("Execute failed: %v", err)
			}
			if stderr.Len() != 0 {
				t.Errorf("expected empty stderr, got %s", stderr.String())
			}

			switch format {
			case "table":
				if !strings.Contains(stdout.String(), "Deployment/nginx-deployment") {
					t.Errorf("table output missing Deployment/nginx-deployment:\n%s", stdout.String())
				}
			case "json":
				var rep output.Report
				if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
					t.Fatalf("invalid JSON: %v", err)
				}
				if len(rep.Workloads) != 1 || rep.Workloads[0].WorkloadRequests["cpu"].Raw != "750m" || rep.Workloads[0].WorkloadRequests["cpu"].MilliValue != 750 {
					t.Errorf("unexpected report: %+v", rep)
				}
			case "yaml":
				var rep output.Report
				if err := yaml.Unmarshal(stdout.Bytes(), &rep); err != nil {
					t.Fatalf("invalid YAML: %v", err)
				}
				if len(rep.Workloads) != 1 || rep.Workloads[0].WorkloadRequests["memory"].Raw != "192Mi" {
					t.Errorf("unexpected report: %+v", rep)
				}
			}
		})
	}
}

func TestRootCommandDirectoryAndConfigAndTotal(t *testing.T) {
	cmd := NewRootCommand()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{
		"-f", filepath.Join("..", "..", "testdata", "manifests"),
		"-c", filepath.Join("..", "..", "testdata", "config", "cr-path.yaml"),
		"--total",
		"-o", "json",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if stderr.Len() != 0 {
		t.Errorf("expected empty stderr, got %s", stderr.String())
	}

	var rep output.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(rep.Workloads) != 5 {
		t.Fatalf("got %d workloads, want 5", len(rep.Workloads))
	}
	if rep.GrandTotal == nil || !rep.GrandTotal.IncludesPerNode {
		t.Fatalf("expected GrandTotal with IncludesPerNode=true, got %+v", rep.GrandTotal)
	}
}

func TestRootCommandRecursive(t *testing.T) {
	tmp := t.TempDir()
	sub := filepath.Join(tmp, "nested")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	podYAML := `apiVersion: v1
kind: Pod
metadata:
  name: nested-pod
spec:
  containers:
  - name: app
    resources:
      requests:
        cpu: "100m"
`
	if err := os.WriteFile(filepath.Join(sub, "pod.yaml"), []byte(podYAML), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	t.Run("non-recursive skips nested dir", func(t *testing.T) {
		cmd := NewRootCommand()
		var stdout bytes.Buffer
		cmd.SetOut(&stdout)
		cmd.SetArgs([]string{"-f", tmp, "-o", "json"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute failed: %v", err)
		}
		var rep output.Report
		if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		if len(rep.Workloads) != 0 {
			t.Fatalf("expected 0 workloads, got %d", len(rep.Workloads))
		}
	})

	t.Run("recursive finds nested manifest", func(t *testing.T) {
		cmd := NewRootCommand()
		var stdout bytes.Buffer
		cmd.SetOut(&stdout)
		cmd.SetArgs([]string{"-f", tmp, "-R", "-o", "json"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute failed: %v", err)
		}
		var rep output.Report
		if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		if len(rep.Workloads) != 1 || rep.Workloads[0].Name != "nested-pod" {
			t.Fatalf("unexpected workloads: %+v", rep.Workloads)
		}
	})
}

func TestRootCommandFlags(t *testing.T) {
	manifest := `
apiVersion: v1
kind: Service
metadata:
  name: svc
---
apiVersion: v1
kind: Pod
metadata:
  name: p
spec:
  overhead:
    cpu: "50m"
  containers:
  - name: app
    resources:
      limits:
        cpu: "200m"
`
	t.Run("strict fails on Service", func(t *testing.T) {
		cmd := NewRootCommand()
		cmd.SetIn(strings.NewReader(manifest))
		cmd.SetArgs([]string{"--strict"})
		if err := cmd.Execute(); err == nil {
			t.Fatal("expected error with --strict")
		}
	})

	t.Run("default-requests-from-limits and exclude-overhead", func(t *testing.T) {
		cmd := NewRootCommand()
		var stdout, stderr bytes.Buffer
		cmd.SetIn(strings.NewReader(manifest))
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		cmd.SetArgs([]string{"--default-requests-from-limits", "--exclude-overhead", "-o", "json"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute failed: %v", err)
		}
		var rep output.Report
		if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		if len(rep.Workloads) != 1 {
			t.Fatalf("got %d workloads, want 1", len(rep.Workloads))
		}
		if got := rep.Workloads[0].PodRequests["cpu"].Raw; got != "200m" {
			t.Errorf("got PodRequests[cpu]=%q, want 200m", got)
		}
		if got := rep.Workloads[0].PodLimits["cpu"].Raw; got != "200m" {
			t.Errorf("got PodLimits[cpu]=%q, want 200m", got)
		}
	})

	t.Run("invalid output format errors", func(t *testing.T) {
		cmd := NewRootCommand()
		cmd.SetIn(strings.NewReader(manifest))
		cmd.SetArgs([]string{"-o", "xml"})
		if err := cmd.Execute(); err == nil {
			t.Fatal("expected error for invalid output format")
		}
	})

	t.Run("unexpected positional arg errors", func(t *testing.T) {
		cmd := NewRootCommand()
		cmd.SetIn(strings.NewReader(manifest))
		cmd.SetArgs([]string{"deploy"})
		if err := cmd.Execute(); err == nil {
			t.Fatal("expected error for unexpected positional argument")
		}
	})
}

func TestRootCommandEmptyJSONIsArray(t *testing.T) {
	cmd := NewRootCommand()
	var stdout, stderr bytes.Buffer
	cmd.SetIn(strings.NewReader("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\n"))
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"-o", "json"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	raw := stdout.String()
	if !strings.Contains(raw, `"workloads": []`) {
		t.Fatalf("expected empty JSON array for workloads, got:\n%s", raw)
	}
	if strings.Contains(raw, `"workloads": null`) {
		t.Fatalf("did not expect null workloads:\n%s", raw)
	}
}

func TestRootCommandTTYReturnsError(t *testing.T) {
	cmd := NewRootCommandWithTTY(func(io.Reader) bool { return true })
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error when stdin is a TTY with no -f")
	}
	if !strings.Contains(err.Error(), "no input provided") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRootCommandSkipsNonK8sYAMLInDirectory(t *testing.T) {
	tmp := t.TempDir()
	deployYAML := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
spec:
  template:
    spec:
      containers:
      - name: app
        resources:
          requests:
            cpu: "100m"
`
	if err := os.WriteFile(filepath.Join(tmp, "deploy.yaml"), []byte(deployYAML), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "values.yaml"), []byte("replicaCount: 2\n"), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "cr-list.yaml"), []byte("- group: example.com\n  kind: Foo\n  podSpecPath: spec/template/spec\n"), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	t.Run("non-strict skips non-K8s YAML files with quiet summary by default", func(t *testing.T) {
		cmd := NewRootCommand()
		var stdout, stderr bytes.Buffer
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		cmd.SetArgs([]string{"-f", tmp, "-o", "json"})

		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute failed: %v", err)
		}
		var rep output.Report
		if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		if len(rep.Workloads) != 1 || rep.Workloads[0].Name != "web" {
			t.Fatalf("unexpected workloads: %+v", rep.Workloads)
		}
		if !strings.Contains(stderr.String(), "Skipped 2 non-workload document(s)") {
			t.Errorf("expected quiet skip summary on stderr, got:\n%s", stderr.String())
		}
		if strings.Contains(stderr.String(), "values.yaml") {
			t.Errorf("did not expect per-file skip line without -v, got:\n%s", stderr.String())
		}
	})

	t.Run("verbose prints per-file skip reasons", func(t *testing.T) {
		cmd := NewRootCommand()
		var stdout, stderr bytes.Buffer
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		cmd.SetArgs([]string{"-f", tmp, "-v", "-o", "json"})

		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute failed: %v", err)
		}
		if !strings.Contains(stderr.String(), "values.yaml") || !strings.Contains(stderr.String(), "cr-list.yaml") {
			t.Errorf("expected skip notices for values.yaml and cr-list.yaml with -v, got:\n%s", stderr.String())
		}
	})

	t.Run("strict fails on non-K8s YAML file", func(t *testing.T) {
		cmd := NewRootCommand()
		var stdout, stderr bytes.Buffer
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		cmd.SetArgs([]string{"-f", tmp, "--strict"})

		if err := cmd.Execute(); err == nil {
			t.Fatal("expected error in strict mode for non-K8s YAML")
		}
	})
}

func TestRootCommandDetailSortAndFilter(t *testing.T) {
	multi := `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: small
  namespace: prod
spec:
  replicas: 1
  template:
    spec:
      containers:
      - name: app
        resources:
          requests:
            cpu: "250m"
            memory: "128Mi"
          limits:
            cpu: "500m"
            memory: "256Mi"
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: big
  namespace: prod
spec:
  replicas: 1
  template:
    spec:
      initContainers:
      - name: envoy
        restartPolicy: Always
        resources:
          requests:
            cpu: "200m"
      containers:
      - name: app
        resources:
          requests:
            cpu: "800m"
            memory: "512Mi"
          limits:
            cpu: "2"
            memory: "1Gi"
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: medium
  namespace: staging
spec:
  replicas: 1
  template:
    spec:
      containers:
      - name: db
        resources:
          requests:
            cpu: "500m"
            memory: "2Gi"
          limits:
            memory: "4Gi"
`

	t.Run("sort-by cpu-requests orders numerically descending", func(t *testing.T) {
		cmd := NewRootCommand()
		var stdout bytes.Buffer
		cmd.SetIn(strings.NewReader(multi))
		cmd.SetOut(&stdout)
		cmd.SetArgs([]string{"--sort-by", "cpu-requests", "-o", "json"})

		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute failed: %v", err)
		}
		var rep output.Report
		if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		want := []string{"big", "medium", "small"}
		for i, name := range want {
			if rep.Workloads[i].Name != name {
				t.Errorf("workloads[%d]: got %q, want %q", i, rep.Workloads[i].Name, name)
			}
		}
	})

	t.Run("sort-by memory-limits and name", func(t *testing.T) {
		cmd := NewRootCommand()
		var stdout bytes.Buffer
		cmd.SetIn(strings.NewReader(multi))
		cmd.SetOut(&stdout)
		cmd.SetArgs([]string{"--sort-by", "memory-limits", "-o", "json"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute failed: %v", err)
		}
		var rep output.Report
		if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		want := []string{"medium", "big", "small"}
		for i, name := range want {
			if rep.Workloads[i].Name != name {
				t.Errorf("memory-limits[%d]: got %q, want %q", i, rep.Workloads[i].Name, name)
			}
		}

		cmdName := NewRootCommand()
		var outName bytes.Buffer
		cmdName.SetIn(strings.NewReader(multi))
		cmdName.SetOut(&outName)
		cmdName.SetArgs([]string{"--sort-by", "name", "-o", "json"})
		if err := cmdName.Execute(); err != nil {
			t.Fatalf("Execute failed: %v", err)
		}
		var repName output.Report
		if err := json.Unmarshal(outName.Bytes(), &repName); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		wantName := []string{"big", "small", "medium"}
		for i, name := range wantName {
			if repName.Workloads[i].Name != name {
				t.Errorf("name[%d]: got %q, want %q", i, repName.Workloads[i].Name, name)
			}
		}
	})

	t.Run("invalid sort-by errors", func(t *testing.T) {
		cmd := NewRootCommand()
		cmd.SetIn(strings.NewReader(multi))
		cmd.SetArgs([]string{"--sort-by", "bogus"})
		if err := cmd.Execute(); err == nil {
			t.Fatal("expected error for invalid --sort-by")
		}
	})

	t.Run("namespace and kind filters apply before total", func(t *testing.T) {
		cmd := NewRootCommand()
		var stdout bytes.Buffer
		cmd.SetIn(strings.NewReader(multi))
		cmd.SetOut(&stdout)
		cmd.SetArgs([]string{"-n", "prod", "--kind", "deployment", "--total", "-o", "json"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute failed: %v", err)
		}
		var rep output.Report
		if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		if len(rep.Workloads) != 2 {
			t.Fatalf("got %d workloads, want 2", len(rep.Workloads))
		}
		if rep.GrandTotal == nil || rep.GrandTotal.Requests["cpu"].Raw != "1250m" {
			t.Fatalf("unexpected grand total: %+v", rep.GrandTotal)
		}
	})

	t.Run("detail flag renders breakdown in table, json, and yaml", func(t *testing.T) {
		for _, format := range []string{"table", "json", "yaml"} {
			cmd := NewRootCommand()
			var stdout bytes.Buffer
			cmd.SetIn(strings.NewReader(multi))
			cmd.SetOut(&stdout)
			cmd.SetArgs([]string{"-n", "prod", "--detail", "-o", format})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("Execute(%s) failed: %v", format, err)
			}
			switch format {
			case "table":
				if !strings.Contains(stdout.String(), "Sidecar Requests: 200m") {
					t.Errorf("detail table missing sidecar line:\n%s", stdout.String())
				}
			case "json":
				var rep output.Report
				if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
					t.Fatalf("invalid JSON: %v", err)
				}
				if rep.Workloads[1].Breakdown == nil || rep.Workloads[1].Breakdown.SidecarRequests["cpu"].Raw != "200m" {
					t.Errorf("unexpected JSON breakdown: %+v", rep.Workloads[1].Breakdown)
				}
			case "yaml":
				var rep output.Report
				if err := yaml.Unmarshal(stdout.Bytes(), &rep); err != nil {
					t.Fatalf("invalid YAML: %v", err)
				}
				if rep.Workloads[1].Breakdown == nil || rep.Workloads[1].Breakdown.SidecarRequests["cpu"].Raw != "200m" {
					t.Errorf("unexpected YAML breakdown: %+v", rep.Workloads[1].Breakdown)
				}
			}
		}
	})

	t.Run("group-by namespace with total across formats", func(t *testing.T) {
		for _, format := range []string{"table", "md", "csv", "json", "yaml"} {
			cmd := NewRootCommand()
			var stdout bytes.Buffer
			cmd.SetIn(strings.NewReader(multi))
			cmd.SetOut(&stdout)
			cmd.SetArgs([]string{"--group-by", "namespace", "--total", "--sort-by", "cpu-requests", "-o", format})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("Execute(%s) failed: %v", format, err)
			}
			if format == "json" {
				var rep output.Report
				if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
					t.Fatalf("invalid JSON: %v", err)
				}
				if len(rep.Groups) != 2 || rep.Groups[0].Namespace != "prod" || rep.Groups[0].Requests["cpu"].MilliValue != 1250 {
					t.Fatalf("unexpected groups: %+v", rep.Groups)
				}
				if rep.GrandTotal == nil || rep.GrandTotal.Requests["cpu"].MilliValue != 1750 {
					t.Fatalf("unexpected grand total: %+v", rep.GrandTotal)
				}
			}
		}
	})

	t.Run("invalid group-by errors", func(t *testing.T) {
		cmd := NewRootCommand()
		cmd.SetIn(strings.NewReader(multi))
		cmd.SetArgs([]string{"--group-by", "invalid"})
		if err := cmd.Execute(); err == nil {
			t.Fatal("expected error for invalid --group-by")
		}
	})
}
