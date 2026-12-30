package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const execHelp = `Run a command in the current checkout with the Project's env.

The child receives a neutral base environment plus the Project's rendered env
templates (ctxferry env list). A variant overlays them: --variant, else the one
variant whose branch patterns match the current branch, else none. Placeholders
such as {{res.<name>.url}} and {{secret.<alias>}} resolve through Resource
endpoints, this device's overrides and provider logins.

--use k=<resource>[:<binding>] exports CTXFERRY_USE_<K>_ENDPOINT, _SCHEME,
_USER, _HOST, _PORT, _PATH, _URL, _ATTR_<KEY> and, with a binding, _SECRET for
this invocation only.

Secret delivery requires this device to trust the Project (and variant) in this repository
(ctxferry trust preview, then ctxferry trust enable). A confirm-each-run
binding also needs approval for each run: an interactive terminal prompts, and
otherwise exec fails with approval-required and a token a human grants with
ctxferry trust grant <token>. While ctxferry trust watch runs on this device,
exec first waits up to 60 seconds for an answer there. Delivered values are replaced with [REDACTED] in
the output CtxFerry forwards, but the program can still read, print or
exfiltrate them: deliver secrets only to programs you trust.

The program is an absolute path, a path relative to the working directory, or
a name on PATH; arguments are passed as an array, never through a shell. The
working directory is the current directory when it is inside the checkout,
else the Project root. With --json, exec writes a JSONL stream of start,
stdout, stderr and result events.

--run records the run (command, exit code, variant, revision, branch, dirty
state, device) and gives the child CTXFERRY_RUN_ID, so ctxferry artifact add
inside it attaches to the run. --capture-output also keeps the forwarded,
redacted output as a trace artifact. --collect <glob> (repeatable, relative to
the Project root, ** for any directories) bundles matching files into a result
artifact after the child exits, even when it fails. --artifact k=<ref> pulls a
fixture into a temporary directory and exports CTXFERRY_ARTIFACT_<K>. The
result event reports runId and the stored artifacts.`

const execUsage = "use ctxferry exec [--variant <name>] [--use <k>=<resource>[:<binding>]]... [--run] [--collect <glob>]... [--] <program> [args...]"

func execCommand(ctx context.Context, invoke invoker, project *string, jsonOutput *bool, confirm func(app.ExecConfirmation) bool, onExit func(int)) *cobra.Command {
	var variants, uses, collect, fixtures []string
	var record, captureOutput bool
	var label string
	cmd := &cobra.Command{Use: "exec [--variant <v>] [--use <k>=<res>[:<binding>]]... [--] <program> [args...]", Short: "Run a command with the Project's env, Resources and secrets", Long: execHelp,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 || cmd.ArgsLenAtDash() > 0 {
				return app.Fail("usage", execUsage)
			}
			return nil
		}}
	cmd.Flags().SetInterspersed(false)
	cmd.Flags().StringArrayVar(&variants, "variant", nil, "Env variant for this invocation")
	cmd.Flags().StringArrayVar(&uses, "use", nil, "Export a Resource (and binding) as CTXFERRY_USE_<K>_* (repeatable)")
	cmd.Flags().BoolVar(&record, "run", false, "Record this run and attach artifacts to it")
	cmd.Flags().StringVar(&label, "label", "", "Label of the recorded run")
	cmd.Flags().BoolVar(&captureOutput, "capture-output", false, "Keep the redacted output as a trace artifact (implies --run)")
	cmd.Flags().StringArrayVar(&collect, "collect", nil, "Bundle files matching a glob as a result artifact (repeatable, implies --run)")
	cmd.Flags().StringArrayVar(&fixtures, "artifact", nil, "Pull an artifact and export CTXFERRY_ARTIFACT_<K> (repeatable)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) {
			variant, err := explicitVariant(variants)
			if err != nil {
				return nil, err
			}
			cwd, err := os.Getwd()
			if err != nil {
				return nil, err
			}
			plan, err := a.PrepareExec(ctx, app.ExecRequest{Project: *project, CWD: cwd, Variant: variant, Uses: uses, Program: args[0], Argv: args[1:]})
			if err != nil {
				return nil, err
			}
			capture := execCapture{record: record || captureOutput || len(collect) > 0, label: label, collect: collect}
			if label != "" && !capture.record {
				return nil, app.Fail("usage", "--label needs --run")
			}
			cleanup, err := capture.prepare(ctx, a, &plan, fixtures, captureOutput)
			defer cleanup()
			if err != nil {
				return nil, err
			}
			prompt := confirm
			if prompt == nil && !*jsonOutput && interactive(cmd) {
				prompt = terminalConfirm(cmd.ErrOrStderr())
				a.OnApprovalWait = waitNotice(cmd.ErrOrStderr())
			}
			code, err := runExec(ctx, a, cmd, *jsonOutput, plan, prompt, &capture)
			if err == nil {
				onExit(code)
			}
			return nil, err
		})(cmd, args)
	}
	return cmd
}

// interactive reports whether a person is at the terminal: the confirm prompt
// needs both a readable terminal and a visible one. An agent that runs its
// commands in a terminal is not a person.
func interactive(cmd *cobra.Command) bool {
	if app.AgentSession() != "" || cmd.InOrStdin() != os.Stdin || cmd.ErrOrStderr() != os.Stderr {
		return false
	}
	for _, f := range []*os.File{os.Stdin, os.Stderr} {
		info, err := f.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return false
		}
	}
	return true
}

// terminalConfirm shows the confirm-each-run request and reads one answer
// byte by byte, so no input meant for the child is consumed.
func terminalConfirm(w io.Writer) func(app.ExecConfirmation) bool {
	return func(c app.ExecConfirmation) bool {
		var p textPage
		p.line("This command uses confirm-each-run secrets:")
		renderConfirmation(&p, c)
		p.line("Deliver them to this run? [y/N] ")
		if p.flush(w) != nil {
			return false
		}
		var answer strings.Builder
		for {
			b := make([]byte, 1)
			n, err := os.Stdin.Read(b)
			if n == 0 || err != nil || b[0] == '\n' {
				break
			}
			answer.WriteByte(b[0])
		}
		reply := strings.ToLower(strings.TrimSpace(answer.String()))
		return reply == "y" || reply == "yes"
	}
}

func renderConfirmation(p *textPage, c app.ExecConfirmation) {
	p.line("  Command: %s", shellWords(c.Command))
	p.line("  Directory: %s", oneLine(c.Dir))
	p.field("  Variant", oneLine(c.Variant))
	for _, b := range c.Bindings {
		p.line("  Secret %s via %s, %s", b.Ref, oneLine(providerLabel(b.ProviderProfile)), oneLine(locatorLabel(b.Locator)))
	}
}

func runExec(ctx context.Context, a app.App, cmd *cobra.Command, jsonOutput bool, plan app.ExecPlan, confirm func(app.ExecConfirmation) bool, capture *execCapture) (int, error) {
	out, diagnostics := cmd.OutOrStdout(), cmd.ErrOrStderr()
	if !jsonOutput {
		code, err := a.Execute(ctx, plan, confirm, cmd.InOrStdin(), capture.tee(out), capture.tee(diagnostics), capture.started)
		if err == nil {
			capture.finish(ctx, a, plan, code)
			capture.report(diagnostics)
		}
		return code, err
	}
	stream := execStream{out: out}
	stream.mu.Lock()
	started := false
	variant := ""
	if plan.Variant != nil {
		variant = plan.Variant.Name
	}
	code, err := a.Execute(ctx, plan, confirm, nil, capture.tee(execOutput{&stream, "stdout"}), capture.tee(execOutput{&stream, "stderr"}), func() {
		capture.started()
		started = true
		stream.emit(execEvent{Type: "start", Project: plan.Project.Slug, Variant: variant, Dir: plan.Dir})
		stream.mu.Unlock()
	})
	if !started {
		stream.mu.Unlock()
	}
	if err != nil {
		// Include truncation from any output that preceded the control-plane failure.
		return 0, &streamFailure{err, stream.truncated}
	}
	capture.finish(ctx, a, plan, code)
	result := execEvent{Type: "result", Origin: "child", ExitCode: &code, Truncated: &stream.truncated,
		RunID: capture.runID(), Artifacts: capture.artifacts, Warnings: capture.warnings}
	stream.emit(result)
	if stream.err != nil {
		return code, app.Fail("output-failed", "could not write exec events")
	}
	return code, nil
}

type streamFailure struct {
	err       error
	truncated bool
}

func (e *streamFailure) Error() string { return e.err.Error() }
func (e *streamFailure) Unwrap() error { return e.err }

const (
	execEventLimit  = 8 * 1024
	execStreamLimit = 64 * 1024
	execOutputChunk = 1024 // Even six-byte JSON escapes fit inside one event.
)

type execEvent struct {
	Type      string         `json:"type"`
	Project   string         `json:"project,omitempty"`
	Variant   string         `json:"variant,omitempty"`
	Dir       string         `json:"dir,omitempty"`
	Data      string         `json:"data,omitempty"`
	Encoding  string         `json:"encoding,omitempty"`
	Origin    string         `json:"origin,omitempty"`
	ExitCode  *int           `json:"exitCode,omitempty"`
	Truncated *bool          `json:"truncated,omitempty"`
	Error     *app.Error     `json:"error,omitempty"`
	RunID     string         `json:"runId,omitempty"`
	Artifacts []execArtifact `json:"artifacts,omitempty"`
	Warnings  []string       `json:"warnings,omitempty"`
}

type execStream struct {
	mu        sync.Mutex
	out       io.Writer
	bytes     int
	truncated bool
	err       error
}

func (s *execStream) emit(event execEvent) {
	if s.err != nil {
		return
	}
	wire, err := json.Marshal(event)
	if err != nil {
		s.err = err
		return
	}
	wire = append(wire, '\n')
	if len(wire) > execEventLimit {
		s.err = fmt.Errorf("exec event exceeds %d bytes", execEventLimit)
		return
	}
	if event.Type == "stdout" || event.Type == "stderr" {
		if len(wire) > execStreamLimit-execEventLimit-s.bytes {
			s.truncated = true
			return
		}
	}
	s.bytes += len(wire)
	n, err := s.out.Write(wire)
	if err == nil && n != len(wire) {
		err = io.ErrShortWrite
	}
	s.err = err
}

type execOutput struct {
	stream *execStream
	kind   string
}

func (w execOutput) Write(p []byte) (int, error) {
	s := w.stream
	s.mu.Lock()
	defer s.mu.Unlock()
	for rest := p; len(rest) != 0 && !s.truncated && s.err == nil; {
		n := min(len(rest), execOutputChunk)
		if n < len(rest) {
			// Keep UTF-8 runes intact when splitting a valid chunk.
			for i := n; i > n-utf8.UTFMax; i-- {
				if utf8.RuneStart(rest[i]) {
					n = i
					break
				}
			}
		}
		chunk := rest[:n]
		event := execEvent{Type: w.kind, Data: string(chunk)}
		if !utf8.Valid(chunk) {
			event.Encoding = "base64"
			event.Data = base64.StdEncoding.EncodeToString(chunk)
		}
		s.emit(event)
		rest = rest[n:]
	}
	return len(p), nil
}

func explicitVariant(names []string) (string, error) {
	if len(names) > 1 {
		return "", app.Fail("ambiguous-variant", "choose a single explicit variant")
	}
	if len(names) == 1 {
		if names[0] == "" {
			return "", app.Fail("invalid-variant", "variant name must not be empty")
		}
		return names[0], nil
	}
	return "", nil
}
