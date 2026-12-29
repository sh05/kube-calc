package config

import (
	"path/filepath"
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestLoadFileTestdata(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "config", "cr-path.yaml")
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile failed: %v", err)
	}

	gvk := schema.GroupVersionKind{Group: "hogecustomresource", Version: "v1", Kind: "HogeDeployment"}
	rule, ok := cfg.Match(gvk)
	if !ok {
		t.Fatalf("expected rule to match %s", gvk.String())
	}

	wantFields := []string{"spec", "hoge", "spec", "template", "spec"}
	if got := rule.PodSpecFields(); !reflect.DeepEqual(got, wantFields) {
		t.Fatalf("PodSpecFields: got %v, want %v", got, wantFields)
	}
}

func TestMatchWildcardAndPrecedence(t *testing.T) {
	cfg, err := Parse([]byte(`
- group: example.com
  kind: App
  podSpecPath: spec/wildcard/podSpec
- group: example.com
  version: v2
  kind: App
  podSpecPath: spec/v2/podSpec
`))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	t.Run("exact version takes precedence over wildcard", func(t *testing.T) {
		rule, ok := cfg.Match(schema.GroupVersionKind{Group: "example.com", Version: "v2", Kind: "App"})
		if !ok {
			t.Fatal("expected match")
		}
		if rule.EffectivePodSpecPath() != "spec/v2/podSpec" {
			t.Errorf("got path %q, want spec/v2/podSpec", rule.EffectivePodSpecPath())
		}
	})

	t.Run("wildcard matches other versions", func(t *testing.T) {
		rule, ok := cfg.Match(schema.GroupVersionKind{Group: "example.com", Version: "v1beta1", Kind: "App"})
		if !ok {
			t.Fatal("expected match")
		}
		if rule.EffectivePodSpecPath() != "spec/wildcard/podSpec" {
			t.Errorf("got path %q, want spec/wildcard/podSpec", rule.EffectivePodSpecPath())
		}
	})

	t.Run("non-matching group returns false", func(t *testing.T) {
		if _, ok := cfg.Match(schema.GroupVersionKind{Group: "other.com", Version: "v2", Kind: "App"}); ok {
			t.Fatal("expected no match")
		}
	})
}

func TestParseValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		yaml string
	}{
		{
			name: "missing kind",
			yaml: `- group: example.com
  version: v1
  containerPath: spec/template/spec`,
		},
		{
			name: "missing both path fields",
			yaml: `- group: example.com
  version: v1
  kind: App`,
		},
		{
			name: "conflicting containerPath and podSpecPath",
			yaml: `- group: example.com
  version: v1
  kind: App
  containerPath: spec/a
  podSpecPath: spec/b`,
		},
		{
			name: "empty inner segment",
			yaml: `- group: example.com
  version: v1
  kind: App
  podSpecPath: spec//template/spec`,
		},
		{
			name: "invalid replicasPath empty inner segment",
			yaml: `- group: example.com
  version: v1
  kind: App
  podSpecPath: spec/template/spec
  replicasPath: spec//replicas`,
		},
		{
			name: "invalid replicasPath slash only",
			yaml: `- group: example.com
  version: v1
  kind: App
  podSpecPath: spec/template/spec
  replicasPath: "/"`,
		},
		{
			name: "duplicate GVK",
			yaml: `- group: example.com
  version: v1
  kind: App
  containerPath: spec/template/spec
- group: example.com
  version: v1
  kind: App
  containerPath: spec/other`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.yaml)); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestDefaultConfigPathAndLoadDefault(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	got, err := DefaultConfigPath()
	if err != nil {
		t.Fatalf("DefaultConfigPath failed: %v", err)
	}
	want := filepath.Join(tmp, "kubectl-container-resource-aggregator", "config.yaml")
	if got != want {
		t.Errorf("DefaultConfigPath: got %q, want %q", got, want)
	}

	cfg, err := LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault should not fail when file is missing: %v", err)
	}
	if len(cfg.Rules) != 0 {
		t.Errorf("expected empty config, got %d rules", len(cfg.Rules))
	}
}

func TestReplicasFields(t *testing.T) {
	cfg, err := Parse([]byte(`
- group: argoproj.io
  kind: Rollout
  podSpecPath: spec/template/spec
  replicasPath: /spec/replicas/
`))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	want := []string{"spec", "replicas"}
	if got := cfg.Rules[0].ReplicasFields(); !reflect.DeepEqual(got, want) {
		t.Fatalf("ReplicasFields: got %v, want %v", got, want)
	}
}
