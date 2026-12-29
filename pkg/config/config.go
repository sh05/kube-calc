package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/yaml"
)

const (
	appConfigDir  = "kubectl-container-resource-aggregator"
	appConfigFile = "config.yaml"
)

// CustomResourceRule maps a Kubernetes GVK (or Group/Kind wildcard) to its PodSpec path.
type CustomResourceRule struct {
	Group         string `json:"group"`
	Version       string `json:"version,omitempty"`
	Kind          string `json:"kind"`
	ContainerPath string `json:"containerPath,omitempty"`
	PodSpecPath   string `json:"podSpecPath,omitempty"`
	ReplicasPath  string `json:"replicasPath,omitempty"`
}

// EffectivePodSpecPath returns PodSpecPath if set, otherwise ContainerPath.
func (r CustomResourceRule) EffectivePodSpecPath() string {
	if r.PodSpecPath != "" {
		return r.PodSpecPath
	}
	return r.ContainerPath
}

// PodSpecFields splits the slash-delimited PodSpec path into field names for unstructured.NestedMap.
func (r CustomResourceRule) PodSpecFields() []string {
	return splitPath(r.EffectivePodSpecPath())
}

// ReplicasFields splits the slash-delimited ReplicasPath into field names for unstructured.NestedInt64.
func (r CustomResourceRule) ReplicasFields() []string {
	return splitPath(r.ReplicasPath)
}

func splitPath(raw string) []string {
	trimmed := strings.Trim(raw, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// Config holds custom resource extraction rules.
type Config struct {
	Rules []CustomResourceRule
}

// Parse decodes and validates a YAML list of CustomResourceRule entries.
func Parse(data []byte) (*Config, error) {
	var rules []CustomResourceRule
	if err := yaml.Unmarshal(data, &rules); err != nil {
		return nil, fmt.Errorf("failed to parse config YAML: %w", err)
	}

	seen := make(map[schema.GroupVersionKind]struct{}, len(rules))
	for i, rule := range rules {
		if strings.TrimSpace(rule.Kind) == "" {
			return nil, fmt.Errorf("rule[%d]: kind is required", i)
		}

		if rule.ContainerPath != "" && rule.PodSpecPath != "" && rule.ContainerPath != rule.PodSpecPath {
			return nil, fmt.Errorf("rule[%d] (%s): conflicting containerPath %q and podSpecPath %q", i, rule.Kind, rule.ContainerPath, rule.PodSpecPath)
		}

		rawPath := rule.EffectivePodSpecPath()
		if err := validatePath(rawPath); err != nil {
			return nil, fmt.Errorf("rule[%d] (%s): invalid path %q: %w", i, rule.Kind, rawPath, err)
		}
		if rule.ReplicasPath != "" {
			if err := validatePath(rule.ReplicasPath); err != nil {
				return nil, fmt.Errorf("rule[%d] (%s): invalid replicasPath %q: %w", i, rule.Kind, rule.ReplicasPath, err)
			}
		}

		key := schema.GroupVersionKind{Group: rule.Group, Version: rule.Version, Kind: rule.Kind}
		if _, dup := seen[key]; dup {
			return nil, fmt.Errorf("rule[%d]: duplicate rule for group=%q version=%q kind=%q", i, rule.Group, rule.Version, rule.Kind)
		}
		seen[key] = struct{}{}
	}

	return &Config{Rules: rules}, nil
}

func validatePath(rawPath string) error {
	trimmed := strings.Trim(rawPath, "/")
	if trimmed == "" {
		return errors.New("path must not be empty")
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if strings.TrimSpace(seg) == "" {
			return errors.New("path contains empty segment")
		}
	}
	return nil
}

// LoadFile reads and parses a CR configuration file from path.
func LoadFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file %q: %w", path, err)
	}
	return Parse(data)
}

// DefaultConfigPath returns the default configuration file path under XDG_CONFIG_HOME or ~/.config.
func DefaultConfigPath() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, appConfigDir, appConfigFile), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve home directory: %w", err)
	}
	return filepath.Join(home, ".config", appConfigDir, appConfigFile), nil
}

// LoadDefault loads the default config file if it exists, returning an empty Config if missing.
func LoadDefault() (*Config, error) {
	path, err := DefaultConfigPath()
	if err != nil {
		return nil, err
	}
	cfg, err := LoadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Config{}, nil
		}
		return nil, err
	}
	return cfg, nil
}

// Match returns the best matching rule for gvk.
// Exact (group, version, kind) matches take precedence over version-wildcard (group, "", kind) matches.
func (c *Config) Match(gvk schema.GroupVersionKind) (CustomResourceRule, bool) {
	if c == nil {
		return CustomResourceRule{}, false
	}

	var (
		wildcardRule CustomResourceRule
		hasWildcard  bool
	)

	for _, rule := range c.Rules {
		if rule.Group != gvk.Group || rule.Kind != gvk.Kind {
			continue
		}
		if rule.Version == gvk.Version {
			return rule, true
		}
		if rule.Version == "" {
			wildcardRule = rule
			hasWildcard = true
		}
	}

	return wildcardRule, hasWildcard
}
