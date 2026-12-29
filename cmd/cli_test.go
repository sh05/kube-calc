package main

import (
	"os"
	"path/filepath"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestDecodeManifestTestdata(t *testing.T) {
	tests := []struct {
		file     string
		wantKind string
		wantName string
	}{
		{file: "pod.yaml", wantKind: "Pod", wantName: "nginx"},
		{file: "deployment.yaml", wantKind: "Deployment", wantName: "nginx-deployment"},
		{file: "statefulset.yaml", wantKind: "StatefulSet", wantName: "web"},
		{file: "daemonset.yaml", wantKind: "DaemonSet", wantName: "fluentd-elasticsearch"},
	}

	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			path := filepath.Join("..", "testdata", "manifests", tc.file)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("failed to read %s: %v", path, err)
			}

			obj, podSpec, err := decodeManifest(data)
			if err != nil {
				t.Fatalf("decodeManifest failed: %v", err)
			}
			if obj.GetKind() != tc.wantKind {
				t.Errorf("got kind %q, want %q", obj.GetKind(), tc.wantKind)
			}
			if obj.GetName() != tc.wantName {
				t.Errorf("got name %q, want %q", obj.GetName(), tc.wantName)
			}
			if podSpec == nil {
				t.Fatal("expected non-nil podSpec")
			}
		})
	}
}

func TestExtractPodSpecErrors(t *testing.T) {
	tests := []struct {
		name string
		obj  *unstructured.Unstructured
	}{
		{
			name: "unsupported kind",
			obj: &unstructured.Unstructured{
				Object: map[string]interface{}{
					"apiVersion": "v1",
					"kind":       "Service",
					"metadata":   map[string]interface{}{"name": "svc"},
				},
			},
		},
		{
			name: "missing podSpec in Deployment",
			obj: &unstructured.Unstructured{
				Object: map[string]interface{}{
					"apiVersion": "apps/v1",
					"kind":       "Deployment",
					"metadata":   map[string]interface{}{"name": "empty-deploy"},
					"spec":       map[string]interface{}{},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := extractPodSpec(tc.obj); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
