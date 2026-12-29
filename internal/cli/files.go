package cli

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sh05/kube-calc/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// LoadManifestFiles decodes Kubernetes manifests strictly from stdin (when paths is empty or contains "-"),
// files, or directories (optionally recursively).
func LoadManifestFiles(paths []string, recursive bool, stdin io.Reader) ([]*unstructured.Unstructured, error) {
	objs, _, err := LoadManifestFilesWithStats(paths, recursive, stdin, true, false, io.Discard)
	return objs, err
}

// LoadManifestFilesWithOptions decodes Kubernetes manifests from stdin, files, or directories.
// When strict is false, non-Kubernetes YAML/JSON documents are skipped and reported to stderr.
func LoadManifestFilesWithOptions(paths []string, recursive bool, stdin io.Reader, strict bool, stderr io.Writer) ([]*unstructured.Unstructured, error) {
	objs, _, err := LoadManifestFilesWithStats(paths, recursive, stdin, strict, true, stderr)
	return objs, err
}

// LoadManifestFilesWithStats decodes manifests and returns the count of skipped non-Kubernetes documents.
// When verbose is false, skip reasons are not written individually to stderr.
func LoadManifestFilesWithStats(paths []string, recursive bool, stdin io.Reader, strict, verbose bool, stderr io.Writer) ([]*unstructured.Unstructured, int, error) {
	if len(paths) == 0 {
		var skipped int
		objs, err := decodeReader(stdin, "stdin", strict, verbose, stderr, &skipped)
		return objs, skipped, err
	}

	var (
		all     []*unstructured.Unstructured
		skipped int
	)
	for _, p := range paths {
		if p == "-" {
			objs, err := decodeReader(stdin, "stdin", strict, verbose, stderr, &skipped)
			if err != nil {
				return nil, skipped, fmt.Errorf("failed to decode stdin: %w", err)
			}
			all = append(all, objs...)
			continue
		}

		info, err := os.Stat(p)
		if err != nil {
			return nil, skipped, fmt.Errorf("failed to stat %q: %w", p, err)
		}

		if !info.IsDir() {
			objs, err := decodeFile(p, strict, verbose, stderr, &skipped)
			if err != nil {
				return nil, skipped, err
			}
			all = append(all, objs...)
			continue
		}

		files, err := collectManifestPaths(p, recursive)
		if err != nil {
			return nil, skipped, err
		}
		for _, fp := range files {
			objs, err := decodeFile(fp, strict, verbose, stderr, &skipped)
			if err != nil {
				return nil, skipped, err
			}
			all = append(all, objs...)
		}
	}

	return all, skipped, nil
}

func decodeReader(r io.Reader, source string, strict, verbose bool, stderr io.Writer, skipped *int) ([]*unstructured.Unstructured, error) {
	var opts manifest.DecodeOptions
	if !strict {
		opts.OnSkipNonK8s = func(reason string) {
			*skipped++
			if verbose && stderr != nil {
				_, _ = fmt.Fprintf(stderr, "Skipping %s: %s\n", source, reason)
			}
		}
	}
	return manifest.DecodeWithOptions(r, opts)
}

func decodeFile(path string, strict, verbose bool, stderr io.Writer, skipped *int) ([]*unstructured.Unstructured, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	objs, err := decodeReader(f, path, strict, verbose, stderr, skipped)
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
