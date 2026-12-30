package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const mcpHelp = `Let a coding agent ask for approval in its own interface.

The agent starts this server; do not run it yourself. Set it up once:

  claude mcp add --scope user ctxferry -- ctxferry mcp
  codex mcp add ctxferry -- ctxferry mcp

When a command fails with approval-required, the agent calls the tool
request_approval with the token. The harness shows the recorded command, and
the agent runs it again once it is approved.

The harness's permission mode decides who answers. Codex without approvals or
sandbox accepts by itself. Such an answer covers one run of one command.
Enabling secret delivery for a Project always takes trust enable or trust
watch in a terminal.`

const mcpInstructions = "When a command fails with ctxferry's approval-required, call request_approval with the token it names. " +
	"If it is approved, run exactly the same command again from the same directory. If not, stop and tell the user."

const (
	mcpToolName = "request_approval"
	// mcpPoll is how soon a form closes after its request was answered
	// somewhere else.
	mcpPoll = time.Second
	// mcpCommandLimit is how much of a command a form shows. Codex cuts a
	// longer form at the bottom of the screen without saying so.
	mcpCommandLimit = 1000
)

// mcpVersions are the protocol versions this server speaks, newest first.
// Clients that know a later one fall back to these.
var mcpVersions = []string{"2025-11-25", "2025-06-18"}

func mcpCommand(ctx context.Context, invoke invoker, streamed func()) *cobra.Command {
	return &cobra.Command{Use: "mcp", Short: "Ask for approvals in a coding agent's interface (MCP server)", Long: mcpHelp, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return invoke(func(a app.App) (any, error) {
				if cmd.InOrStdin() == os.Stdin && terminals(os.Stdin) {
					return nil, app.Fail("usage", "a coding agent starts ctxferry mcp; see ctxferry mcp --help for how to set it up")
				}
				streamed()
				return nil, serveMCP(ctx, a, cmd.InOrStdin(), cmd.OutOrStdout())
			})(cmd, args)
		}}
}

// mcpServer speaks MCP over a pipe: one JSON-RPC message per line.
type mcpServer struct {
	app app.App
	// Read and written only between messages.
	client string
	forms  bool

	mu        sync.Mutex
	out       io.Writer
	asked     int                        // Forms sent, which numbers them.
	answers   map[string]chan formAnswer // By form number.
	cancelled map[string]bool            // Running tool calls by ID.
}

// formAnswer is the client's response to a form.
type formAnswer struct {
	Action  string
	Content struct{ Scope string }
	problem string
}

type mcpMessage struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *struct{ Message string }
}

func serveMCP(ctx context.Context, a app.App, in io.Reader, out io.Writer) error {
	s := &mcpServer{app: a, out: out, answers: map[string]chan formAnswer{}, cancelled: map[string]bool{}}
	var calls sync.WaitGroup
	defer calls.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	lines, ended := make(chan []byte), make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(in)
		scanner.Buffer(nil, 1<<20)
		for scanner.Scan() {
			select {
			case lines <- bytes.Clone(scanner.Bytes()):
			case <-ctx.Done():
				return
			}
		}
		ended <- scanner.Err()
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-ended: // The harness closes the pipe to stop the server.
			if err != nil {
				return app.Fail("input-failed", "could not read from the MCP client: "+err.Error())
			}
			return nil
		case line := <-lines:
			s.receive(ctx, line, &calls)
		}
	}
}

func (s *mcpServer) send(message map[string]any) {
	message["jsonrpc"] = "2.0"
	line, err := json.Marshal(message)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.out.Write(append(line, '\n')) // A client that went away also closes our input.
}

func (s *mcpServer) receive(ctx context.Context, line []byte, calls *sync.WaitGroup) {
	if len(bytes.TrimSpace(line)) == 0 {
		return
	}
	var m mcpMessage
	if json.Unmarshal(line, &m) != nil {
		s.send(map[string]any{"id": nil, "error": rpcError(-32700, "invalid JSON-RPC message")})
		return
	}
	switch {
	case m.Method == "":
		s.answered(m)
	case m.ID == nil:
		var p struct{ RequestID json.RawMessage }
		if m.Method == "notifications/cancelled" && json.Unmarshal(m.Params, &p) == nil {
			s.mu.Lock()
			if _, running := s.cancelled[string(p.RequestID)]; running {
				s.cancelled[string(p.RequestID)] = true
			}
			s.mu.Unlock()
		}
	case m.Method == "initialize":
		s.send(map[string]any{"id": m.ID, "result": s.initialize(m.Params)})
	case m.Method == "ping":
		s.send(map[string]any{"id": m.ID, "result": map[string]any{}})
	case m.Method == "tools/list":
		s.send(map[string]any{"id": m.ID, "result": map[string]any{"tools": []any{approvalTool}}})
	case m.Method == "tools/call":
		var p struct {
			Name      string
			Arguments struct{ Token string }
		}
		if json.Unmarshal(m.Params, &p) != nil || p.Name != mcpToolName {
			s.send(map[string]any{"id": m.ID, "error": rpcError(-32602, "this server only has "+mcpToolName+", which takes a token")})
			return
		}
		call := string(m.ID)
		s.mu.Lock()
		s.cancelled[call] = false
		s.mu.Unlock()
		client, forms := s.client, s.forms
		calls.Go(func() {
			text, err := s.requestApproval(ctx, client, forms, p.Arguments.Token)
			if err != nil {
				failure := app.Classify(err)
				text = failure.Code + ": " + failure.Message
			}
			s.mu.Lock()
			cancelled := s.cancelled[call]
			delete(s.cancelled, call)
			s.mu.Unlock()
			if !cancelled && ctx.Err() == nil {
				s.send(map[string]any{"id": m.ID, "result": map[string]any{
					"content": []any{map[string]any{"type": "text", "text": text}}, "isError": err != nil}})
			}
		})
	default:
		s.send(map[string]any{"id": m.ID, "error": rpcError(-32601, "unknown method "+strconv.Quote(m.Method))})
	}
}

func rpcError(code int, message string) map[string]any {
	return map[string]any{"code": code, "message": message}
}

func (s *mcpServer) initialize(params json.RawMessage) map[string]any {
	var p struct {
		ProtocolVersion string
		Capabilities    struct{ Elicitation map[string]any }
		ClientInfo      struct{ Name string }
	}
	_ = json.Unmarshal(params, &p)
	s.client = p.ClientInfo.Name
	// A client that names no kind of elicitation supports forms.
	elicitation := p.Capabilities.Elicitation
	s.forms = elicitation != nil && (len(elicitation) == 0 || elicitation["form"] != nil)
	version := mcpVersions[0]
	if slices.Contains(mcpVersions, p.ProtocolVersion) {
		version = p.ProtocolVersion
	}
	release := "unknown"
	if build, ok := debug.ReadBuildInfo(); ok {
		release = build.Main.Version
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]any{"name": "ctxferry", "title": "CtxFerry", "version": release},
		"instructions":    mcpInstructions,
	}
}

var approvalTool = map[string]any{
	"name":  mcpToolName,
	"title": "Request approval",
	"description": "Ask for approval of a command that failed with ctxferry's approval-required, and wait for the answer. " +
		"The user sees the command as CtxFerry recorded it. Once it is approved, run the same command again.",
	"inputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{"token": map[string]any{"type": "string",
			"description": `The token the failed command named: error.details.token, or the one after "ctxferry trust grant"`}},
		"required": []string{"token"},
	},
	"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": false},
}

// approvalScopes are the choices of a form that offers durations. T3 Code's
// approval card can only pick a value that reads like "once".
var approvalScopes = []struct {
	value, title string
	ttl          time.Duration
}{
	{"once", "This command once", 0},
	{"15m", "Any command with these secrets, for 15 minutes", 15 * time.Minute},
	{"1h", "Any command with these secrets, for 1 hour", time.Hour},
}

// requestApproval asks for one pending command and grants it when the form is
// accepted. What it shows comes from the catalog, never from the agent.
func (s *mcpServer) requestApproval(ctx context.Context, client string, forms bool, token string) (string, error) {
	const sha256Hex = 64
	if len(token) == sha256Hex {
		return "", app.Fail("human-required", "this is a preview token. Enabling secret delivery for a Project lasts until its definition changes, "+
			"so a person reviews it in a terminal: ask the user to answer it in ctxferry trust watch, or to run ctxferry trust preview and then ctxferry trust enable")
	}
	byHand := "ask the user to approve it in ctxferry trust watch or with ctxferry trust grant"
	surface, durations, ok := app.ApprovalDialog(client)
	if !ok {
		return "", app.Fail("dialog-unavailable", "CtxFerry has not been tested with the dialogs of this client ("+oneLine(client)+"); "+byHand)
	}
	if !forms {
		return "", app.Fail("dialog-unavailable", "this client cannot show a form (MCP elicitation); "+byHand)
	}
	request, err := s.app.PendingLease(ctx, token)
	if err != nil {
		return "", err
	}
	answer, err := s.ask(ctx, approvalForm(request, durations), func() bool {
		current, err := s.app.PendingLease(ctx, token)
		if err != nil {
			return app.Classify(err).Code != "lease-not-found"
		}
		return current.RequestID == request.RequestID
	})
	if err != nil {
		return "", err
	}
	elsewhere := "The user answered this request somewhere else. Run the same command again: it runs if they approved it, and says so if they did not."
	if answer == nil {
		return elsewhere, nil
	}
	switch answer.Action {
	case "accept":
	case "decline", "cancel":
		// Not logged as a denial: the host may have answered by itself.
		outcome := map[string]string{"decline": "was declined", "cancel": "was closed without an answer"}[answer.Action]
		return "Not approved: the dialog " + outcome + ". Do not run the command or ask again unless the user tells you to. They can still approve it with: ctxferry trust grant " + token, nil
	default:
		return "", app.Fail("dialog-unavailable", "the client could not show the dialog ("+oneLine(answer.problem)+"); "+byHand)
	}
	// Accepting without a choice covers one run, like every answer a host may
	// give by itself.
	var ttl time.Duration
	for _, scope := range approvalScopes {
		if durations && answer.Content.Scope == scope.value {
			ttl = scope.ttl
		}
	}
	a := s.app
	a.Surface = surface
	if _, err := a.GrantPendingLease(ctx, token, ttl, request.RequestID); err != nil {
		if app.Classify(err).Code == "approval-stale" {
			return elsewhere, nil
		}
		return "", err
	}
	if ttl > 0 {
		return fmt.Sprintf("Approved for %d minutes: any command with the same secrets runs without asking. Run the command again now.", int(ttl.Minutes())), nil
	}
	return "Approved for one run. Run exactly the same command again now, from the same directory.", nil
}

// ask shows a form and waits for the answer, which counts even after the
// client gave up on the tool call. It withdraws the form and returns nil once
// pending reports that the request was answered somewhere else.
func (s *mcpServer) ask(ctx context.Context, form map[string]any, pending func() bool) (*formAnswer, error) {
	answers := make(chan formAnswer, 1)
	s.mu.Lock()
	s.asked++
	id := s.asked
	s.answers[strconv.Itoa(id)] = answers
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.answers, strconv.Itoa(id))
		s.mu.Unlock()
	}()
	s.send(map[string]any{"id": id, "method": "elicitation/create", "params": form})
	tick := time.NewTicker(mcpPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, errors.New("the server stopped")
		case answer := <-answers:
			return &answer, nil
		case <-tick.C:
			if !pending() {
				s.send(map[string]any{"method": "notifications/cancelled", "params": map[string]any{"requestId": id, "reason": "answered somewhere else"}})
				return nil, nil
			}
		}
	}
}

// answered passes a client's response to the form it belongs to. Responses to
// withdrawn forms are dropped.
func (s *mcpServer) answered(m mcpMessage) {
	var answer formAnswer
	if m.Error != nil {
		answer.problem = m.Error.Message
	} else if json.Unmarshal(m.Result, &answer) != nil {
		answer = formAnswer{problem: "unreadable answer"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if waiting, ok := s.answers[string(m.ID)]; ok {
		delete(s.answers, string(m.ID))
		waiting <- answer
	}
}

// approvalForm describes a pending command in four lines, which is all that
// Claude Code shows. It cuts each at the edge of the screen and drops what
// follows 2000 characters, so the command comes last.
func approvalForm(l app.PendingLease, durations bool) map[string]any {
	question := "run this command once with confirm-each-run secrets?"
	schema := map[string]any{"type": "object", "properties": map[string]any{}}
	if durations {
		question = "run a command with confirm-each-run secrets?"
		choices := []any{}
		for _, scope := range approvalScopes {
			choices = append(choices, map[string]any{"const": scope.value, "title": scope.title})
		}
		schema["properties"] = map[string]any{"scope": map[string]any{"type": "string", "title": "Approve", "oneOf": choices}}
		schema["required"] = []string{"scope"}
	}
	secrets := []string{}
	for _, b := range l.Bindings {
		secrets = append(secrets, b.Ref+" via "+oneLine(b.ProviderProfile.Provider+"/"+b.ProviderProfile.Name))
	}
	dir := oneLine(l.Dir)
	if l.Variant != "" {
		dir += ", variant " + oneLine(l.Variant)
	}
	message := []string{
		oneLine(l.ProjectSlug) + ": " + question,
		"Secrets: " + strings.Join(secrets, ", "),
		"Directory: " + dir,
		"Command: " + shortened(shellWords(l.Command), mcpCommandLimit),
	}
	return map[string]any{"message": strings.Join(message, "\n"), "requestedSchema": schema}
}

// shortened leaves out the middle of a long text and says how much.
func shortened(text string, limit int) string {
	all := []rune(text)
	if len(all) <= limit {
		return text
	}
	head, tail := limit*2/3, limit/3
	return fmt.Sprintf("%s … [%d characters not shown] … %s", string(all[:head]), len(all)-head-tail, string(all[len(all)-tail:]))
}
