package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	k8sresource "k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/yaml"
)

func sampleReport(includePerNode bool) Report {
	return Report{
		Workloads: []WorkloadReport{
			{
				APIVersion:    "apps/v1",
				Kind:          "Deployment",
				Namespace:     "default",
				Name:          "web",
				Replicas:      3,
				PodRequests:   ResourceValues{"cpu": "250m", "memory": "64Mi"},
				PodLimits:     ResourceValues{"cpu": "500m", "memory": "128Mi"},
				TotalRequests: ResourceValues{"cpu": "750m", "memory": "192Mi"},
				TotalLimits:   ResourceValues{"cpu": "1500m", "memory": "384Mi"},
			},
			{
				APIVersion:    "apps/v1",
				Kind:          "DaemonSet",
				Name:          "agent",
				Replicas:      1,
				PerNode:       true,
				PodRequests:   ResourceValues{"cpu": "100m"},
				PodLimits:     ResourceValues{},
				TotalRequests: ResourceValues{"cpu": "100m"},
				TotalLimits:   ResourceValues{},
			},
		},
		GrandTotal: &TotalsReport{
			Requests:        ResourceValues{"cpu": "850m", "memory": "192Mi"},
			Limits:          ResourceValues{"cpu": "1500m", "memory": "384Mi"},
			IncludesPerNode: includePerNode,
		},
	}
}

func TestFormatReportTable(t *testing.T) {
	t.Run("with per-node note", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReport(&buf, sampleReport(true), "table"); err != nil {
			t.Fatalf("FormatReport failed: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			"NAMESPACE", "WORKLOAD", "REPLICAS", "POD REQUESTS", "POD LIMITS", "TOTAL REQUESTS", "TOTAL LIMITS",
			"default", "Deployment/web", "3", "cpu=250m, memory=64Mi", "cpu=750m, memory=192Mi",
			"DaemonSet/agent", "per-node", "cpu=100m",
			"TOTAL", "cpu=850m, memory=192Mi",
			"Note: TOTAL counts DaemonSet workloads as 1 pod (per-node).",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("table output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("without per-node note", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReport(&buf, sampleReport(false), "table"); err != nil {
			t.Fatalf("FormatReport failed: %v", err)
		}
		if strings.Contains(buf.String(), "Note: TOTAL counts") {
			t.Errorf("did not expect per-node note:\n%s", buf.String())
		}
	})
}

func TestFormatReportJSONAndYAML(t *testing.T) {
	rep := sampleReport(true)

	t.Run("json", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReport(&buf, rep, "json"); err != nil {
			t.Fatalf("FormatReport(json) failed: %v", err)
		}
		var decoded Report
		if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
			t.Fatalf("invalid JSON output: %v\n%s", err, buf.String())
		}
		if len(decoded.Workloads) != 2 || decoded.GrandTotal == nil {
			t.Fatalf("unexpected decoded JSON report: %+v", decoded)
		}
	})

	t.Run("yaml", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReport(&buf, rep, "yaml"); err != nil {
			t.Fatalf("FormatReport(yaml) failed: %v", err)
		}
		var decoded Report
		if err := yaml.Unmarshal(buf.Bytes(), &decoded); err != nil {
			t.Fatalf("invalid YAML output: %v\n%s", err, buf.String())
		}
		if len(decoded.Workloads) != 2 || decoded.GrandTotal == nil {
			t.Fatalf("unexpected decoded YAML report: %+v", decoded)
		}
	})
}

func TestFormatReportUnsupportedFormat(t *testing.T) {
	var buf bytes.Buffer
	if err := FormatReport(&buf, Report{}, "xml"); err == nil {
		t.Fatal("expected error for unsupported output format, got nil")
	}
}

func TestQuantitiesToMapAndInline(t *testing.T) {
	got := QuantitiesToMap(map[string]k8sresource.Quantity{
		"memory": k8sresource.MustParse("64Mi"),
		"cpu":    k8sresource.MustParse("250m"),
	})
	if inline := FormatResourceInline(got); inline != "cpu=250m, memory=64Mi" {
		t.Errorf("got %q, want %q", inline, "cpu=250m, memory=64Mi")
	}
	if empty := FormatResourceInline(nil); empty != "-" {
		t.Errorf("got %q, want %q", empty, "-")
	}
}
