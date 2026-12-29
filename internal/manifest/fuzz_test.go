package manifest

import (
	"bytes"
	"testing"
)

func FuzzDecode(f *testing.F) {
	seeds := [][]byte{
		[]byte(""),
		[]byte("---\n# comment only\n---\n"),
		[]byte("apiVersion: v1\nkind: Pod\nmetadata:\n  name: nginx\nspec:\n  containers:\n  - name: app\n"),
		[]byte("apiVersion: v1\nkind: List\nitems:\n- apiVersion: apps/v1\n  kind: Deployment\n  metadata:\n    name: web\n"),
		[]byte("replicaCount: 2\nimage:\n  repository: nginx\n"),
		[]byte("- group: argoproj.io\n  kind: Rollout\n  podSpecPath: spec/template/spec\n"),
		[]byte("apiVersion: [unclosed\nkind: Pod\n"),
		[]byte(`{"apiVersion":"v1","kind":"Pod","metadata":{"name":"p"},"spec":{"containers":[]}}`),
		[]byte("null\n"),
		[]byte("12345\n"),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = Decode(bytes.NewReader(data))
		_, _ = DecodeWithOptions(bytes.NewReader(data), DecodeOptions{
			OnSkipNonK8s: func(string) {},
		})
	})
}
