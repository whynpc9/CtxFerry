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

const execHelp = `Run a command in the current checkout with the Profile's environment.

The Profile is --profile, else the checkout's selected Profile, else the one
whose branch patterns match the current branch, else the Profile named default.
The child receives a neutral base environment plus config env.* values and the
Profile's rendered env templates; {{res.<name>.url}}, {{secret.<alias>}} and
similar placeholders resolve through this device's routes and provider logins.

--use k=<resource>[:<binding>] exports CTXFERRY_USE_<K>_ENDPOINT, _HOST, _PORT,
_URL, _ATTR_<KEY> and, with a binding, _SECRET for this invocation only.

Secret delivery requires this device to trust the Profile in this repository
(ctxferry trust preview, then ctxferry trust enable). A confirm-each-run
binding also needs approval for each run: an interactive terminal prompts, and
otherwise exec fails with approval-required and a token a human grants with
ctxferry trust grant <token>. Delivered values are replaced with [REDACTED] in
the output CtxFerry forwards, but the program can still read, print or
exfiltrate them: deliver secrets only to programs you trust.

The program is an absolute path, a path relative to the working directory, or
a name on PATH; arguments are passed as an array, never through a shell. The
working directory is the current directory when it is inside the checkout,
else the Project root. With --json, exec writes a JSONL stream of start,
stdout, stderr and result events.`

const execUsage = "use ctxferry exec [--profile <name>] [--use <k>=<resource>[:<binding>]]... -- <program> [args...]"

func execCommand(ctx context.Context, invoke invoker, project *string, jsonOutput *bool, confirm func(app.ExecConfirmation) bool, onExit func(int)) *cobra.Command {
	var profiles, uses []string
	cmd := &cobra.Command{Use: "exec [--profile <p>] [--use <k>=<res>[:<binding>]]... -- <program> [args...]", Short: "Run a command with the Profile's env, routes and secrets", Long: execHelp,
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.ArgsLenAtDash() != 0 || len(args) == 0 {
				return app.Fail("usage", execUsage)
			}
			return nil
		}}
	cmd.Flags().StringArrayVar(&profiles, "profile", nil, "Explicit Profile for this invocation")
	cmd.Flags().StringArrayVar(&uses, "use", nil, "Export a Resource (and binding) as CTXFERRY_USE_<K>_* (repeatable)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) {
			profile, err := explicitProfile(profiles)
			if err != nil {
				return nil, err
			}
			cwd, err := os.Getwd()
			if err != nil {
				return nil, err
			}
			plan, err := a.PrepareExec(ctx, app.ExecRequest{Project: *project, CWD: cwd, Profile: profile, Uses: uses, Program: args[0], Argv: args[1:]})
			if err != nil {
				return nil, err
			}
			prompt := confirm
			if prompt == nil && !*jsonOutput && interactive(cmd) {
				prompt = terminalConfirm(cmd.ErrOrStderr())
			}
			code, err := runExec(ctx, a, cmd, *jsonOutput, plan, prompt)
			if err == nil {
				onExit(code)
			}
			return nil, err
		})(cmd, args)
	}
	return cmd
}

// interactive reports whether a person is at the terminal: the confirm prompt
// needs both a readable terminal and a visible one.
func interactive(cmd *cobra.Command) bool {
	if cmd.InOrStdin() != os.Stdin || cmd.ErrOrStderr() != os.Stderr {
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
	words := make([]string, len(c.Command))
	for i, w := range c.Command {
		words[i] = shellWord(w)
	}
	p.line("  Command: %s", strings.Join(words, " "))
	p.line("  Directory: %s", oneLine(c.Dir))
	p.field("  Profile", c.Profile)
	for _, b := range c.Bindings {
		p.line("  Secret %s via %s, %s", b.Ref, providerLabel(b.ProviderProfile), locatorLabel(b.Locator))
	}
}

func runExec(ctx context.Context, a app.App, cmd *cobra.Command, jsonOutput bool, plan app.ExecPlan, confirm func(app.ExecConfirmation) bool) (int, error) {
	out, diagnostics := cmd.OutOrStdout(), cmd.ErrOrStderr()
	if !jsonOutput {
		return a.Execute(ctx, plan, confirm, cmd.InOrStdin(), out, diagnostics, func() {})
	}
	stream := execStream{out: out}
	stream.mu.Lock()
	started := false
	profile := ""
	if plan.Profile != nil {
		profile = plan.Profile.Name
	}
	code, err := a.Execute(ctx, plan, confirm, nil, execOutput{&stream, "stdout"}, execOutput{&stream, "stderr"}, func() {
		started = true
		stream.emit(execEvent{Type: "start", Project: plan.Project.Slug, Profile: profile, Dir: plan.Dir})
		stream.mu.Unlock()
	})
	if !started {
		stream.mu.Unlock()
	}
	if err != nil {
		// Include truncation from any output that preceded the control-plane failure.
		return 0, &streamFailure{err, stream.truncated}
	}
	result := execEvent{Type: "result", Origin: "child", ExitCode: &code, Truncated: &stream.truncated}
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
	Type      string     `json:"type"`
	Project   string     `json:"project,omitempty"`
	Profile   string     `json:"profile,omitempty"`
	Dir       string     `json:"dir,omitempty"`
	Data      string     `json:"data,omitempty"`
	Encoding  string     `json:"encoding,omitempty"`
	Origin    string     `json:"origin,omitempty"`
	ExitCode  *int       `json:"exitCode,omitempty"`
	Truncated *bool      `json:"truncated,omitempty"`
	Error     *app.Error `json:"error,omitempty"`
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
