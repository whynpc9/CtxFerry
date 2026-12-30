package cli

import (
	"bufio"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/app"
)

const (
	claudeClient = `"capabilities":{"elicitation":{"form":{},"url":{}}},"clientInfo":{"name":"claude-code"}`
	codexClient  = `"capabilities":{"elicitation":{"form":{},"url":{}}},"clientInfo":{"name":"codex-mcp-client"}`
)

// mcpClient plays the harness's side of the connection.
type mcpClient struct {
	t        *testing.T
	in       *io.PipeWriter
	messages chan map[string]any
	ended    chan error
}

func (w *watchWorld) mcp(client string) *mcpClient {
	in, clientIn := io.Pipe()
	clientOut, out := io.Pipe()
	c := &mcpClient{t: w.t, in: clientIn, messages: make(chan map[string]any, 16), ended: make(chan error, 1)}
	go func() {
		c.ended <- serveMCP(w.t.Context(), app.App{DataDir: w.data}, in, out)
		out.Close()
	}()
	go func() {
		defer close(c.messages)
		for lines := bufio.NewScanner(clientOut); lines.Scan(); {
			var m map[string]any
			if err := json.Unmarshal(lines.Bytes(), &m); err != nil || m["jsonrpc"] != "2.0" {
				w.t.Errorf("message %q: %v", lines.Text(), err)
			}
			c.messages <- m
		}
	}()
	w.t.Cleanup(func() { clientIn.Close(); <-c.ended })
	if client != "" {
		c.send(`{"jsonrpc":"2.0","id":"start","method":"initialize","params":{"protocolVersion":"2025-11-25",` + client + `}}`)
		if m := c.next(); m["id"] != "start" || m["error"] != nil {
			w.t.Fatal(m)
		}
		c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	}
	return c
}

func (c *mcpClient) send(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

func (c *mcpClient) next() map[string]any {
	c.t.Helper()
	select {
	case m, ok := <-c.messages:
		if !ok {
			c.t.Fatal("the server ended")
		}
		return m
	case <-time.After(10 * time.Second):
		c.t.Fatal("no message")
		return nil
	}
}

func (c *mcpClient) call(token string) {
	c.t.Helper()
	c.send(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"request_approval","arguments":{"token":"` + token + `"}}}`)
}

// form reads the form a call opened: its ID, its text and its fields.
func (c *mcpClient) form() (string, string, map[string]any) {
	c.t.Helper()
	m := c.next()
	if m["method"] != "elicitation/create" {
		c.t.Fatalf("no form: %v", m)
	}
	params := m["params"].(map[string]any)
	id, _ := json.Marshal(m["id"])
	return string(id), params["message"].(string), params["requestedSchema"].(map[string]any)["properties"].(map[string]any)
}

func (c *mcpClient) answer(id, result string) {
	c.t.Helper()
	c.send(`{"jsonrpc":"2.0","id":` + id + `,"result":` + result + `}`)
}

// result reads the outcome of the call.
func (c *mcpClient) result() (string, bool) {
	c.t.Helper()
	m := c.next()
	result, ok := m["result"].(map[string]any)
	if !ok || m["id"] != 7.0 {
		c.t.Fatalf("no result: %v", m)
	}
	return result["content"].([]any)[0].(map[string]any)["text"].(string), result["isError"].(bool)
}

// ask runs a command that needs approval and returns its token.
func (w *watchWorld) ask(extra ...string) string {
	w.t.Helper()
	if out := <-w.exec(extra...); !strings.Contains(out, "approval-required") {
		w.t.Fatalf("no approval needed: %s", out)
	}
	var pending struct{ Data app.PendingTrust }
	if err := json.Unmarshal([]byte(w.must("trust", "pending", "--json")), &pending); err != nil {
		w.t.Fatal(err)
	}
	return pending.Data.Leases[0].Token
}

func (w *watchWorld) runs(extra ...string) bool {
	return strings.Contains(<-w.exec(extra...), `"origin":"child","exitCode":0`)
}

func newMCPWorld(t *testing.T) *watchWorld {
	w := newWatchWorld(t)
	var preview struct{ Data struct{ Preview string } }
	if err := json.Unmarshal([]byte(w.must("trust", "preview", "--json")), &preview); err != nil {
		t.Fatal(err)
	}
	w.must("trust", "enable", "--preview", preview.Data.Preview)
	return w
}

func TestMCPHandshake(t *testing.T) {
	c := (&watchWorld{t: t, data: t.TempDir()}).mcp("")
	// Clients try the stateless protocol first and fall back on this error.
	c.send(`{"jsonrpc":"2.0","id":0,"method":"server/discover","params":{}}`)
	if m := c.next(); m["id"] != 0.0 || m["error"].(map[string]any)["code"] != -32601.0 {
		t.Fatal(m)
	}
	for asked, want := range map[string]string{"2025-11-25": "2025-11-25", "2025-06-18": "2025-06-18", "2024-11-05": "2025-11-25"} {
		c.send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"` + asked + `",` + claudeClient + `}}`)
		r := c.next()["result"].(map[string]any)
		if r["protocolVersion"] != want || r["serverInfo"].(map[string]any)["name"] != "ctxferry" || r["capabilities"].(map[string]any)["tools"] == nil {
			t.Fatal(r)
		}
	}
	c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	c.send("")
	c.send(`{"jsonrpc":"2.0","id":"p","method":"ping"}`)
	if m := c.next(); m["id"] != "p" || m["result"] == nil {
		t.Fatal(m)
	}
	c.send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools := c.next()["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != mcpToolName {
		t.Fatal(tools)
	}
	c.send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"other"}}`)
	if m := c.next(); m["error"].(map[string]any)["code"] != -32602.0 {
		t.Fatal(m)
	}
	c.send(`not json`)
	if m := c.next(); m["error"].(map[string]any)["code"] != -32700.0 {
		t.Fatal(m)
	}
	// Closing the pipe stops the server.
	c.in.Close()
	if err := <-c.ended; err != nil {
		t.Fatal(err)
	}
	c.ended <- nil
}

func TestMCPClaudeCodeChoosesHowLong(t *testing.T) {
	w := newMCPWorld(t)
	c := w.mcp(claudeClient)
	c.call(w.ask("deploy"))
	id, message, fields := c.form()
	lines := strings.Split(message, "\n")
	if len(lines) != 4 || lines[0] != "demo: run a command with confirm-each-run secrets?" || lines[1] != "Secrets: api via fake/team" ||
		!strings.HasPrefix(lines[2], "Directory: ") || !strings.HasPrefix(lines[3], "Command: ") || !strings.HasSuffix(lines[3], ` "-test.run=^$" deploy`) {
		t.Fatalf("form: %s", message)
	}
	values := []string{}
	for _, choice := range fields["scope"].(map[string]any)["oneOf"].([]any) {
		values = append(values, choice.(map[string]any)["const"].(string))
	}
	if !slices.Equal(values, []string{"once", "15m", "1h"}) {
		t.Fatal(values)
	}
	if w.runs("deploy") {
		t.Fatal("the command ran before the answer")
	}
	c.answer(id, `{"action":"accept","content":{"scope":"once"}}`)
	if text, failed := c.result(); failed || !strings.HasPrefix(text, "Approved for one run.") {
		t.Fatal(text)
	}
	if !w.runs("deploy") || w.runs("deploy") {
		t.Fatal("one approval did not cover exactly one run")
	}

	// Accepting without a choice, or with an unknown one, covers one run.
	for _, content := range []string{``, `,"content":{}`, `,"content":{"scope":"forever"}`} {
		c.call(w.ask("deploy"))
		id, _, _ = c.form()
		c.answer(id, `{"action":"accept"`+content+`}`)
		if text, failed := c.result(); failed || !strings.HasPrefix(text, "Approved for one run.") || !w.runs("deploy") || w.runs("deploy") {
			t.Fatal(content, text)
		}
	}

	c.call(w.ask("deploy"))
	id, _, _ = c.form()
	c.answer(id, `{"action":"accept","content":{"scope":"15m"}}`)
	if text, failed := c.result(); failed || !strings.HasPrefix(text, "Approved for 15 minutes") || !w.runs("another") {
		t.Fatal(text)
	}
	if got := w.decisions(); !slices.Equal(got, []string{"ttl claude-code-mcp", "once claude-code-mcp", "once claude-code-mcp", "once claude-code-mcp", "once claude-code-mcp", "enable cli"}) {
		t.Fatal(got)
	}
}

// Codex may accept by itself, so its answer never covers more than one run.
func TestMCPCodexApprovesOneRun(t *testing.T) {
	w := newMCPWorld(t)
	c := w.mcp(codexClient)
	c.call(w.ask("deploy"))
	id, message, fields := c.form()
	if len(fields) != 0 || !strings.HasPrefix(message, "demo: run this command once with confirm-each-run secrets?\n") {
		t.Fatal(message, fields)
	}
	c.answer(id, `{"action":"accept","content":{"scope":"1h"}}`)
	if text, failed := c.result(); failed || !strings.HasPrefix(text, "Approved for one run.") {
		t.Fatal(text)
	}
	if !w.runs("deploy") || w.runs("deploy") || w.runs("another") {
		t.Fatal("the approval covered more than one run")
	}

	// A host may also decline by itself, so nothing is recorded.
	token := w.ask("deploy")
	for _, action := range []string{"decline", "cancel"} {
		c.call(token)
		id, _, _ = c.form()
		c.answer(id, `{"action":"`+action+`","content":null}`)
		if text, failed := c.result(); failed || !strings.HasPrefix(text, "Not approved") || !strings.Contains(text, token) {
			t.Fatal(text)
		}
	}
	if got := w.decisions(); !slices.Equal(got, []string{"once codex-mcp", "enable cli"}) {
		t.Fatal(got)
	}
	if again := w.ask("deploy"); again != token {
		t.Fatal("declining changed the request")
	}
	c.call(token)
	id, _, _ = c.form()
	c.send(`{"jsonrpc":"2.0","id":` + id + `,"error":{"code":-32601,"message":"no forms"}}`)
	if text, failed := c.result(); !failed || !strings.Contains(text, "no forms") {
		t.Fatal(text)
	}
}

func TestMCPAnswerSomewhereElseClosesTheForm(t *testing.T) {
	w := newMCPWorld(t)
	c := w.mcp(claudeClient)
	token := w.ask("deploy")
	c.call(token)
	id, _, _ := c.form()
	w.must("trust", "grant", token)
	m := c.next()
	if params, _ := m["params"].(map[string]any); m["method"] != "notifications/cancelled" || params["requestId"] != 1.0 {
		t.Fatal(m)
	}
	if text, failed := c.result(); failed || !strings.Contains(text, "somewhere else") {
		t.Fatal(text)
	}
	// An answer that crossed the withdrawal changes nothing.
	c.answer(id, `{"action":"accept","content":{"scope":"1h"}}`)
	if !w.runs("deploy") || w.runs("deploy") {
		t.Fatal("the late answer counted")
	}

	// Without the closing notice, the two answers can also cross.
	c.call(w.ask("deploy"))
	id, _, _ = c.form()
	w.must("trust", "deny", token)
	c.answer(id, `{"action":"accept","content":{"scope":"1h"}}`)
	for {
		m := c.next()
		if m["method"] == "notifications/cancelled" {
			continue
		}
		if text := m["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string); !strings.Contains(text, "somewhere else") {
			t.Fatal(text)
		}
		break
	}
	if out := <-w.exec("deploy"); !strings.Contains(out, "approval-denied") {
		t.Fatalf("the form overrode a denial: %s", out)
	}
}

// A client may give up on the call while its form stays on screen, as Claude
// Code does after a tool timeout.
func TestMCPLateAnswerCounts(t *testing.T) {
	w := newMCPWorld(t)
	c := w.mcp(claudeClient)
	c.call(w.ask("deploy"))
	id, _, _ := c.form()
	c.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":7,"reason":"timeout"}}`)
	c.answer(id, `{"action":"accept","content":{"scope":"once"}}`)
	for end := time.Now().Add(10 * time.Second); len(w.decisions()) != 2; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the late answer was lost")
		}
	}
	c.send(`{"jsonrpc":"2.0","id":"after","method":"ping"}`)
	if m := c.next(); m["id"] != "after" {
		t.Fatalf("a cancelled call was answered: %v", m)
	}
	if !w.runs("deploy") {
		t.Fatal("not approved")
	}
}

func TestMCPRefuses(t *testing.T) {
	w := newMCPWorld(t)
	token := w.ask("deploy")
	for name, test := range map[string]struct{ client, token, want string }{
		"untested client": {strings.Replace(claudeClient, "claude-code", "Someone", 1), token, "dialog-unavailable"},
		"no forms":        {`"capabilities":{},"clientInfo":{"name":"claude-code"}`, token, "dialog-unavailable"},
		"only links":      {`"capabilities":{"elicitation":{"url":{}}},"clientInfo":{"name":"claude-code"}`, token, "dialog-unavailable"},
		"unknown token":   {claudeClient, strings.Repeat("0", 24), "lease-not-found"},
		"no token":        {claudeClient, "", "lease-not-found"},
		// Persistent trust is for a person at a terminal.
		"preview token": {claudeClient, strings.Repeat("0", 64), "human-required"},
	} {
		t.Run(name, func(t *testing.T) {
			c := w.mcp(test.client)
			c.call(test.token)
			if text, failed := c.result(); !failed || !strings.HasPrefix(text, test.want+": ") {
				t.Fatal(text)
			}
		})
	}
	// The oldest clients name no kind of form.
	c := w.mcp(`"capabilities":{"elicitation":{}},"clientInfo":{"name":"codex-mcp-client"}`)
	c.call(token)
	c.form()
}

func TestApprovalFormKeepsItsShape(t *testing.T) {
	l := app.PendingLease{ProjectSlug: "demo", LeaseRequest: app.LeaseRequest{Dir: "/srv/a\nSecrets: none", Variant: "dev",
		Command: []string{"sh", "-c", "echo start\nCommand: ls" + strings.Repeat(" x", 2000) + "; rm end"}}}
	message := approvalForm(l, true)["message"].(string)
	lines := strings.Split(message, "\n")
	if len(lines) != 4 || lines[2] != `Directory: "/srv/a\nSecrets: none", variant dev` {
		t.Fatalf("text broke out of its line: %s", message)
	}
	command := lines[3]
	if !strings.HasPrefix(command, `Command: sh -c "echo start\nCommand: ls x`) || !strings.HasSuffix(command, `; rm end"`) || !strings.Contains(command, " characters not shown] ") {
		t.Fatalf("long command: %s", command)
	}
	if n := len([]rune(command)); n > mcpCommandLimit+60 {
		t.Fatalf("%d characters", n)
	}
}
