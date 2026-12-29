package cmd

import (
	"errors"
	"fmt"

	"github.com/sh05/kubectl-container-resource-aggregator/pkg/config"
	"github.com/sh05/kubectl-container-resource-aggregator/pkg/manifest"
	"github.com/sh05/kubectl-container-resource-aggregator/pkg/output"
	"github.com/sh05/kubectl-container-resource-aggregator/pkg/resource"
	"github.com/spf13/cobra"
)

// Version is set at build time via -ldflags.
var Version = "dev"

type rootOptions struct {
	filenames                   []string
	recursive                   bool
	configPath                  string
	outputFormat                string
	strict                      bool
	showTotal                   bool
	defaultRequestsFromLimits   bool
	excludeOverhead             bool
}

// NewRootCommand creates the root cobra command for the kubectl plugin.
func NewRootCommand() *cobra.Command {
	opts := &rootOptions{}

	cmd := &cobra.Command{
		Use:          "container-resource-aggregator",
		Short:        "Aggregate container resource requests and limits across Kubernetes workloads",
		Args:         cobra.NoArgs,
		Version:      Version,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd, opts)
		},
	}

	flags := cmd.Flags()
	flags.StringSliceVarP(&opts.filenames, "filename", "f", nil, "manifest files, directories, or '-' for stdin")
	flags.BoolVarP(&opts.recursive, "recursive", "R", false, "recurse into directories specified with -f/--filename")
	flags.StringVarP(&opts.configPath, "config", "c", "", "path to custom resource config file")
	flags.StringVarP(&opts.outputFormat, "output", "o", "table", "output format: table, json, yaml")
	flags.BoolVar(&opts.strict, "strict", false, "return an error on unsupported resource kinds instead of skipping")
	flags.BoolVar(&opts.showTotal, "total", false, "include grand total across all aggregated workloads")
	flags.BoolVar(&opts.defaultRequestsFromLimits, "default-requests-from-limits", false, "default missing container requests to limits")
	flags.BoolVar(&opts.excludeOverhead, "exclude-overhead", false, "exclude pod spec.overhead from effective resources")

	return cmd
}

func run(cmd *cobra.Command, opts *rootOptions) error {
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

	objs, err := LoadManifestFiles(opts.filenames, opts.recursive, cmd.InOrStdin())
	if err != nil {
		return err
	}

	extractor := manifest.NewExtractorWithConfig(cfg)
	resOpts := resource.Options{
		ApplyLimitsAsDefaultRequests: opts.defaultRequestsFromLimits,
		ExcludeOverhead:              opts.excludeOverhead,
	}

	var (
		report          output.Report
		allTotals       []resource.ResourceTotals
		includesPerNode bool
	)

	for _, obj := range objs {
		podSpec, err := extractor.ExtractPodSpec(obj)
		if err != nil {
			if errors.Is(err, manifest.ErrUnsupportedKind) && !opts.strict {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Skipping %s/%s: %v\n", obj.GetKind(), obj.GetName(), err)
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

		report.Workloads = append(report.Workloads, output.WorkloadReport{
			APIVersion:    obj.GetAPIVersion(),
			Kind:          obj.GetKind(),
			Namespace:     obj.GetNamespace(),
			Name:          obj.GetName(),
			Replicas:      rep.Count,
			PerNode:       rep.PerNode,
			PodRequests:   output.QuantitiesToMap(summary.EffectiveRequests),
			PodLimits:     output.QuantitiesToMap(summary.EffectiveLimits),
			TotalRequests: output.QuantitiesToMap(scaled.Requests),
			TotalLimits:   output.QuantitiesToMap(scaled.Limits),
			Summary:       summary,
		})
	}

	if opts.showTotal {
		grand := resource.SumTotals(allTotals...)
		report.GrandTotal = &output.TotalsReport{
			Requests:        output.QuantitiesToMap(grand.Requests),
			Limits:          output.QuantitiesToMap(grand.Limits),
			IncludesPerNode: includesPerNode,
		}
	}

	return output.FormatReport(cmd.OutOrStdout(), report, opts.outputFormat)
}
