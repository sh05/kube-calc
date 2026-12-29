package main

import (
	"os"

	"github.com/sh05/kubectl-container-resource-aggregator/pkg/cmd"
)

func main() {
	if err := cmd.NewRootCommand().Execute(); err != nil {
		os.Exit(1)
	}
}
