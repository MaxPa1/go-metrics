package main

import (
	"github.com/gordonklaus/ineffassign/pkg/ineffassign"
	"github.com/kisielk/errcheck/errcheck"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/multichecker"
	"golang.org/x/tools/go/analysis/passes/errorsas"
	"golang.org/x/tools/go/analysis/passes/lostcancel"
	"golang.org/x/tools/go/analysis/passes/printf"
	"honnef.co/go/tools/simple/s1002"
	"honnef.co/go/tools/staticcheck"
)

func main() {
	checks := []*analysis.Analyzer{
		errorsas.Analyzer,
		lostcancel.Analyzer,
		printf.Analyzer,
		s1002.Analyzer,
		ineffassign.Analyzer,
		errcheck.Analyzer,
		noExitAnalyzer,
	}
	for _, check := range staticcheck.Analyzers {
		checks = append(checks, check.Analyzer)
	}
	multichecker.Main(checks...)
}
