package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/sh05/kube-calc/internal/config"
	"github.com/sh05/kube-calc/internal/manifest"
	"github.com/sh05/kube-calc/internal/output"
	"github.com/sh05/kube-calc/internal/resource"
	"github.com/spf13/cobra"
	k8sresource "k8s.io/apimachinery/pkg/api/resource"
)

// Version is set at build time via -ldflags.
var Version = "dev"

type rootOptions struct {
	filenames                 []string
	recursive                 bool
	configPath                string
	outputFormat              string
	detail                    bool
	perPod                    bool
	cpuUnit                   string
	memoryUnit                string
	groupBy                   string
	namespace                 string
	kind                      string
	sortBy                    string
	strict                    bool
	verbose                   bool
	showTotal                 bool
	defaultRequestsFromLimits bool
	excludeOverhead           bool
}

// NewRootCommand creates the root cobra command for the standalone kube-calc CLI.
func NewRootCommand() *cobra.Command {
	return NewRootCommandWithUse("kube-calc")
}

// NewRootCommandWithUse creates the root cobra command with a custom command name (e.g., "calc" for kubectl-calc).
func NewRootCommandWithUse(use string) *cobra.Command {
	return NewRootCommandWithOptions(use, defaultIsTTY)
}

// NewRootCommandWithTTY creates the root cobra command with a custom TTY detector (useful for tests).
func NewRootCommandWithTTY(isTTY func(io.Reader) bool) *cobra.Command {
	return NewRootCommandWithOptions("kube-calc", isTTY)
}

// NewRootCommandWithOptions creates the root cobra command with a custom name and TTY detector.
func NewRootCommandWithOptions(use string, isTTY func(io.Reader) bool) *cobra.Command {
	if isTTY == nil {
		isTTY = defaultIsTTY
	}
	opts := &rootOptions{}

	cmd := &cobra.Command{
		Use:          use,
		Short:        "Parse and calculate Kubernetes workload CPU/memory requests and limits",
		Args:         cobra.NoArgs,
		Version:      Version,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd, opts, isTTY)
		},
	}

	flags := cmd.Flags()
	flags.StringSliceVarP(&opts.filenames, "filename", "f", nil, "manifest files, directories, or '-' for stdin")
	flags.BoolVarP(&opts.recursive, "recursive", "R", false, "recurse into directories specified with -f/--filename")
	flags.StringVarP(&opts.configPath, "config", "c", "", "path to custom resource config file")
	flags.StringVarP(&opts.outputFormat, "output", "o", "table", "output format: table, wide, json, yaml, markdown (md), csv")
	flags.BoolVar(&opts.detail, "detail", false, "show detailed resource breakdown (initContainers, sidecars, containers, pod-level, overhead)")
	flags.BoolVar(&opts.perPod, "per-pod", false, "display per-pod effective resources instead of replica-scaled workload totals in table output")
	flags.StringVar(&opts.cpuUnit, "cpu-unit", "raw", "CPU unit for table output: raw, auto, milli, core")
	flags.StringVar(&opts.memoryUnit, "memory-unit", "raw", "memory unit for table output: raw, auto, Mi, Gi, bytes")
	flags.StringVar(&opts.groupBy, "group-by", "", "group aggregated results by: namespace")
	flags.StringVarP(&opts.namespace, "namespace", "n", "", "filter workloads by metadata.namespace")
	flags.StringVar(&opts.kind, "kind", "", "filter workloads by resource Kind (case-insensitive)")
	flags.StringVar(&opts.sortBy, "sort-by", "", "sort workloads by: name, cpu-requests, memory-requests, cpu-limits, memory-limits")
	flags.BoolVar(&opts.strict, "strict", false, "return an error on unsupported resource kinds instead of skipping")
	flags.BoolVarP(&opts.verbose, "verbose", "v", false, "print per-object skip reasons to stderr")
	flags.BoolVar(&opts.showTotal, "total", false, "include grand total across all aggregated workloads")
	flags.BoolVar(&opts.defaultRequestsFromLimits, "default-requests-from-limits", false, "default missing container requests to limits")
	flags.BoolVar(&opts.excludeOverhead, "exclude-overhead", false, "exclude pod spec.overhead from effective resources")

	return cmd
}

func defaultIsTTY(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func validateSortBy(sortBy string) error {
	switch sortBy {
	case "", "name", "cpu-requests", "memory-requests", "cpu-limits", "memory-limits":
		return nil
	default:
		return fmt.Errorf("unsupported --sort-by value %q: must be one of name, cpu-requests, memory-requests, cpu-limits, memory-limits", sortBy)
	}
}

func sortWorkloads(workloads []output.WorkloadReport, sortBy string) {
	if sortBy == "" {
		return
	}

	compareName := func(a, b output.WorkloadReport) int {
		if a.Namespace != b.Namespace {
			return strings.Compare(a.Namespace, b.Namespace)
		}
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		return strings.Compare(a.Name, b.Name)
	}

	quantityFor := func(wl output.WorkloadReport, key string, isLimit bool) k8sresource.Quantity {
		m := wl.Scaled.Requests
		if isLimit {
			m = wl.Scaled.Limits
		}
		q, ok := m[key]
		if !ok {
			return k8sresource.Quantity{}
		}
		return q
	}

	sort.SliceStable(workloads, func(i, j int) bool {
		a, b := workloads[i], workloads[j]
		var cmp int
		switch sortBy {
		case "name":
			return compareName(a, b) < 0
		case "cpu-requests":
			qa, qb := quantityFor(a, "cpu", false), quantityFor(b, "cpu", false)
			cmp = qb.Cmp(qa)
		case "memory-requests":
			qa, qb := quantityFor(a, "memory", false), quantityFor(b, "memory", false)
			cmp = qb.Cmp(qa)
		case "cpu-limits":
			qa, qb := quantityFor(a, "cpu", true), quantityFor(b, "cpu", true)
			cmp = qb.Cmp(qa)
		case "memory-limits":
			qa, qb := quantityFor(a, "memory", true), quantityFor(b, "memory", true)
			cmp = qb.Cmp(qa)
		}
		if cmp != 0 {
			return cmp < 0
		}
		return compareName(a, b) < 0
	})
}

func validateGroupBy(groupBy string) error {
	switch groupBy {
	case "", "namespace":
		return nil
	default:
		return fmt.Errorf("unsupported --group-by value %q: must be one of namespace", groupBy)
	}
}

func groupByNamespace(workloads []output.WorkloadReport, sortBy string) []output.NamespaceReport {
	type acc struct {
		count           int
		includesPerNode bool
		totals          []resource.ResourceTotals
	}
	byNS := make(map[string]*acc)
	for _, wl := range workloads {
		entry, ok := byNS[wl.Namespace]
		if !ok {
			entry = &acc{}
			byNS[wl.Namespace] = entry
		}
		entry.count++
		if wl.PerNode {
			entry.includesPerNode = true
		}
		entry.totals = append(entry.totals, wl.Scaled)
	}

	groups := make([]output.NamespaceReport, 0, len(byNS))
	for ns, entry := range byNS {
		summed := resource.SumTotals(entry.totals...)
		groups = append(groups, output.NamespaceReport{
			Namespace:       ns,
			WorkloadCount:   entry.count,
			IncludesPerNode: entry.includesPerNode,
			Requests:        output.QuantitiesToMap(summed.Requests),
			Limits:          output.QuantitiesToMap(summed.Limits),
			Totals:          summed,
		})
	}

	qtyFor := func(g output.NamespaceReport, key string, isLimit bool) k8sresource.Quantity {
		m := g.Totals.Requests
		if isLimit {
			m = g.Totals.Limits
		}
		q, ok := m[key]
		if !ok {
			return k8sresource.Quantity{}
		}
		return q
	}

	sort.SliceStable(groups, func(i, j int) bool {
		a, b := groups[i], groups[j]
		var cmp int
		switch sortBy {
		case "cpu-requests":
			qa, qb := qtyFor(a, "cpu", false), qtyFor(b, "cpu", false)
			cmp = qb.Cmp(qa)
		case "memory-requests":
			qa, qb := qtyFor(a, "memory", false), qtyFor(b, "memory", false)
			cmp = qb.Cmp(qa)
		case "cpu-limits":
			qa, qb := qtyFor(a, "cpu", true), qtyFor(b, "cpu", true)
			cmp = qb.Cmp(qa)
		case "memory-limits":
			qa, qb := qtyFor(a, "memory", true), qtyFor(b, "memory", true)
			cmp = qb.Cmp(qa)
		}
		if cmp != 0 {
			return cmp < 0
		}
		return a.Namespace < b.Namespace
	})

	return groups
}

func run(cmd *cobra.Command, opts *rootOptions, isTTY func(io.Reader) bool) error {
	if err := validateSortBy(opts.sortBy); err != nil {
		return err
	}
	if err := validateGroupBy(opts.groupBy); err != nil {
		return err
	}
	if err := output.ValidateCPUUnit(opts.cpuUnit); err != nil {
		return err
	}
	if err := output.ValidateMemoryUnit(opts.memoryUnit); err != nil {
		return err
	}
	if len(opts.filenames) == 0 && isTTY(cmd.InOrStdin()) {
		return errors.New("no input provided: pipe manifests to stdin or specify -f/--filename")
	}

	var (
		cfg *config.Config
		err error
	)
	if opts.configPath != "" {
		cfg, err = config.LoadFile(opts.configPath)
	} else {
		cfg, err = config.LoadDefault()
	}
	if err != nil {
		return err
	}

	objs, skipped, err := LoadManifestFilesWithStats(opts.filenames, opts.recursive, cmd.InOrStdin(), opts.strict, opts.verbose, cmd.ErrOrStderr())
	if err != nil {
		return err
	}

	extractor := manifest.NewExtractorWithConfig(cfg)
	resOpts := resource.Options{
		ApplyLimitsAsDefaultRequests: opts.defaultRequestsFromLimits,
		ExcludeOverhead:              opts.excludeOverhead,
	}

	report := output.Report{
		Workloads: []output.WorkloadReport{},
	}
	var (
		allTotals       []resource.ResourceTotals
		includesPerNode bool
	)

	for _, obj := range objs {
		if opts.namespace != "" && obj.GetNamespace() != opts.namespace {
			continue
		}
		if opts.kind != "" && !strings.EqualFold(obj.GetKind(), opts.kind) {
			continue
		}

		podSpec, err := extractor.ExtractPodSpec(obj)
		if err != nil {
			if errors.Is(err, manifest.ErrUnsupportedKind) && !opts.strict {
				skipped++
				if opts.verbose {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Skipping %s/%s: %v\n", obj.GetKind(), obj.GetName(), err)
				}
				continue
			}
			return fmt.Errorf("failed to extract PodSpec for %s/%s: %w", obj.GetKind(), obj.GetName(), err)
		}

		rep, err := extractor.ExtractReplicas(obj)
		if err != nil {
			return fmt.Errorf("failed to extract replicas for %s/%s: %w", obj.GetKind(), obj.GetName(), err)
		}

		summary, err := resource.AggregateWithOptions(podSpec, resOpts)
		if err != nil {
			return fmt.Errorf("failed to aggregate resources for %s/%s: %w", obj.GetKind(), obj.GetName(), err)
		}

		scaled := summary.ScaleEffective(rep.Count)
		allTotals = append(allTotals, scaled)
		if rep.PerNode {
			includesPerNode = true
		}

		var breakdown *output.BreakdownReport
		if opts.detail {
			breakdown = output.BuildBreakdown(summary)
		}

		report.Workloads = append(report.Workloads, output.WorkloadReport{
			APIVersion:       obj.GetAPIVersion(),
			Kind:             obj.GetKind(),
			Namespace:        obj.GetNamespace(),
			Name:             obj.GetName(),
			Replicas:         rep.Count,
			PerNode:          rep.PerNode,
			PodRequests:      output.QuantitiesToMap(summary.EffectiveRequests),
			PodLimits:        output.QuantitiesToMap(summary.EffectiveLimits),
			WorkloadRequests: output.QuantitiesToMap(scaled.Requests),
			WorkloadLimits:   output.QuantitiesToMap(scaled.Limits),
			Breakdown:        breakdown,
			Summary:          summary,
			Scaled:           scaled,
		})
	}

	sortWorkloads(report.Workloads, opts.sortBy)

	if opts.groupBy == "namespace" {
		report.Groups = groupByNamespace(report.Workloads, opts.sortBy)
	}

	if opts.showTotal {
		grand := resource.SumTotals(allTotals...)
		report.GrandTotal = &output.TotalsReport{
			Requests:        output.QuantitiesToMap(grand.Requests),
			Limits:          output.QuantitiesToMap(grand.Limits),
			IncludesPerNode: includesPerNode,
			Totals:          grand,
		}
	}

	if err := output.FormatReportWithOptions(cmd.OutOrStdout(), report, output.FormatOptions{
		Format:     opts.outputFormat,
		Detail:     opts.detail,
		PerPod:     opts.perPod,
		CPUUnit:    opts.cpuUnit,
		MemoryUnit: opts.memoryUnit,
		GroupBy:    opts.groupBy,
	}); err != nil {
		return err
	}

	if !opts.strict && !opts.verbose && skipped > 0 {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Skipped %d non-workload document(s) (use -v/--verbose for details)\n", skipped)
	}
	return nil
}
