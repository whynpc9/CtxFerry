package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/platform"
)

const envAutoHelp = `Choose the commands a CtxFerry shim runs with the Project's env (ADR 0004).

A rule is a program name and the leading arguments that must follow it:
"dotnet test" matches dotnet test --filter X but not dotnet build, and "dotnet"
alone matches every dotnet call. With shims enabled (ctxferry shim enable),
a matching command typed without ctxferry exec gets the Project's env, its
variant for the current branch and its secrets, with output redacted. Other
commands run unchanged.

Rules sync with the Project and are part of what trust reviews: after a
change, secret delivery needs ctxferry trust enable again on each device.
Put -- before a rule whose words start with "-".

Examples:
  ctxferry env auto add dotnet test
  ctxferry env auto add -- go test -run
  ctxferry env auto remove dotnet test`

const shimHelp = `Run the Project's auto-exec rules without typing ctxferry exec (ADR 0004).

enable creates a shim directory holding one shim for each program an
auto-exec rule names (ctxferry env auto add) and prints the PATH line that
puts it first. --profile writes that line to a shell profile between
ctxferry:shims markers; --dry-run shows the change without making it.
disable removes the directory and, with --profile, the managed block.

A shim runs the real program found on PATH after the shim directory. When a
rule of the Project bound at the working directory matches, it runs like
ctxferry exec, in the same directory and with your environment minus
credential variables; otherwise, and inside ctxferry exec, the program runs
unchanged. Agents need no hook: their shells inherit PATH.`

func envAutoCommand(ctx context.Context, invoke invoker, selector *string) *cobra.Command {
	group := &cobra.Command{Use: "auto", Short: "Choose commands that shims run with the Project's env", Long: envAutoHelp}
	for _, remove := range []bool{false, true} {
		use, short := "add <program> [args...]", "Add an auto-exec rule"
		if remove {
			use, short = "remove <program> [args...]", "Remove an auto-exec rule"
		}
		cmd := &cobra.Command{Use: use, Short: short, Long: envAutoHelp, Args: cobra.MinimumNArgs(1)}
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			return withCWD(invoke, func(a app.App, cwd string) (any, error) {
				return a.ChangeAutoExec(ctx, *selector, cwd, args, remove)
			})(cmd, args)
		}
		group.AddCommand(cmd)
	}
	return group
}

func shimCommand(ctx context.Context, invoke invoker) *cobra.Command {
	group := &cobra.Command{Use: "shim", Short: "Let auto-exec rules work without typing ctxferry exec", Long: shimHelp}
	for _, enable := range []bool{true, false} {
		var profile string
		var dryRun bool
		use, short := "enable", "Create the shims and show (or write) the PATH line"
		if !enable {
			use, short = "disable", "Remove the shims (and the PATH line from --profile)"
		}
		cmd := &cobra.Command{Use: use, Short: short, Long: shimHelp, Args: cobra.NoArgs}
		cmd.Flags().StringVar(&profile, "profile", "", "Shell profile to write the PATH line to, such as ~/.zshrc")
		cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show the change without making it")
		cmd.RunE = invoke(func(a app.App) (any, error) { return a.SetShims(ctx, enable, profile, dryRun) })
		group.AddCommand(cmd)
	}
	status := &cobra.Command{Use: "status", Short: "Show the shim directory, PATH and the rules each shim serves", Args: cobra.NoArgs}
	status.RunE = invoke(func(a app.App) (any, error) { return a.ShimStatus(ctx) })
	group.AddCommand(status)
	return group
}

// shimDataDir is the data root whose shim directory holds this shim, so a
// shim installed with --data-dir reads that root's catalog without
// CTXFERRY_DATA_DIR. A shim is a Windows copy (the executable itself) or a
// Unix symlink (found from argv[0], or on PATH as the shell found it). Any
// other start falls back to the usual data root.
func shimDataDir(arg0, name string) string {
	self, err := os.Executable()
	if err == nil {
		selfInfo, statErr := os.Stat(self)
		candidates := []string{self}
		if strings.ContainsRune(arg0, os.PathSeparator) || strings.ContainsRune(arg0, '/') {
			candidates = append(candidates, arg0)
		} else if found, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, found)
		}
		for _, c := range candidates {
			c, err := filepath.Abs(c)
			if err != nil || filepath.Base(filepath.Dir(c)) != "shims" {
				continue
			}
			if info, err := os.Stat(c); err == nil && statErr == nil && os.SameFile(info, selfInfo) {
				return filepath.Dir(filepath.Dir(c))
			}
		}
	}
	dir, err := platform.DataDir("", false)
	if err != nil {
		return "" // Without a data directory nothing can match.
	}
	return dir
}

// RunShim runs this binary as the shim for name (ADR 0004): the real
// program, with the Project's env when an auto-exec rule matches. A
// failure after a match is reported and never falls back to running the
// program without its env.
func RunShim(ctx context.Context, name string, args []string, stdin io.Reader, stdout, stderr io.Writer, services Services) int {
	fail := func(err error) int {
		f := app.Classify(err)
		fmt.Fprintf(stderr, "ctxferry: %s: %s\n", f.Code, f.Message)
		if f.Code == "program-not-found" {
			return 127
		}
		return 1
	}
	a := app.App{DataDir: shimDataDir(services.Arg0, name), Providers: services.Providers, ApprovalWait: services.approvalWait()}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	decision, err := a.PrepareShim(ctx, app.ShimRequest{Name: name, Args: args, CWD: cwd, Nested: os.Getenv(app.ExecMarker) != ""})
	if err != nil {
		return fail(err)
	}
	if !decision.Deliver {
		if services.Replace != nil {
			// Only returns on failure.
			return fail(app.Fail("launch-failed", services.Replace(decision.Program, append([]string{name}, args...), os.Environ()).Error()))
		}
		cmd := exec.CommandContext(ctx, decision.Program, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
		err := cmd.Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if code := exit.ExitCode(); code >= 0 {
				return code
			}
			return 1
		}
		if err != nil {
			return fail(app.Fail("launch-failed", err.Error()))
		}
		return 0
	}
	confirm := services.Confirm
	if confirm == nil && app.AgentSession() == "" && stdin == os.Stdin && stderr == os.Stderr && terminals(os.Stdin, os.Stderr) {
		confirm = terminalConfirm(stderr)
		a.OnApprovalWait = waitNotice(stderr)
	}
	code, err := a.Execute(ctx, decision.Plan, confirm, stdin, stdout, stderr, func() {})
	if err != nil {
		return fail(err)
	}
	return code
}

func terminals(files ...*os.File) bool {
	for _, f := range files {
		info, err := f.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return false
		}
	}
	return true
}

func renderAutoExec(w io.Writer, r app.AutoExecReceipt) error {
	var p textPage
	state := "unchanged"
	if r.Changed {
		state = "changed"
	}
	p.line("%s auto-exec %q: %s", r.Project.Slug, r.Rule, state)
	if len(r.AutoExec) == 0 {
		p.line("No auto-exec rules.")
	} else {
		p.line("Rules: %s", strings.Join(r.AutoExec, ", "))
	}
	if r.Changed {
		p.line("If this Project delivers secrets, review the change with ctxferry trust preview, then ctxferry trust enable.")
	}
	if r.Shims != nil {
		p.line("Shims refreshed in %s", r.Shims.Dir)
	}
	if r.ShimError != nil {
		p.line("Shims not refreshed (%s): %s", r.ShimError.Code, r.ShimError.Message)
	}
	return p.flush(w)
}

func renderShimStatus(w io.Writer, s app.ShimStatus) error {
	var p textPage
	state := "disabled"
	if s.Enabled {
		state = "enabled"
	}
	if s.DryRun {
		state += " (dry run: nothing changed)"
	}
	p.line("Shims: %s", state)
	p.line("Directory: %s", s.Dir)
	if s.Profile != nil {
		p.line("Profile %s: %s", s.Profile.Path, s.Profile.Action)
	}
	rows := [][]string{}
	for _, e := range s.Shims {
		where := "not installed"
		switch {
		case e.Routed:
			where = "active"
		case e.Installed:
			where = "installed, not first on PATH"
		}
		rows = append(rows, []string{e.Program, where, strings.Join(e.Rules, "; ")})
	}
	if len(rows) == 0 {
		p.line("No auto-exec rules. Add one with ctxferry env auto add <program> [args...].")
	} else {
		p.table("Programs", rows)
	}
	if s.Enabled && !s.OnPath || s.DryRun {
		p.line("\nPut the shim directory first on PATH, for example in your shell profile:\n  %s", s.PathLine)
	}
	return p.flush(w)
}
