package tests

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

func startSyncProcess(t *testing.T, h *testcli.Harness, args ...string) (<-chan testcli.Result, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := h.Command(ctx, append(args, "--json")...)
	var out, diagnostics bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diagnostics
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	result := make(chan testcli.Result, 1)
	done := make(chan struct{})
	go func() {
		cmd.Wait()
		result <- testcli.Result{Stdout: out.String(), Stderr: diagnostics.String(), ExitCode: cmd.ProcessState.ExitCode()}
		close(done)
	}()
	stop := func() {
		cancel()
		<-done
	}
	t.Cleanup(stop)
	return result, stop
}

func waitForSync(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	waitForSync(t, path, func() bool {
		_, err := os.Stat(path)
		return err == nil
	})
}

func initializedSync(t *testing.T) (*testcli.Harness, string, map[string]any) {
	t.Helper()
	var metadata atomic.Value
	metadata.Store(privateMetadata)
	h, remote := syncHarness(t, &metadata)
	doc := obj(t, putDoc(t, h, "shared", "baseline").Success(t), "document")
	enableSync(t, h)
	h.Run(t, "sync", "init", "--preview", previewSync(t, h), "--json").Success(t)
	return h, remote, doc
}

func TestSyncServeIsSingleOwnerAndExplicitSyncWaits(t *testing.T) {
	h, _, _ := initializedSync(t)
	gate := filepath.Join(t.TempDir(), "fetch")
	log := filepath.Join(t.TempDir(), "attempts")
	owner := *h
	owner.ExtraEnv = append(append([]string{}, h.ExtraEnv...), "CTXFERRY_TEST_FETCH_GATE="+gate, "CTXFERRY_TEST_FETCH_LOG="+log)
	_, stop := startSyncProcess(t, &owner, "sync", "serve")
	waitForFile(t, gate+".entered")
	failure(t, h.Run(t, "sync", "serve", "--json"), "sync-busy")

	waiter := *h
	waiter.ExtraEnv = append(append([]string{}, h.ExtraEnv...), "CTXFERRY_TEST_FETCH_LOG="+log)
	result, _ := startSyncProcess(t, &waiter, "sync")
	select {
	case early := <-result:
		t.Fatal("explicit sync returned before the owner made progress", early)
	case <-time.After(500 * time.Millisecond):
	}
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-result:
		if v := r.Success(t); string(v.Data["state"]) != `"synced"` {
			t.Fatal(v)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("explicit sync did not receive the owner's result")
	}
	if contents, err := os.ReadFile(log); err != nil || string(contents) != "fetch\n" {
		t.Fatalf("expected one fetch, got %q (%v)", contents, err)
	}
	stop()
	h.Run(t, "sync", "--json").Success(t)
}

func TestSyncServeCoalescesLocalEdits(t *testing.T) {
	h, remote, doc := initializedSync(t)
	base := git(t, h, "--git-dir", remote, "rev-parse", "ctxferry-v1")
	log := filepath.Join(t.TempDir(), "attempts")
	owner := *h
	owner.ExtraEnv = append(append([]string{}, h.ExtraEnv...), "CTXFERRY_TEST_FETCH_LOG="+log)
	startSyncProcess(t, &owner, "sync", "serve")
	waitForFile(t, log)

	for _, contents := range []string{"first change", "second change", "third change"} {
		doc = replaceShared(t, h, doc, contents)
	}
	waitForSync(t, "automatic publication", func() bool {
		return git(t, h, "--git-dir", remote, "rev-parse", "ctxferry-v1") != base
	})
	peer := joinDevice(t, h, true)
	peer.Run(t, "project", "bind", peer.Dir, "--project", "checkout", "--json").Success(t)
	got := obj(t, peer.Run(t, "context", "get", doc["id"].(string), "--json").Success(t), "document")
	if got["revision"] != doc["revision"] || got["body"] != "third change" {
		t.Fatal("automatic sync published an intermediate edit", got)
	}
	if count := git(t, h, "--git-dir", remote, "rev-list", "--count", base+"..ctxferry-v1"); count != "1" {
		t.Fatal("expected one publication for the burst, got", count)
	}
}

func TestSyncServeRecoversInterruptedPublication(t *testing.T) {
	h, remote, doc := initializedSync(t)
	queued := replaceShared(t, h, doc, "publication survived interruption")
	gate := filepath.Join(t.TempDir(), "push")
	owner := *h
	owner.ExtraEnv = append(append([]string{}, h.ExtraEnv...), "CTXFERRY_TEST_PUSH_GATE="+gate)
	_, stop := startSyncProcess(t, &owner, "sync", "serve")
	waitForFile(t, gate+".entered")
	head := git(t, h, "--git-dir", remote, "rev-parse", "ctxferry-v1")
	stop()
	pending := h.Run(t, "sync", "status", "--json").Success(t)
	if string(pending.Data["state"]) != `"pending"` || string(pending.Data["pending"]) != "1" {
		t.Fatal("publication journal was lost", pending)
	}
	startSyncProcess(t, h, "sync", "serve")
	waitForSync(t, "automatic publication reconciliation after restart", func() bool {
		status := h.Run(t, "sync", "status", "--json").Success(t)
		return string(status.Data["state"]) == `"synced"` && string(status.Data["pending"]) == "0"
	})
	if git(t, h, "--git-dir", remote, "rev-parse", "ctxferry-v1") != head {
		t.Fatal("restart duplicated the accepted publication")
	}
	peer := joinDevice(t, h, true)
	peer.Run(t, "project", "bind", peer.Dir, "--project", "checkout", "--json").Success(t)
	peerDoc := obj(t, peer.Run(t, "context", "get", doc["id"].(string), "--json").Success(t), "document")
	if peerDoc["revision"] != queued["revision"] {
		t.Fatal("peer did not see recovered publication", peerDoc)
	}
}

func TestSyncInstallServiceWithoutManager(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	// The other platforms use system tools that may be available even when PATH
	// is isolated. Never register a real service from this scenario.
	if runtime.GOOS != "linux" {
		t.Skip("missing-systemctl scenario is Linux-specific")
	}
	r := h.Run(t, "sync", "install-service", "--json").Success(t)
	if string(r.Data["available"]) != "false" || string(r.Data["installed"]) != "false" ||
		!strings.Contains(string(r.Data["message"]), "foreground") {
		t.Fatal(r)
	}
}

func TestSlowFetchLeavesCatalogWritable(t *testing.T) {
	h, _, _ := initializedSync(t)
	gate := filepath.Join(t.TempDir(), "fetch")
	owner := *h
	owner.ExtraEnv = append(append([]string{}, h.ExtraEnv...), "CTXFERRY_TEST_FETCH_GATE="+gate)
	_, stop := startSyncProcess(t, &owner, "sync", "serve")
	defer stop()
	waitForFile(t, gate+".entered")
	// The fetch cannot finish until this write has committed.
	putDoc(t, h, "during-fetch", "new shared document").Success(t)
	h.Run(t, "sync", "serve", "--until-idle", "--json").Success(t)
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	waitForSync(t, "publication", func() bool { return string(h.Run(t, "sync", "status", "--json").Success(t).Data["pending"]) == "0" })
}

func TestSyncAutoDetachedPushAndBoundedHook(t *testing.T) {
	h, _, doc := initializedSync(t)
	if got := h.Run(t, "sync", "auto", "--json").Success(t); string(got.Data["auto"]) != `"off"` || got.Data["lastSuccessAt"] == nil {
		t.Fatal(got)
	}
	if got := h.Run(t, "sync", "auto", "on", "--json").Success(t); string(got.Data["auto"]) != `"on"` || got.Data["service"] == nil {
		t.Fatal(got)
	}
	if d := doctor(t, h); d.LastSync.Auto != "on" || d.LastSync.Pending == nil {
		t.Fatal(d.LastSync)
	}
	db, err := store.Open(t.Context(), h.DataDir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var requests int
	count := func() int {
		if err := db.QueryRow("SELECT requested FROM sync_progress").Scan(&requests); err != nil {
			t.Fatal(err)
		}
		return requests
	}
	gate := filepath.Join(t.TempDir(), "gate")
	h.ExtraEnv = append(h.ExtraEnv, "CTXFERRY_TEST_FETCH_GATE="+gate)
	waitForIdle := func() {
		t.Helper()
		driver, err := sql.Open("sqlite", filepath.Join(filepath.Dir(store.Path(h.DataDir)), "sync-driver.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer driver.Close()
		waitForSync(t, "idle driver to release lock", func() bool {
			_, err := driver.Exec("BEGIN IMMEDIATE")
			if err != nil {
				return false
			}
			_, err = driver.Exec("ROLLBACK")
			return err == nil
		})
	}
	plain := inject(t, h)
	auto := func() string {
		r := h.Run(t, "context", "inject", "--auto-sync")
		if r.ExitCode != 0 {
			t.Fatal(r)
		}
		return r.Stdout
	}
	if got := auto(); got != plain || count() != 0 {
		t.Fatal("fresh injection started a round", got)
	}
	if _, err = db.Exec("UPDATE sync_progress SET last_success_at=''"); err != nil {
		t.Fatal(err)
	}
	if inject(t, h) != plain || count() != 0 {
		t.Fatal("ordinary inject scheduled work")
	}
	h.ExtraEnv = append(h.ExtraEnv, "CTXFERRY_AUTO_SYNC=off")
	if auto() != plain || count() != 0 {
		t.Fatal("process opt-out scheduled work")
	}
	h.ExtraEnv = h.ExtraEnv[:len(h.ExtraEnv)-1]
	start := time.Now()
	got := auto()
	if elapsed := time.Since(start); elapsed > 6*time.Second || !strings.Contains(got, "## CtxFerry\n\n- Sync: catalog may be stale (timed out)") || count() != 1 {
		t.Fatal(elapsed, got)
	}
	waitForFile(t, gate+".entered")
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	waitForSync(t, "detached round after hook timeout", func() bool {
		var done bool
		return db.QueryRow("SELECT completed=requested AND last_success_at<>'' FROM sync_progress").Scan(&done) == nil && done
	})
	if auto() != plain || count() != 1 {
		t.Fatal("fresh context changed")
	}
	// Let the first short-lived driver exit before triggering the next one.
	waitForIdle()
	if err := os.Remove(gate); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gate + ".entered"); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	replaceShared(t, h, doc, "detached edit")
	if time.Since(start) > 5*time.Second {
		t.Fatal("the command retained a child pipe")
	}
	waitForFile(t, gate+".entered")
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	waitForSync(t, "detached push", func() bool {
		var n int
		return db.QueryRow("SELECT count(*) FROM sync_outbox").Scan(&n) == nil && n == 0
	})
	waitForIdle()
	if got := h.Run(t, "sync", "auto", "off", "--json").Success(t); string(got.Data["auto"]) != `"off"` {
		t.Fatal(got)
	}
	if _, err = db.Exec("UPDATE sync_progress SET last_success_at=''"); err != nil {
		t.Fatal(err)
	}
	if auto() != inject(t, h) || count() != 1 {
		t.Fatal("disabled hook scheduled work")
	}
}

func TestSyncAutoRequiresConfiguration(t *testing.T) {
	h := testcli.New(t, binary)
	failure(t, h.Run(t, "sync", "auto", "on", "--json"), "sync-disabled")
	if got := h.Run(t, "context", "inject", "--auto-sync"); got.ExitCode != 0 || got.Stdout != "" {
		t.Fatal(got)
	}
	if _, err := os.Stat(h.DataDir); !os.IsNotExist(err) {
		t.Fatal("created uninitialized catalog")
	}
	h.Run(t, "init", "--json").Success(t)
	failure(t, h.Run(t, "sync", "auto", "on", "--json"), "sync-disabled")
}
