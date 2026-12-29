package manifest

import (
	"errors"
	"fmt"

	"github.com/sh05/kubectl-container-resource-aggregator/pkg/config"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// ErrUnsupportedKind is returned when a resource kind has no known PodSpec path.
var ErrUnsupportedKind = errors.New("unsupported resource kind")

var builtinPodSpecPaths = map[schema.GroupKind][]string{
	{Group: "", Kind: "Pod"}:                   {"spec"},
	{Group: "", Kind: "ReplicationController"}: {"spec", "template", "spec"},
	{Group: "apps", Kind: "Deployment"}:        {"spec", "template", "spec"},
	{Group: "apps", Kind: "StatefulSet"}:       {"spec", "template", "spec"},
	{Group: "apps", Kind: "DaemonSet"}:         {"spec", "template", "spec"},
	{Group: "apps", Kind: "ReplicaSet"}:        {"spec", "template", "spec"},
	{Group: "extensions", Kind: "Deployment"}:  {"spec", "template", "spec"},
	{Group: "extensions", Kind: "DaemonSet"}:   {"spec", "template", "spec"},
	{Group: "extensions", Kind: "ReplicaSet"}:  {"spec", "template", "spec"},
	{Group: "batch", Kind: "Job"}:              {"spec", "template", "spec"},
	{Group: "batch", Kind: "CronJob"}:          {"spec", "jobTemplate", "spec", "template", "spec"},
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

var replicaScaledGroupKinds = map[schema.GroupKind]bool{
	{Group: "apps", Kind: "Deployment"}:        true,
	{Group: "apps", Kind: "StatefulSet"}:       true,
	{Group: "apps", Kind: "ReplicaSet"}:        true,
	{Group: "extensions", Kind: "Deployment"}:  true,
	{Group: "extensions", Kind: "ReplicaSet"}:  true,
	{Group: "", Kind: "ReplicationController"}: true,
}

var daemonSetGroupKinds = map[schema.GroupKind]bool{
	{Group: "apps", Kind: "DaemonSet"}:       true,
	{Group: "extensions", Kind: "DaemonSet"}: true,
}

// ExtractReplicas returns replica scaling metadata for supported workload and configured custom resource objects.
func (e *Extractor) ExtractReplicas(obj *unstructured.Unstructured) (ReplicaInfo, error) {
	gvk := obj.GroupVersionKind()
	if e.cfg != nil {
		if rule, matched := e.cfg.Match(gvk); matched {
			if rule.ReplicasPath == "" {
				return ReplicaInfo{Count: 1}, nil
			}
			return readReplicasField(obj, rule.ReplicasFields())
		}
	}

	gk := gvk.GroupKind()
	if daemonSetGroupKinds[gk] {
		return ReplicaInfo{Count: 1, PerNode: true}, nil
	}
	if replicaScaledGroupKinds[gk] {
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
	gvk := obj.GroupVersionKind()
	var (
		fields []string
		ok     bool
	)

	if e.cfg != nil {
		if rule, matched := e.cfg.Match(gvk); matched {
			fields = rule.PodSpecFields()
			ok = true
		}
	}

	if !ok {
		fields, ok = builtinPodSpecPaths[gvk.GroupKind()]
	}
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedKind, gvk.GroupKind().String())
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
