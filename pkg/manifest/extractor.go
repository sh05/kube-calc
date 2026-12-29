package manifest

import (
	"errors"
	"fmt"

	"github.com/sh05/kubectl-container-resource-aggregator/pkg/config"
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
type Extractor struct {
	cfg *config.Config
}

// NewExtractor returns an Extractor configured with built-in Kubernetes workload paths.
func NewExtractor() *Extractor {
	return NewExtractorWithConfig(nil)
}

// NewExtractorWithConfig returns an Extractor that checks custom resource rules before built-in paths.
func NewExtractorWithConfig(cfg *config.Config) *Extractor {
	return &Extractor{cfg: cfg}
}

// ReplicaInfo describes the replica multiplier for a Kubernetes workload.
type ReplicaInfo struct {
	Count   int64
	HasSpec bool
	PerNode bool
}

var replicaScaledKinds = map[string]bool{
	"Deployment":            true,
	"StatefulSet":           true,
	"ReplicaSet":            true,
	"ReplicationController": true,
}

// ExtractReplicas returns replica scaling metadata for supported workload and configured custom resource objects.
func (e *Extractor) ExtractReplicas(obj *unstructured.Unstructured) (ReplicaInfo, error) {
	if e.cfg != nil {
		if rule, matched := e.cfg.Match(obj.GroupVersionKind()); matched {
			if rule.ReplicasPath == "" {
				return ReplicaInfo{Count: 1}, nil
			}
			return readReplicasField(obj, rule.ReplicasFields())
		}
	}

	if obj.GetKind() == "DaemonSet" {
		return ReplicaInfo{Count: 1, PerNode: true}, nil
	}
	if replicaScaledKinds[obj.GetKind()] {
		return readReplicasField(obj, []string{"spec", "replicas"})
	}
	return ReplicaInfo{Count: 1}, nil
}

func readReplicasField(obj *unstructured.Unstructured, fields []string) (ReplicaInfo, error) {
	val, found, err := unstructured.NestedInt64(obj.Object, fields...)
	if err != nil {
		return ReplicaInfo{}, fmt.Errorf("failed to extract replicas for %s/%s: %w", obj.GetKind(), obj.GetName(), err)
	}
	if !found {
		return ReplicaInfo{Count: 1, HasSpec: true}, nil
	}
	if val < 0 {
		return ReplicaInfo{}, fmt.Errorf("invalid negative replicas %d for %s/%s", val, obj.GetKind(), obj.GetName())
	}
	return ReplicaInfo{Count: val, HasSpec: true}, nil
}

// ExtractPodSpec returns the PodSpec map for supported workload and configured custom resource objects.
func (e *Extractor) ExtractPodSpec(obj *unstructured.Unstructured) (map[string]interface{}, error) {
	var (
		fields []string
		ok     bool
	)

	if e.cfg != nil {
		if rule, matched := e.cfg.Match(obj.GroupVersionKind()); matched {
			fields = rule.PodSpecFields()
			ok = true
		}
	}

	if !ok {
		fields, ok = builtinPodSpecPaths[obj.GetKind()]
	}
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
