package resource

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	k8sresource "k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/serializer/yaml"
)

func mustQty(t *testing.T, s string) k8sresource.Quantity {
	t.Helper()
	q, err := k8sresource.ParseQuantity(s)
	if err != nil {
		t.Fatalf("failed to parse quantity %q: %v", s, err)
	}
	return q
}

func assertQuantityMapEqual(t *testing.T, name string, got map[string]k8sresource.Quantity, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %d keys (%v), want %d keys (%v)", name, len(got), got, len(want), want)
	}
	for k, wantStr := range want {
		gotQty, ok := got[k]
		if !ok {
			t.Errorf("%s: missing key %q (want %s)", name, k, wantStr)
			continue
		}
		wantQty := mustQty(t, wantStr)
		if gotQty.Cmp(wantQty) != 0 {
			t.Errorf("%s[%s]: got %s, want %s", name, k, gotQty.String(), wantQty.String())
		}
	}
}

func TestAggregate(t *testing.T) {
	tests := []struct {
		name        string
		podSpec     map[string]interface{}
		wantInitReq map[string]string
		wantInitLim map[string]string
		wantTotReq  map[string]string
		wantTotLim  map[string]string
		wantEffReq  map[string]string
		wantEffLim  map[string]string
		wantErr     bool
		errContains []string
	}{
		{
			name: "single container with cpu and memory",
			podSpec: map[string]interface{}{
				"containers": []interface{}{
					map[string]interface{}{
						"name": "nginx",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "250m", "memory": "64Mi"},
							"limits":   map[string]interface{}{"cpu": "500m", "memory": "128Mi"},
						},
					},
				},
			},
			wantInitReq: map[string]string{},
			wantInitLim: map[string]string{},
			wantTotReq:  map[string]string{"cpu": "250m", "memory": "64Mi"},
			wantTotLim:  map[string]string{"cpu": "500m", "memory": "128Mi"},
			wantEffReq:  map[string]string{"cpu": "250m", "memory": "64Mi"},
			wantEffLim:  map[string]string{"cpu": "500m", "memory": "128Mi"},
		},
		{
			name: "multiple containers sum standard and extended resources",
			podSpec: map[string]interface{}{
				"containers": []interface{}{
					map[string]interface{}{
						"name": "app",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{
								"cpu":               "500m",
								"memory":            "256Mi",
								"ephemeral-storage": "1Gi",
								"nvidia.com/gpu":    "1",
							},
							"limits": map[string]interface{}{
								"cpu":               "1",
								"memory":            "512Mi",
								"ephemeral-storage": "2Gi",
								"nvidia.com/gpu":    "1",
							},
						},
					},
					map[string]interface{}{
						"name": "helper",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{
								"cpu":               "250m",
								"memory":            "128Mi",
								"ephemeral-storage": "512Mi",
								"nvidia.com/gpu":    "1",
							},
							"limits": map[string]interface{}{
								"cpu":               "500m",
								"memory":            "256Mi",
								"ephemeral-storage": "1Gi",
								"nvidia.com/gpu":    "2",
							},
						},
					},
				},
			},
			wantInitReq: map[string]string{},
			wantInitLim: map[string]string{},
			wantTotReq: map[string]string{
				"cpu":               "750m",
				"memory":            "384Mi",
				"ephemeral-storage": "1536Mi",
				"nvidia.com/gpu":    "2",
			},
			wantTotLim: map[string]string{
				"cpu":               "1500m",
				"memory":            "768Mi",
				"ephemeral-storage": "3Gi",
				"nvidia.com/gpu":    "3",
			},
			wantEffReq: map[string]string{
				"cpu":               "750m",
				"memory":            "384Mi",
				"ephemeral-storage": "1536Mi",
				"nvidia.com/gpu":    "2",
			},
			wantEffLim: map[string]string{
				"cpu":               "1500m",
				"memory":            "768Mi",
				"ephemeral-storage": "3Gi",
				"nvidia.com/gpu":    "3",
			},
		},
		{
			name: "initContainers only uses max not sum",
			podSpec: map[string]interface{}{
				"initContainers": []interface{}{
					map[string]interface{}{
						"name": "init-1",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "400m", "memory": "64Mi"},
							"limits":   map[string]interface{}{"cpu": "800m", "memory": "128Mi"},
						},
					},
					map[string]interface{}{
						"name": "init-2",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "200m", "memory": "256Mi"},
							"limits":   map[string]interface{}{"cpu": "300m", "memory": "512Mi"},
						},
					},
				},
			},
			wantInitReq: map[string]string{"cpu": "400m", "memory": "256Mi"},
			wantInitLim: map[string]string{"cpu": "800m", "memory": "512Mi"},
			wantTotReq:  map[string]string{},
			wantTotLim:  map[string]string{},
			wantEffReq:  map[string]string{"cpu": "400m", "memory": "256Mi"},
			wantEffLim:  map[string]string{"cpu": "800m", "memory": "512Mi"},
		},
		{
			name: "both initContainers and containers pick per-resource max",
			podSpec: map[string]interface{}{
				"initContainers": []interface{}{
					map[string]interface{}{
						"name": "init-heavy-cpu",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "1", "memory": "64Mi"},
							"limits":   map[string]interface{}{"cpu": "2", "memory": "128Mi"},
						},
					},
				},
				"containers": []interface{}{
					map[string]interface{}{
						"name": "app-1",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "200m", "memory": "128Mi"},
							"limits":   map[string]interface{}{"cpu": "400m", "memory": "256Mi"},
						},
					},
					map[string]interface{}{
						"name": "app-2",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "300m", "memory": "128Mi"},
							"limits":   map[string]interface{}{"cpu": "500m", "memory": "256Mi"},
						},
					},
				},
			},
			wantInitReq: map[string]string{"cpu": "1", "memory": "64Mi"},
			wantInitLim: map[string]string{"cpu": "2", "memory": "128Mi"},
			wantTotReq:  map[string]string{"cpu": "500m", "memory": "256Mi"},
			wantTotLim:  map[string]string{"cpu": "900m", "memory": "512Mi"},
			wantEffReq:  map[string]string{"cpu": "1", "memory": "256Mi"},
			wantEffLim:  map[string]string{"cpu": "2", "memory": "512Mi"},
		},
		{
			name: "requests only without limits",
			podSpec: map[string]interface{}{
				"containers": []interface{}{
					map[string]interface{}{
						"name": "app",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "100m", "memory": "32Mi"},
						},
					},
				},
			},
			wantInitReq: map[string]string{},
			wantInitLim: map[string]string{},
			wantTotReq:  map[string]string{"cpu": "100m", "memory": "32Mi"},
			wantTotLim:  map[string]string{},
			wantEffReq:  map[string]string{"cpu": "100m", "memory": "32Mi"},
			wantEffLim:  map[string]string{},
		},
		{
			name: "limits only without requests",
			podSpec: map[string]interface{}{
				"containers": []interface{}{
					map[string]interface{}{
						"name": "app",
						"resources": map[string]interface{}{
							"limits": map[string]interface{}{"cpu": "500m", "memory": "256Mi"},
						},
					},
				},
			},
			wantInitReq: map[string]string{},
			wantInitLim: map[string]string{},
			wantTotReq:  map[string]string{},
			wantTotLim:  map[string]string{"cpu": "500m", "memory": "256Mi"},
			wantEffReq:  map[string]string{},
			wantEffLim:  map[string]string{"cpu": "500m", "memory": "256Mi"},
		},
		{
			name: "container without resources field",
			podSpec: map[string]interface{}{
				"containers": []interface{}{
					map[string]interface{}{"name": "bare"},
				},
			},
			wantInitReq: map[string]string{},
			wantInitLim: map[string]string{},
			wantTotReq:  map[string]string{},
			wantTotLim:  map[string]string{},
			wantEffReq:  map[string]string{},
			wantEffLim:  map[string]string{},
		},
		{
			name:        "empty podSpec",
			podSpec:     map[string]interface{}{},
			wantInitReq: map[string]string{},
			wantInitLim: map[string]string{},
			wantTotReq:  map[string]string{},
			wantTotLim:  map[string]string{},
			wantEffReq:  map[string]string{},
			wantEffLim:  map[string]string{},
		},
		{
			name: "invalid quantity returns descriptive error",
			podSpec: map[string]interface{}{
				"containers": []interface{}{
					map[string]interface{}{
						"name": "bad-container",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "250mm"},
						},
					},
				},
			},
			wantErr:     true,
			errContains: []string{"bad-container", "requests.cpu", "250mm"},
		},
		{
			name: "non-map resources returns error",
			podSpec: map[string]interface{}{
				"containers": []interface{}{
					map[string]interface{}{
						"name":      "bad-res",
						"resources": "invalid",
					},
				},
			},
			wantErr:     true,
			errContains: []string{"bad-res", "resources"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Aggregate(tc.podSpec)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				for _, substr := range tc.errContains {
					if !strings.Contains(err.Error(), substr) {
						t.Errorf("error %q does not contain %q", err.Error(), substr)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			assertQuantityMapEqual(t, "InitMaxRequests", got.InitMaxRequests, tc.wantInitReq)
			assertQuantityMapEqual(t, "InitMaxLimits", got.InitMaxLimits, tc.wantInitLim)
			assertQuantityMapEqual(t, "TotalRequests", got.ContainerRequests, tc.wantTotReq)
			assertQuantityMapEqual(t, "TotalLimits", got.ContainerLimits, tc.wantTotLim)
			assertQuantityMapEqual(t, "EffectiveRequests", got.EffectiveRequests, tc.wantEffReq)
			assertQuantityMapEqual(t, "EffectiveLimits", got.EffectiveLimits, tc.wantEffLim)
		})
	}
}

func TestAggregateDeepCopySafety(t *testing.T) {
	podSpec := map[string]interface{}{
		"containers": []interface{}{
			map[string]interface{}{
				"name": "app",
				"resources": map[string]interface{}{
					"requests": map[string]interface{}{"cpu": "1.5"},
				},
			},
		},
	}

	s, err := Aggregate(podSpec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	tot := s.ContainerRequests["cpu"]
	tot.Add(mustQty(t, "2.5"))
	s.ContainerRequests["cpu"] = tot

	eff := s.EffectiveRequests["cpu"]
	want := mustQty(t, "1.5")
	if eff.Cmp(want) != 0 {
		t.Fatalf("EffectiveRequests[cpu] mutated: got %s, want %s", eff.String(), want.String())
	}
}

func TestSummaryFormat(t *testing.T) {
	s := NewSummary()
	s.ContainerRequests["memory"] = mustQty(t, "64Mi")
	s.EffectiveRequests["memory"] = mustQty(t, "64Mi")
	s.ContainerRequests["cpu"] = mustQty(t, "250m")
	s.EffectiveRequests["cpu"] = mustQty(t, "250m")
	s.ContainerLimits["gpu"] = mustQty(t, "1")
	s.EffectiveLimits["gpu"] = mustQty(t, "1")

	out := s.Format()

	cpuIdx := strings.Index(out, "cpu:\n")
	gpuIdx := strings.Index(out, "gpu:\n")
	memIdx := strings.Index(out, "memory:\n")
	if cpuIdx == -1 || gpuIdx == -1 || memIdx == -1 {
		t.Fatalf("expected cpu, gpu, memory sections in output:\n%s", out)
	}
	if cpuIdx >= gpuIdx || gpuIdx >= memIdx {
		t.Fatalf("expected sorted order cpu < gpu < memory, got:\n%s", out)
	}
	for _, want := range []string{
		"InitMax Requests: 0",
		"Container Requests: 250m",
		"Effective Request: 250m",
		"Container Requests: 64Mi",
		"Effective Request: 64Mi",
		"InitMax Limits:   0",
		"Container Limits:   1",
		"Effective Limit:  1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestAggregateTestdataManifests(t *testing.T) {
	dec := yaml.NewDecodingSerializer(unstructured.UnstructuredJSONScheme)
	tests := []struct {
		file       string
		podPath    []string
		wantEffReq map[string]string
		wantEffLim map[string]string
	}{
		{
			file:       "pod.yaml",
			podPath:    []string{"spec"},
			wantEffReq: map[string]string{"cpu": "250m", "memory": "64Mi"},
			wantEffLim: map[string]string{"cpu": "500m", "memory": "128Mi"},
		},
		{
			file:       "deployment.yaml",
			podPath:    []string{"spec", "template", "spec"},
			wantEffReq: map[string]string{"cpu": "250m", "memory": "64Mi"},
			wantEffLim: map[string]string{"cpu": "500m", "memory": "128Mi"},
		},
		{
			file:       "statefulset.yaml",
			podPath:    []string{"spec", "template", "spec"},
			wantEffReq: map[string]string{"cpu": "250m", "memory": "64Mi"},
			wantEffLim: map[string]string{"cpu": "500m", "memory": "128Mi"},
		},
		{
			file:       "daemonset.yaml",
			podPath:    []string{"spec", "template", "spec"},
			wantEffReq: map[string]string{"cpu": "100m", "memory": "200Mi"},
			wantEffLim: map[string]string{"memory": "200Mi"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			path := filepath.Join("..", "..", "testdata", "manifests", tc.file)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("failed to read %s: %v", path, err)
			}

			obj := &unstructured.Unstructured{}
			if _, _, err := dec.Decode(data, nil, obj); err != nil {
				t.Fatalf("failed to decode %s: %v", path, err)
			}

			podSpec, found, err := unstructured.NestedMap(obj.Object, tc.podPath...)
			if err != nil || !found {
				t.Fatalf("failed to extract podSpec from %s: found=%v err=%v", path, found, err)
			}

			got, err := Aggregate(podSpec)
			if err != nil {
				t.Fatalf("Aggregate failed for %s: %v", path, err)
			}

			assertQuantityMapEqual(t, "EffectiveRequests", got.EffectiveRequests, tc.wantEffReq)
			assertQuantityMapEqual(t, "EffectiveLimits", got.EffectiveLimits, tc.wantEffLim)
		})
	}
}

func TestAggregateNativeSidecars(t *testing.T) {
	tests := []struct {
		name           string
		podSpec        map[string]interface{}
		wantInitReq    map[string]string
		wantSidecarReq map[string]string
		wantTotReq     map[string]string
		wantEffReq     map[string]string
	}{
		{
			name: "sidecar(100m) -> init(400m) -> sidecar(200m) -> app(150m)",
			podSpec: map[string]interface{}{
				"initContainers": []interface{}{
					map[string]interface{}{
						"name":          "sidecar-1",
						"restartPolicy": "Always",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "100m"},
						},
					},
					map[string]interface{}{
						"name": "init-1",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "400m"},
						},
					},
					map[string]interface{}{
						"name":          "sidecar-2",
						"restartPolicy": "Always",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "200m"},
						},
					},
				},
				"containers": []interface{}{
					map[string]interface{}{
						"name": "app",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "150m"},
						},
					},
				},
			},
			wantInitReq:    map[string]string{"cpu": "500m"},
			wantSidecarReq: map[string]string{"cpu": "300m"},
			wantTotReq:     map[string]string{"cpu": "150m"},
			wantEffReq:     map[string]string{"cpu": "500m"},
		},
		{
			name: "init(400m) -> sidecar(100m) -> sidecar(200m) -> app(150m)",
			podSpec: map[string]interface{}{
				"initContainers": []interface{}{
					map[string]interface{}{
						"name": "init-1",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "400m"},
						},
					},
					map[string]interface{}{
						"name":          "sidecar-1",
						"restartPolicy": "Always",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "100m"},
						},
					},
					map[string]interface{}{
						"name":          "sidecar-2",
						"restartPolicy": "Always",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "200m"},
						},
					},
				},
				"containers": []interface{}{
					map[string]interface{}{
						"name": "app",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "150m"},
						},
					},
				},
			},
			wantInitReq:    map[string]string{"cpu": "400m"},
			wantSidecarReq: map[string]string{"cpu": "300m"},
			wantTotReq:     map[string]string{"cpu": "150m"},
			wantEffReq:     map[string]string{"cpu": "450m"},
		},
		{
			name: "multiple sidecars plus app exceed init",
			podSpec: map[string]interface{}{
				"initContainers": []interface{}{
					map[string]interface{}{
						"name":          "sidecar-1",
						"restartPolicy": "Always",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "200m", "memory": "128Mi"},
						},
					},
					map[string]interface{}{
						"name": "init-1",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "300m", "memory": "64Mi"},
						},
					},
					map[string]interface{}{
						"name":          "sidecar-2",
						"restartPolicy": "Always",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "300m", "memory": "256Mi"},
						},
					},
				},
				"containers": []interface{}{
					map[string]interface{}{
						"name": "app",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "500m", "memory": "256Mi"},
						},
					},
				},
			},
			wantInitReq:    map[string]string{"cpu": "500m", "memory": "384Mi"},
			wantSidecarReq: map[string]string{"cpu": "500m", "memory": "384Mi"},
			wantTotReq:     map[string]string{"cpu": "500m", "memory": "256Mi"},
			wantEffReq:     map[string]string{"cpu": "1", "memory": "640Mi"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Aggregate(tc.podSpec)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertQuantityMapEqual(t, "InitMaxRequests", got.InitMaxRequests, tc.wantInitReq)
			assertQuantityMapEqual(t, "SidecarRequests", got.SidecarRequests, tc.wantSidecarReq)
			assertQuantityMapEqual(t, "TotalRequests", got.ContainerRequests, tc.wantTotReq)
			assertQuantityMapEqual(t, "EffectiveRequests", got.EffectiveRequests, tc.wantEffReq)

			out := got.Format()
			if !strings.Contains(out, "Sidecar Requests:") {
				t.Errorf("expected Format() to include Sidecar Requests:\n%s", out)
			}
		})
	}
}

func TestAggregateOverheadAndExcludeOption(t *testing.T) {
	podSpec := map[string]interface{}{
		"overhead": map[string]interface{}{
			"cpu":    "100m",
			"memory": "128Mi",
		},
		"containers": []interface{}{
			map[string]interface{}{
				"name": "app",
				"resources": map[string]interface{}{
					"requests": map[string]interface{}{"cpu": "250m"},
					"limits":   map[string]interface{}{"cpu": "500m"},
				},
			},
		},
	}

	t.Run("overhead added only to non-zero effective resources", func(t *testing.T) {
		got, err := Aggregate(podSpec)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertQuantityMapEqual(t, "Overhead", got.Overhead, map[string]string{"cpu": "100m", "memory": "128Mi"})
		assertQuantityMapEqual(t, "EffectiveRequests", got.EffectiveRequests, map[string]string{"cpu": "350m"})
		assertQuantityMapEqual(t, "EffectiveLimits", got.EffectiveLimits, map[string]string{"cpu": "600m"})

		out := got.Format()
		if !strings.Contains(out, "Overhead:         100m") {
			t.Errorf("expected Format() to include Overhead line:\n%s", out)
		}
	})

	t.Run("ExcludeOverhead skips adding overhead", func(t *testing.T) {
		got, err := AggregateWithOptions(podSpec, Options{ExcludeOverhead: true})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertQuantityMapEqual(t, "EffectiveRequests", got.EffectiveRequests, map[string]string{"cpu": "250m"})
		assertQuantityMapEqual(t, "EffectiveLimits", got.EffectiveLimits, map[string]string{"cpu": "500m"})
	})
}

func TestAggregatePodLevelResources(t *testing.T) {
	podSpec := map[string]interface{}{
		"resources": map[string]interface{}{
			"requests": map[string]interface{}{"cpu": "1", "memory": "1Gi"},
			"limits":   map[string]interface{}{"cpu": "2", "memory": "2Gi"},
		},
		"containers": []interface{}{
			map[string]interface{}{
				"name": "gpu-app",
				"resources": map[string]interface{}{
					"requests": map[string]interface{}{"cpu": "250m", "memory": "256Mi", "nvidia.com/gpu": "1"},
					"limits":   map[string]interface{}{"cpu": "500m", "memory": "512Mi", "nvidia.com/gpu": "1"},
				},
			},
		},
	}

	got, err := Aggregate(podSpec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertQuantityMapEqual(t, "EffectiveRequests", got.EffectiveRequests, map[string]string{
		"cpu":            "1",
		"memory":         "1Gi",
		"nvidia.com/gpu": "1",
	})
	assertQuantityMapEqual(t, "EffectiveLimits", got.EffectiveLimits, map[string]string{
		"cpu":            "2",
		"memory":         "2Gi",
		"nvidia.com/gpu": "1",
	})

	out := got.Format()
	for _, want := range []string{"Pod-level Request: 1", "Pod-level Limit:  2"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected Format() to contain %q:\n%s", want, out)
		}
	}
}

func TestAggregateLimitsAsDefaultRequests(t *testing.T) {
	podSpec := map[string]interface{}{
		"containers": []interface{}{
			map[string]interface{}{
				"name": "app",
				"resources": map[string]interface{}{
					"requests": map[string]interface{}{"cpu": "100m"},
					"limits":   map[string]interface{}{"cpu": "500m", "memory": "256Mi"},
				},
			},
		},
	}

	t.Run("disabled by default", func(t *testing.T) {
		got, err := Aggregate(podSpec)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertQuantityMapEqual(t, "EffectiveRequests", got.EffectiveRequests, map[string]string{"cpu": "100m"})
		assertQuantityMapEqual(t, "EffectiveLimits", got.EffectiveLimits, map[string]string{"cpu": "500m", "memory": "256Mi"})
	})

	t.Run("enabled fills missing requests without overwriting explicit ones", func(t *testing.T) {
		got, err := AggregateWithOptions(podSpec, Options{ApplyLimitsAsDefaultRequests: true})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertQuantityMapEqual(t, "EffectiveRequests", got.EffectiveRequests, map[string]string{"cpu": "100m", "memory": "256Mi"})
		assertQuantityMapEqual(t, "EffectiveLimits", got.EffectiveLimits, map[string]string{"cpu": "500m", "memory": "256Mi"})
	})
}

func TestAggregateInvalidOverheadAndPodLevelResources(t *testing.T) {
	tests := []struct {
		name        string
		podSpec     map[string]interface{}
		errContains []string
	}{
		{
			name: "invalid overhead quantity",
			podSpec: map[string]interface{}{
				"overhead": map[string]interface{}{"cpu": "not-a-qty"},
			},
			errContains: []string{"pod spec", "overhead.cpu"},
		},
		{
			name: "negative overhead quantity",
			podSpec: map[string]interface{}{
				"overhead": map[string]interface{}{"memory": "-64Mi"},
			},
			errContains: []string{"pod spec", "overhead.memory", "negative"},
		},
		{
			name: "invalid pod-level resources quantity",
			podSpec: map[string]interface{}{
				"resources": map[string]interface{}{
					"requests": map[string]interface{}{"memory": "123ZZ"},
				},
			},
			errContains: []string{"pod spec", "requests.memory"},
		},
		{
			name: "negative container quantity",
			podSpec: map[string]interface{}{
				"containers": []interface{}{
					map[string]interface{}{
						"name": "neg-app",
						"resources": map[string]interface{}{
							"requests": map[string]interface{}{"cpu": "-100m"},
						},
					},
				},
			},
			errContains: []string{"neg-app", "requests.cpu", "negative"},
		},
		{
			name: "non-map pod-level requests",
			podSpec: map[string]interface{}{
				"resources": map[string]interface{}{
					"requests": "invalid",
				},
			},
			errContains: []string{"pod spec", "requests must be a map"},
		},
		{
			name: "non-map overhead",
			podSpec: map[string]interface{}{
				"overhead": "invalid",
			},
			errContains: []string{"pod spec.overhead"},
		},
		{
			name: "non-map pod-level resources",
			podSpec: map[string]interface{}{
				"resources": "invalid",
			},
			errContains: []string{"pod spec.resources"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Aggregate(tc.podSpec)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			for _, substr := range tc.errContains {
				if !strings.Contains(err.Error(), substr) {
					t.Errorf("error %q does not contain %q", err.Error(), substr)
				}
			}
			if strings.Contains(err.Error(), `container "pod"`) {
				t.Errorf("pod-level error should not say container \"pod\": %q", err.Error())
			}
		})
	}
}

func TestMultiplyQuantity(t *testing.T) {
	tests := []struct {
		qty    string
		factor int64
		want   string
	}{
		{"250m", 0, "0"},
		{"250m", 1, "250m"},
		{"250m", 3, "750m"},
		{"250m", 10, "2500m"},
		{"64Mi", 3, "192Mi"},
		{"1.5", 3, "4.5"},
	}

	for _, tc := range tests {
		q := mustQty(t, tc.qty)
		got := MultiplyQuantity(q, tc.factor)
		want := mustQty(t, tc.want)
		if got.Cmp(want) != 0 {
			t.Errorf("MultiplyQuantity(%s, %d): got %s, want %s", tc.qty, tc.factor, got.String(), want.String())
		}
	}
}

func TestScaleEffectiveAndSumTotals(t *testing.T) {
	deploySpec := map[string]interface{}{
		"containers": []interface{}{
			map[string]interface{}{
				"name": "nginx",
				"resources": map[string]interface{}{
					"requests": map[string]interface{}{"cpu": "250m", "memory": "64Mi"},
					"limits":   map[string]interface{}{"cpu": "500m", "memory": "128Mi"},
				},
			},
		},
	}
	s, err := Aggregate(deploySpec)
	if err != nil {
		t.Fatalf("Aggregate failed: %v", err)
	}

	scaled3 := s.ScaleEffective(3)
	assertQuantityMapEqual(t, "scaled3.Requests", scaled3.Requests, map[string]string{"cpu": "750m", "memory": "192Mi"})
	assertQuantityMapEqual(t, "scaled3.Limits", scaled3.Limits, map[string]string{"cpu": "1500m", "memory": "384Mi"})

	scaled0 := s.ScaleEffective(0)
	assertQuantityMapEqual(t, "scaled0.Requests", scaled0.Requests, map[string]string{"cpu": "0", "memory": "0"})
	assertQuantityMapEqual(t, "scaled0.Limits", scaled0.Limits, map[string]string{"cpu": "0", "memory": "0"})

	grand := SumTotals(scaled3, s.ScaleEffective(2))
	assertQuantityMapEqual(t, "grand.Requests", grand.Requests, map[string]string{"cpu": "1250m", "memory": "320Mi"})
	assertQuantityMapEqual(t, "grand.Limits", grand.Limits, map[string]string{"cpu": "2500m", "memory": "640Mi"})

	out := grand.Format()
	for _, want := range []string{"Requests: 1250m", "Limits:   2500m", "Requests: 320Mi", "Limits:   640Mi"} {
		if !strings.Contains(out, want) {
			t.Errorf("ResourceTotals.Format() missing %q:\n%s", want, out)
		}
	}
}
