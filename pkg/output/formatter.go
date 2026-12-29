package output

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/sh05/kubectl-container-resource-aggregator/pkg/resource"
	k8sresource "k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/yaml"
)

// ResourceValues maps resource names to formatted Kubernetes quantity strings.
type ResourceValues map[string]string

// WorkloadReport represents the aggregated resource report for a single workload.
type WorkloadReport struct {
	APIVersion    string            `json:"apiVersion"`
	Kind          string            `json:"kind"`
	Namespace     string            `json:"namespace,omitempty"`
	Name          string            `json:"name"`
	Replicas      int64             `json:"replicas"`
	PerNode       bool              `json:"perNode,omitempty"`
	PodRequests   ResourceValues    `json:"podRequests"`
	PodLimits     ResourceValues    `json:"podLimits"`
	TotalRequests ResourceValues    `json:"totalRequests"`
	TotalLimits   ResourceValues    `json:"totalLimits"`
	Summary       *resource.Summary `json:"-"`
}

// TotalsReport represents the grand total across all aggregated workloads.
type TotalsReport struct {
	Requests        ResourceValues `json:"requests"`
	Limits          ResourceValues `json:"limits"`
	IncludesPerNode bool           `json:"includesPerNode,omitempty"`
}

// Report is the top-level structured output payload.
type Report struct {
	Workloads  []WorkloadReport `json:"workloads"`
	GrandTotal *TotalsReport    `json:"grandTotal,omitempty"`
}

// QuantitiesToMap converts a map of resource.Quantity into formatted strings.
func QuantitiesToMap(m map[string]k8sresource.Quantity) ResourceValues {
	out := make(ResourceValues, len(m))
	for k, v := range m {
		q := v.DeepCopy()
		out[k] = q.String()
	}
	return out
}

// FormatResourceInline renders resource values sorted by key as "cpu=250m, memory=64Mi", or "-" when empty.
func FormatResourceInline(m ResourceValues) string {
	if len(m) == 0 {
		return "-"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + m[k]
	}
	return strings.Join(parts, ", ")
}

// FormatReport writes report to w in table, json, or yaml format.
func FormatReport(w io.Writer, report Report, format string) error {
	switch format {
	case "", "table":
		return formatTable(w, report)
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	case "yaml":
		data, err := yaml.Marshal(report)
		if err != nil {
			return fmt.Errorf("failed to marshal report as YAML: %w", err)
		}
		_, err = w.Write(data)
		return err
	default:
		return fmt.Errorf("unsupported output format %q: must be one of table, json, yaml", format)
	}
}

func formatTable(w io.Writer, report Report) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "NAMESPACE\tWORKLOAD\tREPLICAS\tPOD REQUESTS\tPOD LIMITS\tTOTAL REQUESTS\tTOTAL LIMITS"); err != nil {
		return err
	}

	for _, wl := range report.Workloads {
		ns := wl.Namespace
		if ns == "" {
			ns = "-"
		}
		replicas := strconv.FormatInt(wl.Replicas, 10)
		if wl.PerNode {
			replicas = "per-node"
		}
		if _, err := fmt.Fprintf(
			tw,
			"%s\t%s/%s\t%s\t%s\t%s\t%s\t%s\n",
			ns,
			wl.Kind,
			wl.Name,
			replicas,
			FormatResourceInline(wl.PodRequests),
			FormatResourceInline(wl.PodLimits),
			FormatResourceInline(wl.TotalRequests),
			FormatResourceInline(wl.TotalLimits),
		); err != nil {
			return err
		}
	}

	if report.GrandTotal != nil {
		if _, err := fmt.Fprintf(
			tw,
			"-\tTOTAL\t-\t-\t-\t%s\t%s\n",
			FormatResourceInline(report.GrandTotal.Requests),
			FormatResourceInline(report.GrandTotal.Limits),
		); err != nil {
			return err
		}
	}

	if err := tw.Flush(); err != nil {
		return err
	}

	if report.GrandTotal != nil && report.GrandTotal.IncludesPerNode {
		if _, err := fmt.Fprintln(w, "Note: TOTAL counts DaemonSet workloads as 1 pod (per-node)."); err != nil {
			return err
		}
	}
	return nil
}
