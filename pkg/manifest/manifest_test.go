package manifest

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sh05/kubectl-container-resource-aggregator/pkg/config"
	"github.com/sh05/kubectl-container-resource-aggregator/pkg/resource"
	k8sresource "k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestDecodeMultiDocumentYAML(t *testing.T) {
	input := `---
# Leading comment-only document
---
apiVersion: v1
kind: Service
metadata:
  name: my-svc
---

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
---
`
	objs, err := Decode(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if len(objs) != 3 {
		t.Fatalf("got %d objects, want 3", len(objs))
	}
	want := []struct{ kind, name string }{
		{"Service", "my-svc"},
		{"Deployment", "web"},
		{"CronJob", "nightly"},
	}
	for i, w := range want {
		if objs[i].GetKind() != w.kind || objs[i].GetName() != w.name {
			t.Errorf("obj[%d]: got %s/%s, want %s/%s", i, objs[i].GetKind(), objs[i].GetName(), w.kind, w.name)
		}
	}
}

func TestDecodeListAndNestedList(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantKinds []string
	}{
		{
			name: "kind List with Pod and Deployment",
			input: `
apiVersion: v1
kind: List
items:
- apiVersion: v1
  kind: Pod
  metadata:
    name: p1
  spec:
    containers: []
- apiVersion: apps/v1
  kind: Deployment
  metadata:
    name: d1
  spec:
    template:
      spec:
        containers: []
`,
			wantKinds: []string{"Pod", "Deployment"},
		},
		{
			name: "kind DeploymentList",
			input: `
apiVersion: apps/v1
kind: DeploymentList
items:
- apiVersion: apps/v1
  kind: Deployment
  metadata:
    name: d1
  spec:
    template:
      spec:
        containers: []
- apiVersion: apps/v1
  kind: Deployment
  metadata:
    name: d2
  spec:
    template:
      spec:
        containers: []
`,
			wantKinds: []string{"Deployment", "Deployment"},
		},
		{
			name: "nested kind List",
			input: `
apiVersion: v1
kind: List
items:
- apiVersion: v1
  kind: List
  items:
  - apiVersion: v1
    kind: Pod
    metadata:
      name: nested-pod
    spec:
      containers: []
`,
			wantKinds: []string{"Pod"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			objs, err := Decode(strings.NewReader(tc.input))
			if err != nil {
				t.Fatalf("Decode failed: %v", err)
			}
			if len(objs) != len(tc.wantKinds) {
				t.Fatalf("got %d objects, want %d", len(objs), len(tc.wantKinds))
			}
			for i, wantKind := range tc.wantKinds {
				if objs[i].GetKind() != wantKind {
					t.Errorf("obj[%d]: got kind %q, want %q", i, objs[i].GetKind(), wantKind)
				}
			}
		})
	}
}

func TestDecodeInvalidYAML(t *testing.T) {
	input := "apiVersion: [unclosed\nkind: Pod\n"
	if _, err := Decode(strings.NewReader(input)); err == nil {
		t.Fatal("expected error for invalid YAML, got nil")
	}
}

func TestExtractPodSpecBuiltinWorkloads(t *testing.T) {
	e := NewExtractor()
	podSpec := map[string]interface{}{
		"containers": []interface{}{
			map[string]interface{}{"name": "app"},
		},
	}

	tests := []struct {
		kind string
		obj  map[string]interface{}
	}{
		{
			kind: "Pod",
			obj: map[string]interface{}{
				"apiVersion": "v1",
				"kind":       "Pod",
				"metadata":   map[string]interface{}{"name": "p"},
				"spec":       podSpec,
			},
		},
		{
			kind: "Deployment",
			obj: map[string]interface{}{
				"apiVersion": "apps/v1",
				"kind":       "Deployment",
				"metadata":   map[string]interface{}{"name": "d"},
				"spec":       map[string]interface{}{"template": map[string]interface{}{"spec": podSpec}},
			},
		},
		{
			kind: "StatefulSet",
			obj: map[string]interface{}{
				"apiVersion": "apps/v1",
				"kind":       "StatefulSet",
				"metadata":   map[string]interface{}{"name": "s"},
				"spec":       map[string]interface{}{"template": map[string]interface{}{"spec": podSpec}},
			},
		},
		{
			kind: "DaemonSet",
			obj: map[string]interface{}{
				"apiVersion": "apps/v1",
				"kind":       "DaemonSet",
				"metadata":   map[string]interface{}{"name": "ds"},
				"spec":       map[string]interface{}{"template": map[string]interface{}{"spec": podSpec}},
			},
		},
		{
			kind: "ReplicaSet",
			obj: map[string]interface{}{
				"apiVersion": "apps/v1",
				"kind":       "ReplicaSet",
				"metadata":   map[string]interface{}{"name": "rs"},
				"spec":       map[string]interface{}{"template": map[string]interface{}{"spec": podSpec}},
			},
		},
		{
			kind: "ReplicationController",
			obj: map[string]interface{}{
				"apiVersion": "v1",
				"kind":       "ReplicationController",
				"metadata":   map[string]interface{}{"name": "rc"},
				"spec":       map[string]interface{}{"template": map[string]interface{}{"spec": podSpec}},
			},
		},
		{
			kind: "Job",
			obj: map[string]interface{}{
				"apiVersion": "batch/v1",
				"kind":       "Job",
				"metadata":   map[string]interface{}{"name": "j"},
				"spec":       map[string]interface{}{"template": map[string]interface{}{"spec": podSpec}},
			},
		},
		{
			kind: "CronJob",
			obj: map[string]interface{}{
				"apiVersion": "batch/v1",
				"kind":       "CronJob",
				"metadata":   map[string]interface{}{"name": "cj"},
				"spec": map[string]interface{}{
					"jobTemplate": map[string]interface{}{
						"spec": map[string]interface{}{
							"template": map[string]interface{}{"spec": podSpec},
						},
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.kind, func(t *testing.T) {
			got, err := e.ExtractPodSpec(&unstructured.Unstructured{Object: tc.obj})
			if err != nil {
				t.Fatalf("ExtractPodSpec(%s) failed: %v", tc.kind, err)
			}
			if _, ok := got["containers"]; !ok {
				t.Errorf("extracted podSpec missing containers: %v", got)
			}
		})
	}
}

func TestExtractPodSpecErrors(t *testing.T) {
	e := NewExtractor()

	t.Run("unsupported kind wraps ErrUnsupportedKind", func(t *testing.T) {
		obj := &unstructured.Unstructured{
			Object: map[string]interface{}{
				"apiVersion": "v1",
				"kind":       "Service",
				"metadata":   map[string]interface{}{"name": "svc"},
			},
		}
		_, err := e.ExtractPodSpec(obj)
		if !errors.Is(err, ErrUnsupportedKind) {
			t.Fatalf("expected ErrUnsupportedKind, got: %v", err)
		}
	})

	t.Run("missing podSpec does not wrap ErrUnsupportedKind", func(t *testing.T) {
		obj := &unstructured.Unstructured{
			Object: map[string]interface{}{
				"apiVersion": "apps/v1",
				"kind":       "Deployment",
				"metadata":   map[string]interface{}{"name": "bad-deploy"},
				"spec":       map[string]interface{}{},
			},
		}
		_, err := e.ExtractPodSpec(obj)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if errors.Is(err, ErrUnsupportedKind) {
			t.Fatalf("expected missing PodSpec error, not ErrUnsupportedKind: %v", err)
		}
	})
}

func TestExtractPodSpecCustomResource(t *testing.T) {
	cfgPath := filepath.Join("..", "..", "testdata", "config", "cr-path.yaml")
	cfg, err := config.LoadFile(cfgPath)
	if err != nil {
		t.Fatalf("LoadFile failed: %v", err)
	}

	manifestPath := filepath.Join("..", "..", "testdata", "manifests", "cr-based-on-deployment.yaml")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}

	objs, err := Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if len(objs) != 1 {
		t.Fatalf("got %d objects, want 1", len(objs))
	}

	e := NewExtractorWithConfig(cfg)
	podSpec, err := e.ExtractPodSpec(objs[0])
	if err != nil {
		t.Fatalf("ExtractPodSpec failed: %v", err)
	}

	summary, err := resource.Aggregate(podSpec)
	if err != nil {
		t.Fatalf("Aggregate failed: %v", err)
	}

	checks := []struct {
		name string
		got  map[string]k8sresource.Quantity
		key  string
		want string
	}{
		{"EffectiveRequests", summary.EffectiveRequests, "cpu", "250m"},
		{"EffectiveRequests", summary.EffectiveRequests, "memory", "64Mi"},
		{"EffectiveLimits", summary.EffectiveLimits, "cpu", "500m"},
		{"EffectiveLimits", summary.EffectiveLimits, "memory", "128Mi"},
	}
	for _, ch := range checks {
		wantQty := k8sresource.MustParse(ch.want)
		gotQty, ok := ch.got[ch.key]
		if !ok {
			t.Errorf("%s missing %s", ch.name, ch.key)
			continue
		}
		if gotQty.Cmp(wantQty) != 0 {
			t.Errorf("%s[%s]: got %s, want %s", ch.name, ch.key, gotQty.String(), wantQty.String())
		}
	}
}
