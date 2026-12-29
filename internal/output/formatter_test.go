package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sh05/kube-calc/internal/resource"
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
	t.Run("compact table with per-node note", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReport(&buf, sampleReport(true), "table"); err != nil {
			t.Fatalf("FormatReport failed: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			"NAMESPACE", "WORKLOAD", "REPLICAS", "CPU (REQ/LIM)", "MEM (REQ/LIM)",
			"default", "Deployment/web", "3", "750m / 1500m", "192Mi / 384Mi",
			"DaemonSet/agent", "per-node", "100m / -", "- / -",
			"TOTAL", "850m / 1500m",
			"Note: TOTAL counts DaemonSet workloads as 1 pod (per-node).",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("table output missing %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "OTHER") {
			t.Errorf("did not expect OTHER column when only cpu/memory exist:\n%s", out)
		}
	})

	t.Run("per-pod and unit options", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReportWithOptions(&buf, sampleReport(false), FormatOptions{
			Format:     "table",
			PerPod:     true,
			CPUUnit:    "core",
			MemoryUnit: "Gi",
		}); err != nil {
			t.Fatalf("FormatReportWithOptions failed: %v", err)
		}
		out := buf.String()
		for _, want := range []string{"0.25 / 0.5", "0.06Gi / 0.12Gi", "0.1 / -"} {
			if !strings.Contains(out, want) {
				t.Errorf("per-pod output missing %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "Note: TOTAL counts") {
			t.Errorf("did not expect per-node note:\n%s", out)
		}
	})

	t.Run("wide format shows OTHER when extended resources exist", func(t *testing.T) {
		rep := sampleReport(false)
		rep.Workloads[0].PodRequests["nvidia.com/gpu"] = "1"
		rep.Workloads[0].PodLimits["nvidia.com/gpu"] = "1"
		rep.Workloads[0].TotalRequests["nvidia.com/gpu"] = "3"
		rep.Workloads[0].TotalLimits["nvidia.com/gpu"] = "3"

		var buf bytes.Buffer
		if err := FormatReport(&buf, rep, "wide"); err != nil {
			t.Fatalf("FormatReport(wide) failed: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			"POD CPU (R/L)", "POD MEM (R/L)", "TOTAL CPU (R/L)", "TOTAL MEM (R/L)", "POD OTHER", "TOTAL OTHER",
			"nvidia.com/gpu=1/1", "nvidia.com/gpu=3/3",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("wide output missing %q:\n%s", want, out)
			}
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

func TestFormatReportDetail(t *testing.T) {
	summary, err := resource.Aggregate(map[string]interface{}{
		"overhead": map[string]interface{}{"cpu": "50m"},
		"initContainers": []interface{}{
			map[string]interface{}{
				"name":          "envoy",
				"restartPolicy": "Always",
				"resources": map[string]interface{}{
					"requests": map[string]interface{}{"cpu": "100m"},
				},
			},
			map[string]interface{}{
				"name": "migrate",
				"resources": map[string]interface{}{
					"requests": map[string]interface{}{"cpu": "400m"},
				},
			},
		},
		"containers": []interface{}{
			map[string]interface{}{
				"name": "app",
				"resources": map[string]interface{}{
					"requests": map[string]interface{}{"cpu": "300m"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("Aggregate failed: %v", err)
	}
	scaled := summary.ScaleEffective(2)
	rep := Report{
		Workloads: []WorkloadReport{
			{
				APIVersion:    "apps/v1",
				Kind:          "Deployment",
				Namespace:     "prod",
				Name:          "api",
				Replicas:      2,
				PodRequests:   QuantitiesToMap(summary.EffectiveRequests),
				PodLimits:     QuantitiesToMap(summary.EffectiveLimits),
				TotalRequests: QuantitiesToMap(scaled.Requests),
				TotalLimits:   QuantitiesToMap(scaled.Limits),
				Breakdown:     BuildBreakdown(summary),
				Summary:       summary,
				Scaled:        scaled,
			},
		},
		GrandTotal: &TotalsReport{
			Requests: QuantitiesToMap(scaled.Requests),
			Limits:   QuantitiesToMap(scaled.Limits),
			Totals:   scaled,
		},
	}

	t.Run("table detail", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReportWithOptions(&buf, rep, FormatOptions{Format: "table", Detail: true}); err != nil {
			t.Fatalf("FormatReportWithOptions failed: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			"prod/Deployment/api (replicas=2):",
			"InitMax Requests: 500m",
			"Sidecar Requests: 100m",
			"Container Requests: 300m",
			"Effective Request: 550m",
			"Overhead:         50m",
			"Workload Total (replicas=2):",
			"Grand Total:",
			"Requests: 1100m",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("detail table output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("json detail includes breakdown", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReportWithOptions(&buf, rep, FormatOptions{Format: "json", Detail: true}); err != nil {
			t.Fatalf("FormatReportWithOptions(json) failed: %v", err)
		}
		var decoded Report
		if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		bd := decoded.Workloads[0].Breakdown
		if bd == nil || bd.SidecarRequests["cpu"] != "100m" || bd.Overhead["cpu"] != "50m" {
			t.Fatalf("unexpected breakdown: %+v", bd)
		}
	})

	t.Run("yaml detail includes breakdown", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReportWithOptions(&buf, rep, FormatOptions{Format: "yaml", Detail: true}); err != nil {
			t.Fatalf("FormatReportWithOptions(yaml) failed: %v", err)
		}
		var decoded Report
		if err := yaml.Unmarshal(buf.Bytes(), &decoded); err != nil {
			t.Fatalf("invalid YAML: %v", err)
		}
		bd := decoded.Workloads[0].Breakdown
		if bd == nil || bd.InitMaxRequests["cpu"] != "500m" {
			t.Fatalf("unexpected breakdown: %+v", bd)
		}
	})
}
