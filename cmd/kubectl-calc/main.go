package main

import (
	"os"

	"github.com/sh05/kube-calc/internal/cli"
)

func main() {
	if err := cli.NewRootCommandWithUse("calc").Execute(); err != nil {
		os.Exit(1)
	}
}
