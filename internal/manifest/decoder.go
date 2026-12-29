package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
)

const decoderBufferSize = 4096

// DecodeOptions configures optional behavior when decoding YAML/JSON manifest streams.
type DecodeOptions struct {
	// OnSkipNonK8s, when non-nil, skips valid YAML/JSON documents that are not
	// Kubernetes objects (non-object top-level values or missing apiVersion/kind)
	// instead of returning an error.
	OnSkipNonK8s func(reason string)
}

// Decode reads one or more YAML/JSON Kubernetes manifests from r,
// skipping empty documents and flattening List/*List resources.
func Decode(r io.Reader) ([]*unstructured.Unstructured, error) {
	return DecodeWithOptions(r, DecodeOptions{})
}

// DecodeWithOptions reads one or more YAML/JSON Kubernetes manifests from r with opts.
func DecodeWithOptions(r io.Reader, opts DecodeOptions) ([]*unstructured.Unstructured, error) {
	dec := utilyaml.NewYAMLOrJSONDecoder(r, decoderBufferSize)
	var result []*unstructured.Unstructured

	for {
		var raw runtime.RawExtension
		if err := dec.Decode(&raw); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("failed to decode manifest: %w", err)
		}

		trimmed := bytes.TrimSpace(raw.Raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			continue
		}

		if trimmed[0] != '{' {
			if opts.OnSkipNonK8s != nil {
				opts.OnSkipNonK8s("not a Kubernetes object")
				continue
			}
			return nil, errors.New("failed to unmarshal manifest: not a JSON/YAML object")
		}

		obj := &unstructured.Unstructured{}
		if err := obj.UnmarshalJSON(trimmed); err != nil {
			if opts.OnSkipNonK8s != nil && (runtime.IsMissingKind(err) || runtime.IsMissingVersion(err)) {
				opts.OnSkipNonK8s(err.Error())
				continue
			}
			return nil, fmt.Errorf("failed to unmarshal manifest: %w", err)
		}
		if obj.GetAPIVersion() == "" {
			err := runtime.NewMissingVersionErr(string(trimmed))
			if opts.OnSkipNonK8s != nil {
				opts.OnSkipNonK8s(err.Error())
				continue
			}
			return nil, fmt.Errorf("failed to unmarshal manifest: %w", err)
		}

		if err := flattenObject(obj, &result); err != nil {
			return nil, err
		}
	}

	return result, nil
}

func flattenObject(obj *unstructured.Unstructured, out *[]*unstructured.Unstructured) error {
	if !obj.IsList() {
		*out = append(*out, obj)
		return nil
	}

	return obj.EachListItem(func(item runtime.Object) error {
		u, ok := item.(*unstructured.Unstructured)
		if !ok {
			return fmt.Errorf("unexpected list item type: %T", item)
		}
		return flattenObject(u, out)
	})
}
