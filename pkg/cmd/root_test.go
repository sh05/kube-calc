package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sh05/kubectl-container-resource-aggregator/pkg/output"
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
				if len(rep.Workloads) != 1 || rep.Workloads[0].TotalRequests["cpu"] != "750m" {
					t.Errorf("unexpected report: %+v", rep)
				}
			case "yaml":
				var rep output.Report
				if err := yaml.Unmarshal(stdout.Bytes(), &rep); err != nil {
					t.Fatalf("invalid YAML: %v", err)
				}
				if len(rep.Workloads) != 1 || rep.Workloads[0].TotalRequests["memory"] != "192Mi" {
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
		if got := rep.Workloads[0].PodRequests["cpu"]; got != "200m" {
			t.Errorf("got PodRequests[cpu]=%q, want 200m", got)
		}
		if got := rep.Workloads[0].PodLimits["cpu"]; got != "200m" {
			t.Errorf("got PodLimits[cpu]=%q, want 200m", got)
		}
	})

	t.Run("invalid output format errors", func(t *testing.T) {
		cmd := NewRootCommand()
		cmd.SetIn(strings.NewReader(manifest))
		cmd.SetArgs([]string{"-o", "csv"})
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

	t.Run("non-strict skips non-K8s YAML files", func(t *testing.T) {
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
		if !strings.Contains(stderr.String(), "values.yaml") || !strings.Contains(stderr.String(), "cr-list.yaml") {
			t.Errorf("expected skip notices for values.yaml and cr-list.yaml, got:\n%s", stderr.String())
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
