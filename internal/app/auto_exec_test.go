package app

import (
	"runtime"
	"testing"
)

// Rules sync to every platform, so a rule valid on one is valid on all.
func TestAutoExecRulesKeepTheirTypedForm(t *testing.T) {
	for _, rule := range []string{"MSBuild build", "msbuild.exe", "dotnet test"} {
		if err := validateAutoExec([]string{rule}); err != nil {
			t.Fatalf("%q: %v", rule, err)
		}
	}
	for _, rule := range []string{"ctxferry", "CtxFerry.EXE exec", "ctxferry-desktop", "tools/x", ""} {
		if err := validateAutoExec([]string{rule}); err == nil {
			t.Fatalf("%q accepted", rule)
		}
	}
	if _, ok := matchAutoExec([]string{"MSBuild build"}, "/usr/bin/MSBuild", []string{"build", "x.sln"}); !ok {
		t.Fatal("exact name did not match")
	}
	_, folded := matchAutoExec([]string{"MSBuild build"}, `C:\tools\msbuild.EXE`, []string{"build"})
	if folded != (runtime.GOOS == "windows") {
		t.Fatalf("Windows folding: matched=%v on %s", folded, runtime.GOOS)
	}
}
