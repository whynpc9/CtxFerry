package tests

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/cli"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

// watchJSON runs trust watch --json and returns its events and a stop
// function, which waits for the watcher to end.
func (w *execWorld) watchJSON(t *testing.T, flags ...string) (func() app.TrustEvent, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	in, out := io.Pipe()
	ended := make(chan int, 1)
	go func() {
		code := cli.RunWithServices(ctx, append([]string{"--data-dir", w.h.DataDir, "trust", "watch", "--json"}, flags...), out, io.Discard, w.services)
		out.Close()
		ended <- code
	}()
	events := make(chan app.TrustEvent, 64)
	go func() {
		defer close(events)
		for lines := bufio.NewScanner(in); lines.Scan(); {
			var e app.TrustEvent
			if err := json.Unmarshal(lines.Bytes(), &e); err != nil || e.Type == "" {
				t.Errorf("event %s: %v", lines.Text(), err)
			}
			events <- e
		}
	}()
	next := func() app.TrustEvent {
		t.Helper()
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatal("the stream ended")
			}
			return e
		case <-time.After(10 * time.Second):
			t.Fatal("no event")
			return app.TrustEvent{}
		}
	}
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if code := <-ended; code != 0 {
			t.Errorf("trust watch exited with %d", code)
		}
		for e := range events {
			t.Errorf("unread event %+v", e)
		}
	}
	t.Cleanup(stop)
	return next, stop
}

// start runs a command in the background, in the directory of the last run.
func (w *execWorld) start(ctx context.Context, args ...string) <-chan testcli.Result {
	done := make(chan testcli.Result, 1)
	services := w.services
	go func() {
		var stdout, stderr bytes.Buffer
		code := cli.RunWithServices(ctx, append([]string{"--data-dir", w.h.DataDir}, args...), &stdout, &stderr, services)
		done <- testcli.Result{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: code}
	}()
	return done
}

func TestTrustWatchStreamsRequestsAndExecWaits(t *testing.T) {
	w, args := confirmedWorld(t)
	w.enableTrust(t)
	backlog := execFailure(t, w.run(t, append(slices.Clone(args), "LOG_LEVEL")...), "approval-required")["token"].(string)
	// Reading requests is allowed inside an agent's session.
	t.Setenv("CLAUDECODE", "1")
	next, stop := w.watchJSON(t)
	first := next()
	if first.Type != app.TrustRequest || first.Lease == nil || first.Lease.Token != backlog || first.Lease.ProjectSlug != "app" {
		t.Fatalf("backlog: %+v", first)
	}
	if e := next(); e.Type != app.TrustReady {
		t.Fatalf("want ready, got %+v", e)
	}
	os.Unsetenv("CLAUDECODE")

	done := w.start(t.Context(), args...)
	asked := next()
	if asked.Type != app.TrustRequest || asked.Lease == nil || !slices.Equal(asked.Lease.Command, args[3:]) {
		t.Fatalf("request: %+v", asked)
	}
	select {
	case r := <-done:
		t.Fatalf("exec did not wait: %+v", r)
	case <-time.After(400 * time.Millisecond):
	}
	if len(w.fake.Lookups()) != 0 {
		t.Fatal("a waiting command accessed the vault")
	}
	t.Setenv("CTXFERRY_APPROVED_VIA", "ade-card")
	w.run(t, "trust", "grant", asked.Lease.Token, "--request", asked.Lease.RequestID, "--json").Success(t)
	execReport(t, <-done)
	if e := next(); e.Type != app.TrustResolved || e.Token != asked.Lease.Token || e.RequestID != asked.Lease.RequestID || e.Decision != "once" || e.Via != "ade-card" {
		t.Fatalf("resolved: %+v", e)
	}

	// A denial reaches the waiting command as well.
	done = w.start(t.Context(), args...)
	asked = next()
	w.run(t, "trust", "deny", asked.Lease.Token, "--json").Success(t)
	execFailure(t, <-done, "approval-denied")
	if e := next(); e.Decision != "deny" || e.RequestID != asked.Lease.RequestID {
		t.Fatalf("resolved: %+v", e)
	}

	// Two commands wait. A time-limited grant for one covers the other,
	// which nobody answered itself.
	regions := w.start(t.Context(), append(slices.Clone(args), "REGION")...)
	region := next()
	homes := w.start(t.Context(), append(slices.Clone(args), "HOME")...)
	next()
	w.run(t, "trust", "grant", region.Lease.Token, "--ttl", "10m", "--json").Success(t)
	execReport(t, <-regions)
	execReport(t, <-homes)
	decided := map[string]int{}
	for range 3 { // The two commands and the backlog.
		decided[next().Decision]++
	}
	if decided["ttl"] != 1 || decided[""] != 2 {
		t.Fatalf("resolved: %v", decided)
	}
	stop()
}

func TestExecWaitsForPersistentTrust(t *testing.T) {
	w, args := confirmedWorld(t)
	w.run(t, "secret", "bind", "api", "--from", "fake://team/apps#API_KEY", "--json").Success(t)
	next, _ := w.watchJSON(t)
	next()
	done := w.start(t.Context(), args...)
	asked := next()
	if asked.Review == nil || asked.Review.State != "trust-required" || asked.Review.Definition.Env["API_KEY"] != "{{secret.api}}" {
		t.Fatalf("review: %+v", asked)
	}
	w.enableTrust(t)
	execReport(t, <-done)
	if e := next(); e.Preview != asked.Review.Digest || e.Decision != "enable" || e.Via != "cli" {
		t.Fatalf("resolved: %+v", e)
	}

	// Enabling another definition does not approve the one that waits.
	w.run(t, "env", "set", "LOG_LEVEL", "warn", "--json").Success(t)
	done = w.start(t.Context(), args...)
	next()
	w.run(t, "env", "set", "LOG_LEVEL", "info", "--json").Success(t)
	w.enableTrust(t)
	details := execEnd(t, <-done)
	if details.Code != "execution-definition-changed" || !strings.Contains(details.Message, "run it again") {
		t.Fatalf("got %+v", details)
	}
	if e := next(); e.Type != app.TrustResolved || e.Decision != "" {
		t.Fatalf("resolved: %+v", e)
	}
	if p := w.pendingTrust(t); len(p.Reviews) != 0 {
		t.Fatalf("the old definition is pending again: %+v", p.Reviews)
	}

	// Denied while waiting.
	w.run(t, "env", "set", "LOG_LEVEL", "error", "--json").Success(t)
	done = w.start(t.Context(), args...)
	asked = next()
	w.run(t, "trust", "deny", asked.Review.Digest, "--json").Success(t)
	execFailure(t, <-done, "approval-denied")
	next()
}

func execEnd(t *testing.T, r testcli.Result) app.Error {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(r.Stdout), "\n")
	var end struct{ Error app.Error }
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &end); err != nil {
		t.Fatal(err, r)
	}
	return end.Error
}

func TestExecStopsWaiting(t *testing.T) {
	w, args := confirmedWorld(t)
	w.enableTrust(t)
	started := time.Now()
	execFailure(t, w.run(t, args...), "approval-required")
	if waited := time.Since(started); waited > 5*time.Second {
		t.Fatalf("waited %s without a watcher", waited)
	}

	next, stop := w.watchJSON(t)
	next()
	next()
	w.services.ApprovalWait = 500 * time.Millisecond
	end := execEnd(t, w.run(t, args...))
	if end.Code != "approval-required" || !strings.HasSuffix(end.Message, "nobody answered in ctxferry trust watch within 0.5 seconds") {
		t.Fatalf("timeout: %+v", end)
	}
	next() // Asked again.

	w.services.ApprovalWait = time.Minute
	ctx, cancel := context.WithCancel(t.Context())
	done := w.start(ctx, args...)
	next()
	cancel()
	execFailure(t, <-done, "interrupted")

	// Closing the watcher ends the wait. The request stays pending.
	done = w.start(t.Context(), args...)
	next()
	// A second watcher takes over when the first one ends.
	second, stopSecond := w.watchJSON(t)
	second()
	second()
	stop()
	select {
	case r := <-done:
		t.Fatalf("the wait ended with a watcher still running: %+v", r)
	case <-time.After(1500 * time.Millisecond):
	}
	stopSecond()
	end = execEnd(t, <-done)
	if end.Code != "approval-required" || strings.Contains(end.Message, "nobody answered") {
		t.Fatalf("watcher gone: %+v", end)
	}
	if p := w.pendingTrust(t); len(p.Leases) != 1 {
		t.Fatalf("pending: %+v", p.Leases)
	}
}

func TestTrustWatchNeedsAPersonOrJSON(t *testing.T) {
	w := newExecWorld(t)
	if r := w.run(t, "trust", "watch"); r.ExitCode != 2 || !strings.Contains(r.Stderr, "--json") {
		t.Fatalf("without a terminal: %+v", r)
	}
	t.Setenv("CODEX_THREAD_ID", "1")
	if r := w.run(t, "trust", "watch"); r.ExitCode != 1 || !strings.Contains(r.Stderr, "human's decision") {
		t.Fatalf("in an agent's session: %+v", r)
	}
	r := w.run(t, "--data-dir", filepath.Join(t.TempDir(), "missing"), "trust", "watch", "--json")
	var end struct {
		Type  string
		Error app.Error
	}
	if err := json.Unmarshal([]byte(r.Stdout), &end); err != nil || end.Type != "error" || end.Error.Code != "not-initialized" || r.ExitCode != 1 {
		t.Fatalf("without a catalog: %+v %v", r, err)
	}
}

func TestTrustWatchHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook under test is a POSIX shell command")
	}
	w, args := confirmedWorld(t)
	w.enableTrust(t)
	file := filepath.Join(t.TempDir(), "hook")
	t.Setenv("HOOK_FILE", file)
	next, _ := w.watchJSON(t, "--on-request", `printf '%s|%s|%s|%s' "$CTXFERRY_REQUEST_KIND" "$CTXFERRY_REQUEST_SUMMARY" "$CTXFERRY_REQUEST_TOKEN" "$CTXFERRY_REQUEST_ID" >"$HOOK_FILE.part" && mv "$HOOK_FILE.part" "$HOOK_FILE"`)
	next()
	w.services.ApprovalWait = time.Millisecond
	token := execFailure(t, w.run(t, append(args, "$(touch pwned)")...), "approval-required")["token"].(string)
	asked := next()
	want := "command|app: " + w.program + ` credentials API_KEY "$(touch pwned)"|` + token + "|" + asked.Lease.RequestID
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		got, err := os.ReadFile(file)
		if err == nil {
			if string(got) != want {
				t.Fatalf("got %s, want %s", got, want)
			}
			return
		}
		if time.Now().After(end) {
			t.Fatal("the hook did not run")
		}
	}
}
