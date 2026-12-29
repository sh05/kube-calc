package cmd

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sh05/kubectl-container-resource-aggregator/pkg/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// LoadManifestFiles decodes Kubernetes manifests from stdin (when paths is empty or contains "-"),
// files, or directories (optionally recursively).
func LoadManifestFiles(paths []string, recursive bool, stdin io.Reader) ([]*unstructured.Unstructured, error) {
	if len(paths) == 0 {
		return manifest.Decode(stdin)
	}

	var all []*unstructured.Unstructured
	for _, p := range paths {
		if p == "-" {
			objs, err := manifest.Decode(stdin)
			if err != nil {
				return nil, fmt.Errorf("failed to decode stdin: %w", err)
			}
			all = append(all, objs...)
			continue
		}

		info, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("failed to stat %q: %w", p, err)
		}

		if !info.IsDir() {
			objs, err := decodeFile(p)
			if err != nil {
				return nil, err
			}
			all = append(all, objs...)
			continue
		}

		files, err := collectManifestPaths(p, recursive)
		if err != nil {
			return nil, err
		}
		for _, fp := range files {
			objs, err := decodeFile(fp)
			if err != nil {
				return nil, err
			}
			all = append(all, objs...)
		}
	}

	return all, nil
}

func decodeFile(path string) ([]*unstructured.Unstructured, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	objs, err := manifest.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("failed to decode %q: %w", path, err)
	}
	return objs, nil
}

func collectManifestPaths(dir string, recursive bool) ([]string, error) {
	var files []string

	if recursive {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && isManifestFile(path) {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("failed to walk directory %q: %w", dir, err)
		}
	} else {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, fmt.Errorf("failed to read directory %q: %w", dir, err)
		}
		for _, entry := range entries {
			if !entry.IsDir() && isManifestFile(entry.Name()) {
				files = append(files, filepath.Join(dir, entry.Name()))
			}
		}
	}

	sort.Strings(files)
	return files, nil
}

func isManifestFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml", ".json":
		return true
	default:
		return false
	}
}
