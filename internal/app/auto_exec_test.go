package app

import (
	"context"
	"os"
	"path/filepath"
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

// A process other than the CLI, such as the desktop, names the CLI as the
// shim target so that refreshed shims never run the desktop.
func TestRuleChangeRefreshesShimsToTheShimTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shims are copies on Windows")
	}
	ctx := context.Background()
	t.Setenv("HOME", t.TempDir())
	cli := filepath.Join(t.TempDir(), "ctxferry")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := App{DataDir: filepath.Join(t.TempDir(), "data"), ShimTarget: cli}
	if _, err := a.Init(ctx); err != nil {
		t.Fatal(err)
	}
	checkout := t.TempDir()
	if _, err := a.BindProject(ctx, checkout, "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetShims(ctx, true, "", false); err != nil {
		t.Fatal(err)
	}
	receipt, err := a.ChangeAutoExec(ctx, "", checkout, []string{"dotnet", "test"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.ShimError != nil {
		t.Fatalf("shim refresh failed: %+v", receipt.ShimError)
	}
	target, err := os.Readlink(filepath.Join(a.ShimDir(), "dotnet"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(cli)
	if err != nil {
		t.Fatal(err)
	}
	if target != want {
		t.Fatalf("shim links to %q, want the shim target %q", target, want)
	}
}

// A rule is committed before the shims refresh, so a failed refresh is a
// second outcome of the receipt, never an error that hides the saved rule.
func TestRuleChangeReportsAFailedShimRefreshSeparately(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shims are copies on Windows")
	}
	ctx := context.Background()
	t.Setenv("HOME", t.TempDir())
	cli := filepath.Join(t.TempDir(), "ctxferry")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := App{DataDir: filepath.Join(t.TempDir(), "data"), ShimTarget: cli}
	if _, err := a.Init(ctx); err != nil {
		t.Fatal(err)
	}
	checkout := t.TempDir()
	if _, err := a.BindProject(ctx, checkout, "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetShims(ctx, true, "", false); err != nil {
		t.Fatal(err)
	}
	a.ShimTarget = filepath.Join(t.TempDir(), "missing", "ctxferry")
	receipt, err := a.ChangeAutoExec(ctx, "", checkout, []string{"dotnet", "test"}, false)
	if err != nil {
		t.Fatalf("a committed rule returned an error: %v", err)
	}
	if !receipt.Changed || len(receipt.AutoExec) != 1 {
		t.Fatalf("rule not committed: %+v", receipt)
	}
	if receipt.ShimError == nil || receipt.ShimError.Code != "shim-target-missing" {
		t.Fatalf("shim error = %+v, want shim-target-missing", receipt.ShimError)
	}
}

// Invalid rules are refused before any write, with the core's reason.
func TestPlanAutoExecRefusesInvalidRules(t *testing.T) {
	full := make([]string, 32)
	for i := range full {
		full[i] = "tool" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	for name, tc := range map[string]struct {
		current, words []string
	}{
		"path":       {nil, []string{"./dotnet", "test"}},
		"nine words": {nil, []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}},
		"33rd rule":  {full, []string{"dotnet", "test"}},
	} {
		if _, _, err := PlanAutoExec(tc.current, tc.words, false); Classify(err).Code != "invalid-auto-exec" {
			t.Errorf("%s: err = %v, want invalid-auto-exec", name, err)
		}
	}
	rule, rules, err := PlanAutoExec([]string{"make check"}, []string{"dotnet", "test"}, false)
	if err != nil || rule != "dotnet test" || len(rules) != 2 || rules[0] != "dotnet test" {
		t.Fatalf("valid rule: %q %v %v", rule, rules, err)
	}
}
