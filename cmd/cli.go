package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/sh05/kubectl-container-resource-aggregator/pkg/config"
	"github.com/sh05/kubectl-container-resource-aggregator/pkg/manifest"
	"github.com/sh05/kubectl-container-resource-aggregator/pkg/resource"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func main() {
	var configPath string
	flag.StringVar(&configPath, "c", "", "path to custom resource config file (shorthand)")
	flag.StringVar(&configPath, "config", "", "path to custom resource config file")
	strict := flag.Bool("strict", false, "return an error on unsupported resource kinds instead of skipping")
	flag.Parse()

	var (
		cfg *config.Config
		err error
	)
	if configPath != "" {
		cfg, err = config.LoadFile(configPath)
	} else {
		cfg, err = config.LoadDefault()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "エラー: %v\n", err)
		os.Exit(1)
	}

	if err := run(os.Stdin, os.Stdout, os.Stderr, cfg, *strict); err != nil {
		fmt.Fprintf(os.Stderr, "エラー: %v\n", err)
		os.Exit(1)
	}
}

func run(r io.Reader, stdout, stderr io.Writer, cfg *config.Config, strict bool) error {
	objs, err := manifest.Decode(r)
	if err != nil {
		return fmt.Errorf("マニフェスト解析エラー - %w", err)
	}

	extractor := manifest.NewExtractorWithConfig(cfg)
	for _, obj := range objs {
		podSpec, err := extractor.ExtractPodSpec(obj)
		if err != nil {
			if errors.Is(err, manifest.ErrUnsupportedKind) && !strict {
				fmt.Fprintf(stderr, "スキップ (%s/%s): %v\n", obj.GetKind(), obj.GetName(), err)
				continue
			}
			return fmt.Errorf("マニフェスト解析エラー (%s/%s) - %w", obj.GetKind(), obj.GetName(), err)
		}

		summary, err := resource.Aggregate(podSpec)
		if err != nil {
			return fmt.Errorf("リソース集計エラー (%s/%s) - %w", obj.GetKind(), obj.GetName(), err)
		}

		printResult(stdout, obj, summary)
	}

	return nil
}

func printResult(w io.Writer, obj *unstructured.Unstructured, s *resource.Summary) {
	fmt.Fprintf(w, "解析結果 (%s/%s):\n", obj.GetKind(), obj.GetName())
	fmt.Fprintln(w, s.Format())
}
