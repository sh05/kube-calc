package manifest

import (
	"errors"
	"fmt"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// ErrUnsupportedKind is returned when a resource kind has no known PodSpec path.
var ErrUnsupportedKind = errors.New("unsupported resource kind")

var builtinPodSpecPaths = map[string][]string{
	"Pod":                   {"spec"},
	"Deployment":            {"spec", "template", "spec"},
	"StatefulSet":           {"spec", "template", "spec"},
	"DaemonSet":             {"spec", "template", "spec"},
	"ReplicaSet":            {"spec", "template", "spec"},
	"ReplicationController": {"spec", "template", "spec"},
	"Job":                   {"spec", "template", "spec"},
	"CronJob":               {"spec", "jobTemplate", "spec", "template", "spec"},
}

// Extractor extracts a PodSpec map from Kubernetes unstructured objects.
type Extractor struct{}

// NewExtractor returns an Extractor configured with built-in Kubernetes workload paths.
func NewExtractor() *Extractor {
	return &Extractor{}
}

// ExtractPodSpec returns the PodSpec map for supported workload objects.
func (e *Extractor) ExtractPodSpec(obj *unstructured.Unstructured) (map[string]interface{}, error) {
	fields, ok := builtinPodSpecPaths[obj.GetKind()]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedKind, obj.GetKind())
	}

	podSpec, found, err := unstructured.NestedMap(obj.Object, fields...)
	if err != nil {
		return nil, fmt.Errorf("failed to extract PodSpec for %s/%s: %w", obj.GetKind(), obj.GetName(), err)
	}
	if !found {
		return nil, fmt.Errorf("PodSpec not found for %s/%s", obj.GetKind(), obj.GetName())
	}

	return podSpec, nil
}
