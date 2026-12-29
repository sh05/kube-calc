package resource

import (
	"testing"

	"sigs.k8s.io/yaml"
)

func FuzzAggregateYAML(f *testing.F) {
	seeds := [][]byte{
		[]byte(""),
		[]byte("containers:\n- name: app\n  resources:\n    requests:\n      cpu: 250m\n      memory: 64Mi\n    limits:\n      cpu: 500m\n      memory: 128Mi\n"),
		[]byte("overhead:\n  cpu: 50m\n  memory: 32Mi\ninitContainers:\n- name: sidecar\n  restartPolicy: Always\n  resources:\n    requests:\n      cpu: 100m\n- name: init\n  resources:\n    requests:\n      cpu: 400m\ncontainers:\n- name: app\n  resources:\n    requests:\n      cpu: 300m\n"),
		[]byte("resources:\n  requests:\n    cpu: '2'\n    memory: 4Gi\n  limits:\n    cpu: '4'\n    memory: 8Gi\ncontainers:\n- name: gpu\n  resources:\n    requests:\n      nvidia.com/gpu: '1'\n"),
		[]byte("containers:\n- name: bad\n  resources:\n    requests:\n      cpu: -100m\n"),
		[]byte("containers:\n- name: bad\n  resources:\n    requests:\n      memory: 999ZZ\n"),
		[]byte("containers: not-a-slice\n"),
		[]byte("initContainers: [123, null, 'str']\n"),
		[]byte("overhead: 'invalid'\n"),
		[]byte("resources: [unclosed\n"),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(_ *testing.T, data []byte) {
		var podSpec map[string]interface{}
		if err := yaml.Unmarshal(data, &podSpec); err != nil {
			return
		}
		if s, err := AggregateWithOptions(podSpec, Options{}); err == nil {
			_ = s.Format()
			_ = s.ScaleEffective(3).Format()
		}
		if s, err := AggregateWithOptions(podSpec, Options{ApplyLimitsAsDefaultRequests: true, ExcludeOverhead: true}); err == nil {
			_ = s.Format()
		}
	})
}
