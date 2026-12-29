package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunTestdataManifests(t *testing.T) {
	tests := []struct {
		file     string
		wantText []string
	}{
		{
			file:     "pod.yaml",
			wantText: []string{"Pod/nginx", "Effective Request: 250m", "Effective Request: 64Mi"},
		},
		{
			file:     "deployment.yaml",
			wantText: []string{"Deployment/nginx-deployment", "Effective Request: 250m", "Effective Limit:  500m"},
		},
		{
			file:     "statefulset.yaml",
			wantText: []string{"StatefulSet/web", "Effective Request: 250m", "Effective Limit:  128Mi"},
		},
		{
			file:     "daemonset.yaml",
			wantText: []string{"DaemonSet/fluentd-elasticsearch", "Effective Request: 100m", "Effective Limit:  200Mi"},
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
			if err := run(bytes.NewReader(data), &stdout, &stderr, true); err != nil {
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
  template:
    spec:
      containers:
      - name: app
        resources:
          requests:
            cpu: "100m"
            memory: "64Mi"
---
apiVersion: batch/v1
kind: CronJob
metadata:
  name: nightly
spec:
  jobTemplate:
    spec:
      template:
        spec:
          containers:
          - name: job
            resources:
              requests:
                cpu: "50m"
`

	t.Run("non-strict skips Service and processes workloads", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := run(strings.NewReader(input), &stdout, &stderr, false); err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if !strings.Contains(stdout.String(), "Deployment/web") {
			t.Errorf("stdout missing Deployment/web:\n%s", stdout.String())
		}
		if !strings.Contains(stdout.String(), "CronJob/nightly") {
			t.Errorf("stdout missing CronJob/nightly:\n%s", stdout.String())
		}
		if !strings.Contains(stderr.String(), "Service/my-svc") {
			t.Errorf("expected stderr skip notice for Service/my-svc, got: %s", stderr.String())
		}
	})

	t.Run("strict fails on Service", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := run(strings.NewReader(input), &stdout, &stderr, true); err == nil {
			t.Fatal("expected error in strict mode, got nil")
		}
	})
}
