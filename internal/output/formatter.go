package output

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/sh05/kube-calc/internal/resource"
	k8sresource "k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/yaml"
)

// QuantityValue represents a Kubernetes quantity in both human-readable and numeric forms for jq/CI use.
type QuantityValue struct {
	Raw        string  `json:"raw"`
	Value      float64 `json:"value"`
	MilliValue int64   `json:"milliValue"`
}

// ResourceValues maps resource names to structured QuantityValue entries.
type ResourceValues map[string]QuantityValue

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
	APIVersion       string                  `json:"apiVersion"`
	Kind             string                  `json:"kind"`
	Namespace        string                  `json:"namespace,omitempty"`
	Name             string                  `json:"name"`
	Replicas         int64                   `json:"replicas"`
	PerNode          bool                    `json:"perNode,omitempty"`
	PodRequests      ResourceValues          `json:"podRequests"`
	PodLimits        ResourceValues          `json:"podLimits"`
	WorkloadRequests ResourceValues          `json:"workloadRequests"`
	WorkloadLimits   ResourceValues          `json:"workloadLimits"`
	Breakdown        *BreakdownReport        `json:"breakdown,omitempty"`
	Summary          *resource.Summary       `json:"-"`
	Scaled           resource.ResourceTotals `json:"-"`
}

// NamespaceReport represents aggregated resource totals for a single Kubernetes namespace.
type NamespaceReport struct {
	Namespace       string                  `json:"namespace"`
	WorkloadCount   int                     `json:"workloadCount"`
	IncludesPerNode bool                    `json:"includesPerNode,omitempty"`
	Requests        ResourceValues          `json:"requests"`
	Limits          ResourceValues          `json:"limits"`
	Totals          resource.ResourceTotals `json:"-"`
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
	Workloads  []WorkloadReport  `json:"workloads"`
	Groups     []NamespaceReport `json:"groups,omitempty"`
	GrandTotal *TotalsReport     `json:"grandTotal,omitempty"`
}

// FormatOptions configures report rendering.
type FormatOptions struct {
	Format     string
	Detail     bool
	PerPod     bool
	CPUUnit    string
	MemoryUnit string
	GroupBy    string
}

// QuantitiesToMap converts a map of resource.Quantity into structured QuantityValue entries.
func QuantitiesToMap(m map[string]k8sresource.Quantity) ResourceValues {
	out := make(ResourceValues, len(m))
	for k, v := range m {
		q := v
		out[k] = QuantityValue{
			Raw:        q.String(),
			Value:      q.AsApproximateFloat64(),
			MilliValue: q.MilliValue(),
		}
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
		ContainerRequests: optionalQuantitiesToMap(s.ContainerRequests),
		ContainerLimits:   optionalQuantitiesToMap(s.ContainerLimits),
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
		parts[i] = k + "=" + m[k].Raw
	}
	return strings.Join(parts, ", ")
}

// FormatReport writes report to w in table, wide, json, yaml, markdown (md), or csv format.
func FormatReport(w io.Writer, report Report, format string) error {
	return FormatReportWithOptions(w, report, FormatOptions{Format: format})
}

// FormatReportWithOptions writes report to w using opts.
func FormatReportWithOptions(w io.Writer, report Report, opts FormatOptions) error {
	switch opts.Format {
	case "", "table":
		if opts.GroupBy == "namespace" {
			return formatGroupTable(w, report, opts)
		}
		if opts.Detail {
			return formatDetail(w, report)
		}
		return formatTable(w, report, opts)
	case "wide":
		if opts.GroupBy == "namespace" {
			return formatGroupTable(w, report, opts)
		}
		return formatWide(w, report, opts)
	case "markdown", "md":
		return formatMarkdown(w, report, opts)
	case "csv":
		return formatCSV(w, report, opts)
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
		return fmt.Errorf("unsupported output format %q: must be one of table, wide, json, yaml, markdown (md), csv", opts.Format)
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

		if len(wl.WorkloadRequests) > 0 || len(wl.WorkloadLimits) > 0 {
			if _, err := fmt.Fprintf(w, "Workload Total (%s):\n", scaleLabel); err != nil {
				return err
			}
			totalsStr := wl.Scaled.Format()
			if totalsStr == "" {
				totalsStr = fmt.Sprintf("  Requests: %s\n  Limits:   %s\n\n", FormatResourceInline(wl.WorkloadRequests), FormatResourceInline(wl.WorkloadLimits))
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

func workloadQuantities(wl WorkloadReport, perPod bool) (reqs, lims map[string]k8sresource.Quantity) {
	if perPod {
		if wl.Summary != nil {
			return wl.Summary.EffectiveRequests, wl.Summary.EffectiveLimits
		}
		return parseStringMap(wl.PodRequests), parseStringMap(wl.PodLimits)
	}
	if len(wl.Scaled.Requests) > 0 || len(wl.Scaled.Limits) > 0 {
		return wl.Scaled.Requests, wl.Scaled.Limits
	}
	return parseStringMap(wl.WorkloadRequests), parseStringMap(wl.WorkloadLimits)
}

func grandTotalQuantities(t *TotalsReport) (reqs, lims map[string]k8sresource.Quantity) {
	if len(t.Totals.Requests) > 0 || len(t.Totals.Limits) > 0 {
		return t.Totals.Requests, t.Totals.Limits
	}
	return parseStringMap(t.Requests), parseStringMap(t.Limits)
}

func parseStringMap(m ResourceValues) map[string]k8sresource.Quantity {
	out := make(map[string]k8sresource.Quantity, len(m))
	for k, v := range m {
		if q, err := k8sresource.ParseQuantity(v.Raw); err == nil {
			out[k] = q
		}
	}
	return out
}

func hasOtherResources(maps ...map[string]k8sresource.Quantity) bool {
	for _, m := range maps {
		for k := range m {
			if k != "cpu" && k != "memory" {
				return true
			}
		}
	}
	return false
}

func formatPair(reqs, lims map[string]k8sresource.Quantity, key string, fmtFn func(k8sresource.Quantity) string) string {
	r, hasR := reqs[key]
	l, hasL := lims[key]
	rs, ls := "-", "-"
	if hasR {
		rs = fmtFn(r)
	}
	if hasL {
		ls = fmtFn(l)
	}
	return rs + " / " + ls
}

func formatOtherPair(reqs, lims map[string]k8sresource.Quantity) string {
	keys := make(map[string]struct{})
	for k := range reqs {
		if k != "cpu" && k != "memory" {
			keys[k] = struct{}{}
		}
	}
	for k := range lims {
		if k != "cpu" && k != "memory" {
			keys[k] = struct{}{}
		}
	}
	if len(keys) == 0 {
		return "-"
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	parts := make([]string, len(sorted))
	for i, k := range sorted {
		r, hasR := reqs[k]
		l, hasL := lims[k]
		rs, ls := "-", "-"
		if hasR {
			rs = r.String()
		}
		if hasL {
			ls = l.String()
		}
		parts[i] = fmt.Sprintf("%s=%s/%s", k, rs, ls)
	}
	return strings.Join(parts, ", ")
}

func formatTable(w io.Writer, report Report, opts FormatOptions) error {
	showOther := false
	for _, wl := range report.Workloads {
		reqs, lims := workloadQuantities(wl, opts.PerPod)
		if hasOtherResources(reqs, lims) {
			showOther = true
			break
		}
	}
	if !showOther && report.GrandTotal != nil {
		reqs, lims := grandTotalQuantities(report.GrandTotal)
		showOther = hasOtherResources(reqs, lims)
	}

	cpuFmt := func(q k8sresource.Quantity) string { return FormatCPU(q, opts.CPUUnit) }
	memFmt := func(q k8sresource.Quantity) string { return FormatMemory(q, opts.MemoryUnit) }

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	header := "NAMESPACE\tWORKLOAD\tREPLICAS\tCPU (REQ/LIM)\tMEM (REQ/LIM)"
	if showOther {
		header += "\tOTHER"
	}
	if _, err := fmt.Fprintln(tw, header); err != nil {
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
		reqs, lims := workloadQuantities(wl, opts.PerPod)
		line := fmt.Sprintf(
			"%s\t%s/%s\t%s\t%s\t%s",
			ns,
			wl.Kind,
			wl.Name,
			replicas,
			formatPair(reqs, lims, "cpu", cpuFmt),
			formatPair(reqs, lims, "memory", memFmt),
		)
		if showOther {
			line += "\t" + formatOtherPair(reqs, lims)
		}
		if _, err := fmt.Fprintln(tw, line); err != nil {
			return err
		}
	}

	if report.GrandTotal != nil {
		reqs, lims := grandTotalQuantities(report.GrandTotal)
		line := fmt.Sprintf(
			"-\tTOTAL\t-\t%s\t%s",
			formatPair(reqs, lims, "cpu", cpuFmt),
			formatPair(reqs, lims, "memory", memFmt),
		)
		if showOther {
			line += "\t" + formatOtherPair(reqs, lims)
		}
		if _, err := fmt.Fprintln(tw, line); err != nil {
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

func formatWide(w io.Writer, report Report, opts FormatOptions) error {
	showOther := false
	for _, wl := range report.Workloads {
		pr, pl := workloadQuantities(wl, true)
		tr, tl := workloadQuantities(wl, false)
		if hasOtherResources(pr, pl, tr, tl) {
			showOther = true
			break
		}
	}
	if !showOther && report.GrandTotal != nil {
		reqs, lims := grandTotalQuantities(report.GrandTotal)
		showOther = hasOtherResources(reqs, lims)
	}

	cpuFmt := func(q k8sresource.Quantity) string { return FormatCPU(q, opts.CPUUnit) }
	memFmt := func(q k8sresource.Quantity) string { return FormatMemory(q, opts.MemoryUnit) }

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	header := "NAMESPACE\tWORKLOAD\tREPLICAS\tPOD CPU (R/L)\tPOD MEM (R/L)\tTOTAL CPU (R/L)\tTOTAL MEM (R/L)"
	if showOther {
		header += "\tPOD OTHER\tTOTAL OTHER"
	}
	if _, err := fmt.Fprintln(tw, header); err != nil {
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
		pr, pl := workloadQuantities(wl, true)
		tr, tl := workloadQuantities(wl, false)
		line := fmt.Sprintf(
			"%s\t%s/%s\t%s\t%s\t%s\t%s\t%s",
			ns,
			wl.Kind,
			wl.Name,
			replicas,
			formatPair(pr, pl, "cpu", cpuFmt),
			formatPair(pr, pl, "memory", memFmt),
			formatPair(tr, tl, "cpu", cpuFmt),
			formatPair(tr, tl, "memory", memFmt),
		)
		if showOther {
			line += "\t" + formatOtherPair(pr, pl) + "\t" + formatOtherPair(tr, tl)
		}
		if _, err := fmt.Fprintln(tw, line); err != nil {
			return err
		}
	}

	if report.GrandTotal != nil {
		reqs, lims := grandTotalQuantities(report.GrandTotal)
		line := fmt.Sprintf(
			"-\tTOTAL\t-\t-\t-\t%s\t%s",
			formatPair(reqs, lims, "cpu", cpuFmt),
			formatPair(reqs, lims, "memory", memFmt),
		)
		if showOther {
			line += "\t-\t" + formatOtherPair(reqs, lims)
		}
		if _, err := fmt.Fprintln(tw, line); err != nil {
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
