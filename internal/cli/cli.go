// Package cli handles arguments and presentation only.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/platform"
	"github.com/whynpc9/CtxFerry/internal/provider"
)

type envelope struct {
	SchemaVersion int        `json:"schemaVersion"`
	OK            bool       `json:"ok"`
	Data          any        `json:"data"`
	Error         *app.Error `json:"error"`
}

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return RunWithProviders(ctx, args, stdout, stderr, platform.ProviderServices())
}

// Services are the device-local seams behind the CLI.
type Services struct {
	Providers provider.Services
	// Confirm answers an interactive confirm-each-run prompt. Nil prompts on
	// the terminal when stdin and stderr are terminals, and otherwise leaves
	// approval to a trust grant.
	Confirm func(app.ExecConfirmation) bool
	// Replace runs a shim's real program in place of this process (execve on
	// Unix). Nil runs it as a child and waits.
	Replace func(program string, argv, env []string) error
	// Arg0 is the name a shim was started under, which locates its data
	// root when it is a Unix symlink.
	Arg0 string
	// ApprovalWait replaces how long exec waits for a person while trust
	// watch runs. Zero means a minute.
	ApprovalWait time.Duration
	// parseOnly checks arguments and flags without running the command.
	parseOnly bool
}

// approvalWait stays below the two minutes after which common agent shells
// give up on a command.
func (s Services) approvalWait() time.Duration {
	if s.ApprovalWait != 0 {
		return s.ApprovalWait
	}
	return time.Minute
}

// Validate checks args against the CLI grammar, including flag names, argument
// counts and usage rules, without touching a data directory. Front ends that
// print commands for people to copy validate them with it, so a renamed flag
// fails their tests instead of a user's terminal.
func Validate(args []string) error {
	var stderr strings.Builder
	if RunWithServices(context.Background(), args, io.Discard, &stderr, Services{parseOnly: true}) != 0 {
		return errors.New(strings.TrimSpace(stderr.String()))
	}
	return nil
}

func RunWithProviders(ctx context.Context, args []string, stdout, stderr io.Writer, providers provider.Services) int {
	return RunWithServices(ctx, args, stdout, stderr, Services{Providers: providers})
}

// invoker runs one command body against the App for the selected data root.
type invoker = func(func(app.App) (any, error)) func(*cobra.Command, []string) error

func RunWithServices(ctx context.Context, args []string, stdout, stderr io.Writer, services Services) int {
	jsonOutput := false
	dataDir := ""
	projectSelector := ""
	var result any
	ran := false
	root := &cobra.Command{Use: "ctxferry", Short: "Local-first development context", SilenceUsage: true, SilenceErrors: true}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetArgs(args)
	root.PersistentFlags().StringVar(&projectSelector, "project", "", "Explicit Project UUID or slug")
	root.PersistentFlags().BoolVar(&jsonOutput, "json", false, "Machine-readable output: a JSON envelope, or a JSONL stream for exec and trust watch")
	root.PersistentFlags().StringVar(&dataDir, "data-dir", "", "Application data root (defaults to CTXFERRY_DATA_DIR)")
	_ = root.PersistentFlags().MarkHidden("data-dir")
	invoke := func(fn func(app.App) (any, error)) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, _ []string) error {
			ran = true
			if cmd.Flags().Changed("project") && projectSelector == "" {
				return app.Fail("usage", "project must not be empty")
			}
			if services.parseOnly {
				return nil
			}
			dir, e := platform.DataDir(dataDir, cmd.Flags().Changed("data-dir"))
			if e != nil {
				if cmd.Name() != "doctor" || cmd.Flags().Changed("data-dir") {
					return app.Fail("usage", e.Error())
				}
				dir = "" // Doctor can still report checks unrelated to the catalog.
			}
			a := app.App{DataDir: dir, Providers: services.Providers, ApprovalWait: services.approvalWait()}
			if os.Getenv("CTXFERRY_AUTO_SYNC") != "off" {
				a.OnSharedChange = func() { a.KickAutoSync(ctx, func() error { return startDetachedSync(dir) }) }
			}
			result, e = fn(a)
			return e
		}
	}
	initCmd := &cobra.Command{Use: "init", Short: "Initialize a local workspace without login", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) { return a.Init(ctx) })}
	secrets, providerCommands := secretCommands(ctx, invoke, &projectSelector)
	var execExit int
	execRan := false
	streaming := false // The command writes its own JSON lines.
	onExit := func(code int) { execExit, execRan = code, true }
	execute := execCommand(ctx, invoke, &projectSelector, &jsonOutput, services.Confirm, onExit)
	root.AddCommand(initCmd, projectCommand(ctx, invoke, &projectSelector), doctorCommand(ctx, invoke, &projectSelector), secrets, providerCommands,
		execute, trustCommand(ctx, invoke, &projectSelector, &jsonOutput, func() { streaming = true }), mcpCommand(ctx, invoke, func() { streaming = true }), deviceCommand(ctx, invoke), envCommand(ctx, invoke, &projectSelector), hookCommand(ctx, invoke), shimCommand(ctx, invoke),
		contextCommand(ctx, invoke, &projectSelector), resourceCommand(ctx, invoke, &projectSelector), artifactCommand(ctx, invoke, &projectSelector),
		runCommand(ctx, invoke, &projectSelector), syncCommand(ctx, invoke), joinCommand(ctx, invoke), workspaceCommand(ctx, invoke))

	// Detect --json before parsing so usage errors also obey the JSON contract.
	requestedJSON := detectRequestedJSON(args)
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		ran = true
		help := cmd.UsageString()
		if cmd.Long != "" {
			help = cmd.Long + "\n\n" + help
		}
		result = map[string]any{"help": help}
	})
	root.RunE = func(cmd *cobra.Command, _ []string) error {
		ran = true
		result = map[string]any{"help": cmd.UsageString()}
		return nil
	}
	root.AddCommand(skillCommand(ctx, invoke), pluginCommand(ctx, invoke, &projectSelector))
	rejectUnknownSubcommands(root, root.RunE)
	root.SetContext(ctx)
	command, err := root.ExecuteC()
	if execRan {
		return execExit
	}
	asJSON := requestedJSON || jsonOutput
	if err == nil {
		result, err = budgetContext(result, asJSON)
	}
	code := 0
	var failure *app.Error
	if err != nil {
		failure = app.Classify(err)
		if failure.Code == "store-error" && !ran {
			failure = &app.Error{Code: "usage", Message: err.Error()}
		}
		code = 1
		if failure.Code == "usage" {
			code = 2
		}
		if command == execute {
			f := *failure
			f.Origin = "control-plane"
			failure = &f
			if asJSON {
				truncated := false
				var executionError *streamFailure
				if errors.As(err, &executionError) {
					truncated = executionError.truncated
				}
				if len(f.Message) > 1024 {
					f.Message = app.CompactText(f.Message)
				}
				event := execEvent{Type: "result", Origin: f.Origin, Truncated: &truncated, Error: &f}
				if wire, _ := json.Marshal(event); len(wire)+1 > execEventLimit {
					f.Details = nil
				}
				stream := execStream{out: stdout}
				stream.emit(event)
				return code
			}
			fmt.Fprintf(stderr, "%s (%s): %s\n", failure.Code, failure.Origin, failure.Message)
			if paths, ok := failure.Details.([]string); ok {
				for _, path := range paths {
					fmt.Fprintln(stderr, path)
				}
			}
		} else {
			fmt.Fprintln(stderr, failure.Message)
		}
	}
	if streaming {
		if failure != nil {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"type": "error", "error": failure})
		}
	} else if asJSON {
		if err != nil {
			result = nil
		}
		b, e := json.Marshal(envelope{1, err == nil, result, failure})
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		if _, e = fmt.Fprintln(stdout, string(b)); e != nil {
			return 1
		}
	} else if err == nil {
		if e := render(stdout, result); e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
	}
	return code
}

func render(w io.Writer, result any) error {
	if done, err := renderArtifactResult(w, result); done {
		return err
	}
	var err error
	switch r := result.(type) {
	case app.SkillPackage:
		_, err = fmt.Fprintf(w, "%s (%s)\nSource: %s\nLicense: %s\n", r.Name, r.Digest, r.SourceURL, r.License)
	case app.AgentEntryPlan:
		return renderAgentEntry(w, r)
	case app.SkillPlan:
		return renderSkillPlan(w, r)
	case app.SkillChangePlan:
		return renderSkillChange(w, r)
	case app.SkillGroup:
		_, err = fmt.Fprintf(w, "%s: %s\n", r.Name, strings.Join(r.Skills, ", "))
	case app.SkillGroupPlan:
		if _, err := fmt.Fprintf(w, "%s (%d Skills)\n", r.Group.Name, len(r.Plans)); err != nil {
			return err
		}
		for _, plan := range r.Plans {
			if err := renderSkillPlan(w, plan); err != nil {
				return err
			}
		}
	case app.PluginPlan, app.PluginList, app.PluginDetail, app.PluginReceipt, app.PluginRemoval, app.PluginShare, app.PluginGuideText:
		return renderPlugin(w, r)
	case app.DoctorReport:
		return renderDoctor(w, r)
	case app.InitResult:
		_, err = fmt.Fprintf(w, "Workspace %s\nDevice %s (%s/%s)\n", r.Workspace.ID, r.Device.ID, r.Device.OS, r.Device.Arch)
	case app.BindResult:
		return renderBind(w, r)
	case app.ListResult:
		return renderProjectList(w, r)
	case app.InspectResult:
		return renderInspect(w, r)
	case app.Project:
		var p textPage
		renderProject(&p, r)
		return p.flush(w)
	case app.ConflictDetail:
		return renderJSON(w, r)
	case platform.SyncService:
		_, err = fmt.Fprintln(w, r.Message)
	case app.PendingTrust, app.SyncResult, app.WorkspaceBackupResult, app.WorkspaceRestoreResult:
		return renderJSON(w, r)
	case app.ContextResult:
		return renderContext(w, r)
	case app.ContextReceipt:
		return renderContextReceipt(w, r)
	case app.ResourceReceipt:
		var p textPage
		renderResource(&p, r.Resource, nil)
		return p.flush(w)
	case app.ResourceList:
		return renderResourceList(w, r)
	case app.ResourceDetail:
		return renderResourceDetail(w, r)
	case app.SecretList:
		return renderSecretList(w, r)
	case app.SecretStatusReport:
		return renderSecretStatus(w, r)
	case app.SecretBindResult:
		return renderSecretBind(w, r)
	case app.ProviderLoginResult:
		return renderProviderLogin(w, r)
	case app.ProviderEntry:
		return renderProviders(w, app.ProviderList{Providers: []app.ProviderEntry{r}})
	case app.ProviderList:
		return renderProviders(w, r)
	case app.ExecutionReview:
		return renderExecutionReview(w, r)
	case app.LeaseReceipt:
		return renderLease(w, r)
	case app.DenialReceipt:
		return renderDenial(w, r)
	case app.TrustLog:
		return renderTrustLog(w, r)
	case app.DeviceList:
		return renderDevices(w, r)
	case app.EnvList:
		return renderEnvList(w, r)
	case app.EnvReceipt:
		target := "env"
		if r.Variant != "" {
			target = "variant " + r.Variant
		}
		_, err = fmt.Fprintf(w, "%s %s: %s\n", r.Project.Slug, target, map[bool]string{true: "changed", false: "unchanged"}[r.Changed])
	case app.ContextInjection:
		var p textPage
		p.WriteString(r.Markdown)
		return p.flush(w)
	case hookOutput:
		_, err = io.WriteString(w, string(r))
	case app.HookPlan:
		return renderHookPlan(w, r)
	case app.AutoExecReceipt:
		return renderAutoExec(w, r)
	case app.ShimStatus:
		return renderShimStatus(w, r)
	case app.EnvImportReceipt, app.ContextImportReceipt:
		return renderJSON(w, r)
	case map[string]any:
		if help, ok := r["help"]; ok {
			_, err = fmt.Fprint(w, help)
		} else if p, ok := r["project"].(app.Project); ok {
			_, err = fmt.Fprintf(w, "%s (%s) subscribed: %v\n", p.Slug, p.ID, r["subscribed"])
		}
	}
	return err
}

func renderJSON(w io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(b))
	return err
}

// detectRequestedJSON reports whether ctxferry itself (not a child program
// passed to exec) was given --json.
func detectRequestedJSON(args []string) bool {
	inExec, seenCmd := false, false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return false
		}
		if arg == "--json" || arg == "--json=true" {
			return true
		}
		if arg == "--project" || arg == "--data-dir" {
			i++
			continue
		}
		if inExec {
			if arg == "--variant" || arg == "--use" {
				i++
				continue
			}
			if !strings.HasPrefix(arg, "-") {
				return false
			}
			continue
		}
		if !seenCmd && !strings.HasPrefix(arg, "-") {
			seenCmd = true
			if arg == "exec" {
				inExec = true
			}
		}
	}
	return false
}

// Cobra treats an unknown word under a nested group as an argument and shows
// help successfully. Make every group print help when bare and reject stray
// words as usage errors, as the root already does.
func rejectUnknownSubcommands(cmd *cobra.Command, help func(*cobra.Command, []string) error) {
	for _, child := range cmd.Commands() {
		if !child.HasSubCommands() {
			continue
		}
		if child.Args == nil {
			child.Args = func(c *cobra.Command, args []string) error {
				if len(args) > 0 {
					return app.Fail("usage", fmt.Sprintf("unknown command %q for %q", args[0], c.CommandPath()))
				}
				return nil
			}
		}
		if !child.Runnable() {
			child.RunE = help
		}
		rejectUnknownSubcommands(child, help)
	}
}
