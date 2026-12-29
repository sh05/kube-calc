package output

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	k8sresource "k8s.io/apimachinery/pkg/api/resource"
)

func groupQuantities(g NamespaceReport) (reqs, lims map[string]k8sresource.Quantity) {
	if len(g.Totals.Requests) > 0 || len(g.Totals.Limits) > 0 {
		return g.Totals.Requests, g.Totals.Limits
	}
	return parseStringMap(g.Requests), parseStringMap(g.Limits)
}

func formatGroupTable(w io.Writer, report Report, opts FormatOptions) error {
	showOther := false
	for _, g := range report.Groups {
		reqs, lims := groupQuantities(g)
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
	header := "NAMESPACE\tWORKLOADS\tCPU (REQ/LIM)\tMEM (REQ/LIM)"
	if showOther {
		header += "\tOTHER"
	}
	if _, err := fmt.Fprintln(tw, header); err != nil {
		return err
	}

	for _, g := range report.Groups {
		ns := g.Namespace
		if ns == "" {
			ns = "-"
		}
		reqs, lims := groupQuantities(g)
		countStr := strconv.Itoa(g.WorkloadCount)
		if g.IncludesPerNode {
			countStr += "*"
		}
		line := fmt.Sprintf(
			"%s\t%s\t%s\t%s",
			ns,
			countStr,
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
			"TOTAL\t-\t%s\t%s",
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
		if _, err := fmt.Fprintln(w, "Note: * indicates namespace includes DaemonSet workload(s) counted as 1 pod (per-node)."); err != nil {
			return err
		}
	}
	return nil
}

func formatMarkdown(w io.Writer, report Report, opts FormatOptions) error {
	cpuFmt := func(q k8sresource.Quantity) string { return FormatCPU(q, opts.CPUUnit) }
	memFmt := func(q k8sresource.Quantity) string { return FormatMemory(q, opts.MemoryUnit) }

	if opts.GroupBy == "namespace" {
		showOther := false
		for _, g := range report.Groups {
			reqs, lims := groupQuantities(g)
			if hasOtherResources(reqs, lims) {
				showOther = true
				break
			}
		}
		if !showOther && report.GrandTotal != nil {
			reqs, lims := grandTotalQuantities(report.GrandTotal)
			showOther = hasOtherResources(reqs, lims)
		}

		header := "| NAMESPACE | WORKLOADS | CPU (REQ/LIM) | MEM (REQ/LIM) |"
		align := "| --- | ---: | --- | --- |"
		if showOther {
			header += " OTHER |"
			align += " --- |"
		}
		if _, err := fmt.Fprintf(w, "%s\n%s\n", header, align); err != nil {
			return err
		}
		for _, g := range report.Groups {
			ns := g.Namespace
			if ns == "" {
				ns = "-"
			}
			countStr := strconv.Itoa(g.WorkloadCount)
			if g.IncludesPerNode {
				countStr += "*"
			}
			reqs, lims := groupQuantities(g)
			row := fmt.Sprintf("| %s | %s | %s | %s |", ns, countStr, formatPair(reqs, lims, "cpu", cpuFmt), formatPair(reqs, lims, "memory", memFmt))
			if showOther {
				row += fmt.Sprintf(" %s |", formatOtherPair(reqs, lims))
			}
			if _, err := fmt.Fprintln(w, row); err != nil {
				return err
			}
		}
		if report.GrandTotal != nil {
			reqs, lims := grandTotalQuantities(report.GrandTotal)
			row := fmt.Sprintf("| **TOTAL** | - | **%s** | **%s** |", formatPair(reqs, lims, "cpu", cpuFmt), formatPair(reqs, lims, "memory", memFmt))
			if showOther {
				row += fmt.Sprintf(" **%s** |", formatOtherPair(reqs, lims))
			}
			if _, err := fmt.Fprintln(w, row); err != nil {
				return err
			}
		}
		if report.GrandTotal != nil && report.GrandTotal.IncludesPerNode {
			if _, err := fmt.Fprintln(w, "\nNote: `*` indicates namespace includes DaemonSet workload(s) counted as 1 pod (per-node)."); err != nil {
				return err
			}
		}
		return nil
	}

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

	header := "| NAMESPACE | WORKLOAD | REPLICAS | CPU (REQ/LIM) | MEM (REQ/LIM) |"
	align := "| --- | --- | ---: | --- | --- |"
	if showOther {
		header += " OTHER |"
		align += " --- |"
	}
	if _, err := fmt.Fprintf(w, "%s\n%s\n", header, align); err != nil {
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
		row := fmt.Sprintf(
			"| %s | %s/%s | %s | %s | %s |",
			ns,
			wl.Kind,
			wl.Name,
			replicas,
			formatPair(reqs, lims, "cpu", cpuFmt),
			formatPair(reqs, lims, "memory", memFmt),
		)
		if showOther {
			row += fmt.Sprintf(" %s |", formatOtherPair(reqs, lims))
		}
		if _, err := fmt.Fprintln(w, row); err != nil {
			return err
		}
	}

	if report.GrandTotal != nil {
		reqs, lims := grandTotalQuantities(report.GrandTotal)
		row := fmt.Sprintf(
			"| - | **TOTAL** | - | **%s** | **%s** |",
			formatPair(reqs, lims, "cpu", cpuFmt),
			formatPair(reqs, lims, "memory", memFmt),
		)
		if showOther {
			row += fmt.Sprintf(" **%s** |", formatOtherPair(reqs, lims))
		}
		if _, err := fmt.Fprintln(w, row); err != nil {
			return err
		}
	}

	if report.GrandTotal != nil && report.GrandTotal.IncludesPerNode {
		if _, err := fmt.Fprintln(w, "\nNote: TOTAL counts DaemonSet workloads as 1 pod (per-node)."); err != nil {
			return err
		}
	}
	return nil
}

func csvQtyPair(m map[string]k8sresource.Quantity, key string, isMemory bool) (raw, numeric string) {
	q, ok := m[key]
	if !ok {
		return "", ""
	}
	if isMemory {
		return q.String(), strconv.FormatInt(q.Value(), 10)
	}
	return q.String(), strconv.FormatInt(q.MilliValue(), 10)
}

func csvOther(m map[string]k8sresource.Quantity) string {
	var keys []string
	for k := range m {
		if k != "cpu" && k != "memory" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		q := m[k]
		parts[i] = k + "=" + q.String()
	}
	return strings.Join(parts, ";")
}

func formatCSV(w io.Writer, report Report, opts FormatOptions) error {
	cw := csv.NewWriter(w)

	if opts.GroupBy == "namespace" {
		if err := cw.Write([]string{
			"namespace", "workloads", "includes_per_node",
			"cpu_request", "cpu_request_milli", "cpu_limit", "cpu_limit_milli",
			"memory_request", "memory_request_bytes", "memory_limit", "memory_limit_bytes",
			"other_requests", "other_limits",
		}); err != nil {
			return err
		}
		for _, g := range report.Groups {
			reqs, lims := groupQuantities(g)
			cr, crm := csvQtyPair(reqs, "cpu", false)
			cl, clm := csvQtyPair(lims, "cpu", false)
			mr, mrb := csvQtyPair(reqs, "memory", true)
			ml, mlb := csvQtyPair(lims, "memory", true)
			if err := cw.Write([]string{
				g.Namespace, strconv.Itoa(g.WorkloadCount), strconv.FormatBool(g.IncludesPerNode),
				cr, crm, cl, clm, mr, mrb, ml, mlb, csvOther(reqs), csvOther(lims),
			}); err != nil {
				return err
			}
		}
		if report.GrandTotal != nil {
			reqs, lims := grandTotalQuantities(report.GrandTotal)
			cr, crm := csvQtyPair(reqs, "cpu", false)
			cl, clm := csvQtyPair(lims, "cpu", false)
			mr, mrb := csvQtyPair(reqs, "memory", true)
			ml, mlb := csvQtyPair(lims, "memory", true)
			if err := cw.Write([]string{
				"TOTAL", "", strconv.FormatBool(report.GrandTotal.IncludesPerNode),
				cr, crm, cl, clm, mr, mrb, ml, mlb, csvOther(reqs), csvOther(lims),
			}); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()
	}

	if err := cw.Write([]string{
		"namespace", "kind", "name", "replicas", "per_node",
		"cpu_request", "cpu_request_milli", "cpu_limit", "cpu_limit_milli",
		"memory_request", "memory_request_bytes", "memory_limit", "memory_limit_bytes",
		"other_requests", "other_limits",
	}); err != nil {
		return err
	}
	for _, wl := range report.Workloads {
		reqs, lims := workloadQuantities(wl, opts.PerPod)
		cr, crm := csvQtyPair(reqs, "cpu", false)
		cl, clm := csvQtyPair(lims, "cpu", false)
		mr, mrb := csvQtyPair(reqs, "memory", true)
		ml, mlb := csvQtyPair(lims, "memory", true)
		if err := cw.Write([]string{
			wl.Namespace, wl.Kind, wl.Name, strconv.FormatInt(wl.Replicas, 10), strconv.FormatBool(wl.PerNode),
			cr, crm, cl, clm, mr, mrb, ml, mlb, csvOther(reqs), csvOther(lims),
		}); err != nil {
			return err
		}
	}
	if report.GrandTotal != nil {
		reqs, lims := grandTotalQuantities(report.GrandTotal)
		cr, crm := csvQtyPair(reqs, "cpu", false)
		cl, clm := csvQtyPair(lims, "cpu", false)
		mr, mrb := csvQtyPair(reqs, "memory", true)
		ml, mlb := csvQtyPair(lims, "memory", true)
		if err := cw.Write([]string{
			"", "TOTAL", "", "", strconv.FormatBool(report.GrandTotal.IncludesPerNode),
			cr, crm, cl, clm, mr, mrb, ml, mlb, csvOther(reqs), csvOther(lims),
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
