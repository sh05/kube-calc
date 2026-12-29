package output

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sh05/kube-calc/internal/resource"
	k8sresource "k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/yaml"
)

func qv(raw string) QuantityValue {
	q := k8sresource.MustParse(raw)
	return QuantityValue{
		Raw:        q.String(),
		Value:      q.AsApproximateFloat64(),
		MilliValue: q.MilliValue(),
	}
}

func sampleReport(includePerNode bool) Report {
	return Report{
		Workloads: []WorkloadReport{
			{
				APIVersion:       "apps/v1",
				Kind:             "Deployment",
				Namespace:        "default",
				Name:             "web",
				Replicas:         3,
				PodRequests:      ResourceValues{"cpu": qv("250m"), "memory": qv("64Mi")},
				PodLimits:        ResourceValues{"cpu": qv("500m"), "memory": qv("128Mi")},
				WorkloadRequests: ResourceValues{"cpu": qv("750m"), "memory": qv("192Mi")},
				WorkloadLimits:   ResourceValues{"cpu": qv("1500m"), "memory": qv("384Mi")},
			},
			{
				APIVersion:       "apps/v1",
				Kind:             "DaemonSet",
				Name:             "agent",
				Replicas:         1,
				PerNode:          true,
				PodRequests:      ResourceValues{"cpu": qv("100m")},
				PodLimits:        ResourceValues{},
				WorkloadRequests: ResourceValues{"cpu": qv("100m")},
				WorkloadLimits:   ResourceValues{},
			},
		},
		GrandTotal: &TotalsReport{
			Requests:        ResourceValues{"cpu": qv("850m"), "memory": qv("192Mi")},
			Limits:          ResourceValues{"cpu": qv("1500m"), "memory": qv("384Mi")},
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
		rep.Workloads[0].PodRequests["nvidia.com/gpu"] = qv("1")
		rep.Workloads[0].PodLimits["nvidia.com/gpu"] = qv("1")
		rep.Workloads[0].WorkloadRequests["nvidia.com/gpu"] = qv("3")
		rep.Workloads[0].WorkloadLimits["nvidia.com/gpu"] = qv("3")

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
		cpu := decoded.Workloads[0].PodRequests["cpu"]
		if cpu.Raw != "250m" || cpu.Value != 0.25 || cpu.MilliValue != 250 {
			t.Errorf("unexpected cpu QuantityValue: %+v", cpu)
		}
		mem := decoded.Workloads[0].PodLimits["memory"]
		if mem.Raw != "128Mi" || mem.Value != 134217728 || mem.MilliValue != 134217728000 {
			t.Errorf("unexpected mem QuantityValue: %+v", mem)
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
		if got := decoded.Workloads[0].WorkloadRequests["cpu"]; got.MilliValue != 750 {
			t.Errorf("unexpected YAML workloadRequests.cpu: %+v", got)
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
		"gpu":    k8sresource.MustParse("1"),
	})
	if got["gpu"].Raw != "1" || got["gpu"].Value != 1 || got["gpu"].MilliValue != 1000 {
		t.Errorf("unexpected gpu QuantityValue: %+v", got["gpu"])
	}
	if inline := FormatResourceInline(got); inline != "cpu=250m, gpu=1, memory=64Mi" {
		t.Errorf("got %q, want %q", inline, "cpu=250m, gpu=1, memory=64Mi")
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
				APIVersion:       "apps/v1",
				Kind:             "Deployment",
				Namespace:        "prod",
				Name:             "api",
				Replicas:         2,
				PodRequests:      QuantitiesToMap(summary.EffectiveRequests),
				PodLimits:        QuantitiesToMap(summary.EffectiveLimits),
				WorkloadRequests: QuantitiesToMap(scaled.Requests),
				WorkloadLimits:   QuantitiesToMap(scaled.Limits),
				Breakdown:        BuildBreakdown(summary),
				Summary:          summary,
				Scaled:           scaled,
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
		if bd == nil || bd.SidecarRequests["cpu"].Raw != "100m" || bd.Overhead["cpu"].MilliValue != 50 {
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
		if bd == nil || bd.InitMaxRequests["cpu"].Raw != "500m" {
			t.Fatalf("unexpected breakdown: %+v", bd)
		}
	})
}

func TestFormatMarkdownCSVAndGroupByNamespace(t *testing.T) {
	rep := sampleReport(true)
	rep.Groups = []NamespaceReport{
		{
			Namespace:     "default",
			WorkloadCount: 1,
			Requests:      ResourceValues{"cpu": qv("750m"), "memory": qv("192Mi")},
			Limits:        ResourceValues{"cpu": qv("1500m"), "memory": qv("384Mi")},
		},
		{
			Namespace:       "",
			WorkloadCount:   1,
			IncludesPerNode: true,
			Requests:        ResourceValues{"cpu": qv("100m")},
			Limits:          ResourceValues{},
		},
	}

	t.Run("markdown workloads", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReport(&buf, rep, "md"); err != nil {
			t.Fatalf("FormatReport(md) failed: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			"| NAMESPACE | WORKLOAD | REPLICAS | CPU (REQ/LIM) | MEM (REQ/LIM) |",
			"| default | Deployment/web | 3 | 750m / 1500m | 192Mi / 384Mi |",
			"| - | **TOTAL** | - | **850m / 1500m** | **192Mi / 384Mi** |",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("markdown output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("markdown group-by namespace", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReportWithOptions(&buf, rep, FormatOptions{Format: "markdown", GroupBy: "namespace"}); err != nil {
			t.Fatalf("FormatReportWithOptions failed: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			"| NAMESPACE | WORKLOADS | CPU (REQ/LIM) | MEM (REQ/LIM) |",
			"| - | 1* | 100m / - | - / - |",
			"| **TOTAL** | - | **850m / 1500m** | **192Mi / 384Mi** |",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("group markdown output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("csv workloads round-trips via encoding/csv", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReport(&buf, rep, "csv"); err != nil {
			t.Fatalf("FormatReport(csv) failed: %v", err)
		}
		records, err := csv.NewReader(&buf).ReadAll()
		if err != nil {
			t.Fatalf("csv.ReadAll failed: %v", err)
		}
		if len(records) != 4 {
			t.Fatalf("got %d CSV rows (header + 2 + total), want 4", len(records))
		}
		if records[1][6] != "750" || records[3][6] != "850" {
			t.Errorf("unexpected cpu_request_milli values: row1=%v row3=%v", records[1], records[3])
		}
	})

	t.Run("csv group-by namespace round-trips via encoding/csv", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReportWithOptions(&buf, rep, FormatOptions{Format: "csv", GroupBy: "namespace"}); err != nil {
			t.Fatalf("FormatReportWithOptions(csv, group) failed: %v", err)
		}
		records, err := csv.NewReader(&buf).ReadAll()
		if err != nil {
			t.Fatalf("csv.ReadAll failed: %v", err)
		}
		if len(records) != 4 || records[1][0] != "default" || records[3][0] != "TOTAL" {
			t.Fatalf("unexpected group CSV rows: %v", records)
		}
	})

	t.Run("table group-by namespace", func(t *testing.T) {
		var buf bytes.Buffer
		if err := FormatReportWithOptions(&buf, rep, FormatOptions{Format: "table", GroupBy: "namespace"}); err != nil {
			t.Fatalf("FormatReportWithOptions(table, group) failed: %v", err)
		}
		out := buf.String()
		for _, want := range []string{"NAMESPACE", "WORKLOADS", "default", "1*", "TOTAL"} {
			if !strings.Contains(out, want) {
				t.Errorf("group table missing %q:\n%s", want, out)
			}
		}
	})
}
