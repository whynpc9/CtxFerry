package tests

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// The built binary serves a harness that marks its processes as an agent's.
func TestMCPServerApprovesOneRun(t *testing.T) {
	w, args := confirmedWorld(t)
	w.enableTrust(t)
	token := execFailure(t, w.run(t, args...), "approval-required")["token"].(string)

	server := w.h.Command(t.Context(), "mcp")
	server.Env = append(server.Environ(), "CODEX_THREAD_ID=test")
	in, err := server.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := server.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	server.Stderr = os.Stderr
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	for _, step := range []struct{ send, want string }{
		{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{"elicitation":{}},"clientInfo":{"name":"codex-mcp-client"}}}`, `"protocolVersion":"2025-06-18"`},
		{`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"request_approval","arguments":{"token":"` + token + `"}}}`, `"method":"elicitation/create"`},
		{`{"jsonrpc":"2.0","id":1,"result":{"action":"accept","content":{}}}`, "Approved for one run."},
	} {
		if _, err := io.WriteString(in, step.send+"\n"); err != nil {
			t.Fatal(err)
		}
		if !lines.Scan() || !json.Valid(lines.Bytes()) || !strings.Contains(lines.Text(), step.want) {
			t.Fatalf("no %s in %q", step.want, lines.Text())
		}
	}
	in.Close()
	if lines.Scan() {
		t.Fatalf("output after the protocol ended: %s", lines.Text())
	}
	stopped := make(chan error, 1)
	go func() { stopped <- server.Wait() }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the server outlived its client")
	}
	execReport(t, w.run(t, args...))
	execFailure(t, w.run(t, args...), "approval-required")
}
