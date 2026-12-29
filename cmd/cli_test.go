package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sh05/kubectl-container-resource-aggregator/pkg/config"
)

func TestRunTestdataManifests(t *testing.T) {
	tests := []struct {
		file     string
		wantText []string
	}{
		{
			file:     "pod.yaml",
			wantText: []string{"Pod/nginx, replicas=1", "Effective Request: 250m", "Effective Request: 64Mi"},
		},
		{
			file: "deployment.yaml",
			wantText: []string{
				"Deployment/nginx-deployment, replicas=3",
				"Effective Request: 250m",
				"Effective Limit:  500m",
				"Workload Total (replicas=3):",
				"Requests: 750m",
				"Requests: 192Mi",
				"Limits:   1500m",
				"Limits:   384Mi",
			},
		},
		{
			file: "statefulset.yaml",
			wantText: []string{
				"StatefulSet/web, replicas=3",
				"Effective Request: 250m",
				"Effective Limit:  128Mi",
				"Workload Total (replicas=3):",
				"Requests: 750m",
			},
		},
		{
			file: "daemonset.yaml",
			wantText: []string{
				"DaemonSet/fluentd-elasticsearch, per-node",
				"Effective Request: 100m",
				"Effective Limit:  200Mi",
				"Workload Total (per-node):",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			path := filepath.Join("..", "testdata", "manifests", tc.file)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("failed to read %s: %v", path, err)
			}

			var stdout, stderr bytes.Buffer
			if err := run(bytes.NewReader(data), &stdout, &stderr, nil, true, false); err != nil {
				t.Fatalf("run failed: %v", err)
			}
			out := stdout.String()
			for _, want := range tc.wantText {
				if !strings.Contains(out, want) {
					t.Errorf("stdout missing %q:\n%s", want, out)
				}
			}
			if stderr.Len() != 0 {
				t.Errorf("expected empty stderr, got: %s", stderr.String())
			}
		})
	}
}

func TestRunMultiDocumentMixedStrictModes(t *testing.T) {
	input := `
apiVersion: v1
kind: Service
metadata:
  name: my-svc
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
spec:
  replicas: 2
  template:
    spec:
      containers:
      - name: app
        resources:
          requests:
            cpu: "100m"
            memory: "64Mi"
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: zero-app
spec:
  replicas: 0
  template:
    spec:
      containers:
      - name: app
        resources:
          requests:
            cpu: "500m"
            memory: "256Mi"
---
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: node-agent
spec:
  template:
    spec:
      containers:
      - name: agent
        resources:
          requests:
            cpu: "50m"
`

	t.Run("non-strict skips Service and prints grand total with per-node note", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := run(strings.NewReader(input), &stdout, &stderr, nil, false, true); err != nil {
			t.Fatalf("run failed: %v", err)
		}
		out := stdout.String()
		for _, want := range []string{
			"Deployment/web, replicas=2",
			"Deployment/zero-app, replicas=0",
			"DaemonSet/node-agent, per-node",
			"Grand Total:",
			"Requests: 250m",
			"Requests: 128Mi",
			"Note: Grand Total counts DaemonSet workloads as 1 pod (per-node).",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("stdout missing %q:\n%s", want, out)
			}
		}
		if !strings.Contains(stderr.String(), "Service/my-svc") {
			t.Errorf("expected stderr skip notice for Service/my-svc, got: %s", stderr.String())
		}
	})

	t.Run("strict fails on Service", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := run(strings.NewReader(input), &stdout, &stderr, nil, true, false); err == nil {
			t.Fatal("expected error in strict mode, got nil")
		}
	})
}

func TestRunCustomResourceWithConfig(t *testing.T) {
	cfgPath := filepath.Join("..", "testdata", "config", "cr-path.yaml")
	cfg, err := config.LoadFile(cfgPath)
	if err != nil {
		t.Fatalf("LoadFile failed: %v", err)
	}

	manifestPath := filepath.Join("..", "testdata", "manifests", "cr-based-on-deployment.yaml")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}

	var stdout, stderr bytes.Buffer
	if err := run(bytes.NewReader(data), &stdout, &stderr, cfg, true, false); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	out := stdout.String()
	for _, want := range []string{
		"HogeDeployment/nginx-hoge-deployment",
		"Effective Request: 250m",
		"Effective Limit:  500m",
		"Effective Request: 64Mi",
		"Effective Limit:  128Mi",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q:\n%s", want, out)
		}
	}
	if stderr.Len() != 0 {
		t.Errorf("expected empty stderr, got: %s", stderr.String())
	}
}
