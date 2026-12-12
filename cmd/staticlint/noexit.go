package main

import (
	"go/ast"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

var noExitAnalyzer = &analysis.Analyzer{
	Name: "noexit",
	Doc:  "запрещает прямой вызов os.Exit в функции main пакета main",
	Run:  runNoExit,
}

func runNoExit(pass *analysis.Pass) (any, error) {
	if pass.Pkg.Name() != "main" || isGeneratedTestMain(pass) {
		return nil, nil
	}

	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if fn.Name.Name == "main" && fn.Recv == nil {
				checkMainBody(pass, fn.Body)
			}
		}
	}
	return nil, nil
}

func isGeneratedTestMain(pass *analysis.Pass) bool {
	if !strings.HasSuffix(pass.Pkg.Path(), ".test") {
		return false
	}
	return len(pass.Files) == 1 && ast.IsGenerated(pass.Files[0])
}

func checkMainBody(pass *analysis.Pass, body *ast.BlockStmt) {
	ast.Inspect(body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			target := typeutil.StaticCallee(pass.TypesInfo, n)
			if target != nil && target.FullName() == "os.Exit" {
				pass.ReportRangef(n, "прямой вызов os.Exit в main запрещён")
			}
		}
		return true
	})
}
