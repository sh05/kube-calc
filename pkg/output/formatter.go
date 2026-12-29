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

// BreakdownReport holds per-source resource contributions for a workload Pod.
type BreakdownReport struct {
	ContainerRequests ResourceValues `json:"containerRequests,omitempty"`
	ContainerLimits   ResourceValues `json:"containerLimits,omitempty"`
	InitMaxRequests   ResourceValues `json:"initMaxRequests,omitempty"`
	InitMaxLimits     ResourceValues `json:"initMaxLimits,omitempty"`
	SidecarRequests   ResourceValues `json:"sidecarRequests,omitempty"`
	SidecarLimits     ResourceValues `json:"sidecarLimits,omitempty"`
	PodLevelRequests  ResourceValues `json:"podLevelRequests,omitempty"`
	PodLevelLimits    ResourceValues `json:"podLevelLimits,omitempty"`
	Overhead          ResourceValues `json:"overhead,omitempty"`
}

// WorkloadReport represents the aggregated resource report for a single workload.
type WorkloadReport struct {
	APIVersion    string                  `json:"apiVersion"`
	Kind          string                  `json:"kind"`
	Namespace     string                  `json:"namespace,omitempty"`
	Name          string                  `json:"name"`
	Replicas      int64                   `json:"replicas"`
	PerNode       bool                    `json:"perNode,omitempty"`
	PodRequests   ResourceValues          `json:"podRequests"`
	PodLimits     ResourceValues          `json:"podLimits"`
	TotalRequests ResourceValues          `json:"totalRequests"`
	TotalLimits   ResourceValues          `json:"totalLimits"`
	Breakdown     *BreakdownReport        `json:"breakdown,omitempty"`
	Summary       *resource.Summary       `json:"-"`
	Scaled        resource.ResourceTotals `json:"-"`
}

// TotalsReport represents the grand total across all aggregated workloads.
type TotalsReport struct {
	Requests        ResourceValues          `json:"requests"`
	Limits          ResourceValues          `json:"limits"`
	IncludesPerNode bool                    `json:"includesPerNode,omitempty"`
	Totals          resource.ResourceTotals `json:"-"`
}

// Report is the top-level structured output payload.
type Report struct {
	Workloads  []WorkloadReport `json:"workloads"`
	GrandTotal *TotalsReport    `json:"grandTotal,omitempty"`
}

// FormatOptions configures report rendering.
type FormatOptions struct {
	Format string
	Detail bool
}

// QuantitiesToMap converts a map of resource.Quantity into formatted strings.
func QuantitiesToMap(m map[string]k8sresource.Quantity) ResourceValues {
	out := make(ResourceValues, len(m))
	for k, v := range m {
		q := v
		out[k] = q.String()
	}
	return out
}

func optionalQuantitiesToMap(m map[string]k8sresource.Quantity) ResourceValues {
	if len(m) == 0 {
		return nil
	}
	return QuantitiesToMap(m)
}

// BuildBreakdown converts a Summary into a BreakdownReport, omitting empty maps.
func BuildBreakdown(s *resource.Summary) *BreakdownReport {
	if s == nil {
		return nil
	}
	return &BreakdownReport{
		ContainerRequests: optionalQuantitiesToMap(s.TotalRequests),
		ContainerLimits:   optionalQuantitiesToMap(s.TotalLimits),
		InitMaxRequests:   optionalQuantitiesToMap(s.InitMaxRequests),
		InitMaxLimits:     optionalQuantitiesToMap(s.InitMaxLimits),
		SidecarRequests:   optionalQuantitiesToMap(s.SidecarRequests),
		SidecarLimits:     optionalQuantitiesToMap(s.SidecarLimits),
		PodLevelRequests:  optionalQuantitiesToMap(s.PodLevelRequests),
		PodLevelLimits:    optionalQuantitiesToMap(s.PodLevelLimits),
		Overhead:          optionalQuantitiesToMap(s.Overhead),
	}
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
	return FormatReportWithOptions(w, report, FormatOptions{Format: format})
}

// FormatReportWithOptions writes report to w using opts.
func FormatReportWithOptions(w io.Writer, report Report, opts FormatOptions) error {
	switch opts.Format {
	case "", "table":
		if opts.Detail {
			return formatDetail(w, report)
		}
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
		return fmt.Errorf("unsupported output format %q: must be one of table, json, yaml", opts.Format)
	}
}

func formatDetail(w io.Writer, report Report) error {
	for _, wl := range report.Workloads {
		label := fmt.Sprintf("%s/%s", wl.Kind, wl.Name)
		if wl.Namespace != "" {
			label = fmt.Sprintf("%s/%s", wl.Namespace, label)
		}
		scaleLabel := fmt.Sprintf("replicas=%d", wl.Replicas)
		if wl.PerNode {
			scaleLabel = "per-node"
		}
		if _, err := fmt.Fprintf(w, "%s (%s):\n", label, scaleLabel); err != nil {
			return err
		}

		body := ""
		if wl.Summary != nil {
			body = wl.Summary.Format()
		}
		if body == "" {
			if _, err := fmt.Fprint(w, "  (no resources specified)\n\n"); err != nil {
				return err
			}
		} else if _, err := fmt.Fprint(w, body); err != nil {
			return err
		}

		if len(wl.TotalRequests) > 0 || len(wl.TotalLimits) > 0 {
			if _, err := fmt.Fprintf(w, "Workload Total (%s):\n", scaleLabel); err != nil {
				return err
			}
			totalsStr := wl.Scaled.Format()
			if totalsStr == "" {
				totalsStr = fmt.Sprintf("  Requests: %s\n  Limits:   %s\n\n", FormatResourceInline(wl.TotalRequests), FormatResourceInline(wl.TotalLimits))
			}
			if _, err := fmt.Fprint(w, totalsStr); err != nil {
				return err
			}
		}
	}

	if report.GrandTotal != nil {
		if _, err := fmt.Fprintln(w, "Grand Total:"); err != nil {
			return err
		}
		totalsStr := report.GrandTotal.Totals.Format()
		if totalsStr == "" {
			totalsStr = "  (no resources specified)\n\n"
		}
		if _, err := fmt.Fprint(w, totalsStr); err != nil {
			return err
		}
		if report.GrandTotal.IncludesPerNode {
			if _, err := fmt.Fprintln(w, "Note: Grand Total counts DaemonSet workloads as 1 pod (per-node)."); err != nil {
				return err
			}
		}
	}

	return nil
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
