package app

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/store"
)

func TestSharedChangeRunsUnlockedOnlyAfterSharedCommit(t *testing.T) {
	a := publishWorkspace(t, newMemoryRemote())
	ctx := t.Context()
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	calls := 0
	a.OnSharedChange = func() {
		calls++
		release, err := a.syncLock(ctx, "sync-owner.sqlite", "0")
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		var n int
		if err := db.QueryRow("SELECT count(*) FROM sync_outbox").Scan(&n); err != nil || n == 0 {
			t.Fatal(n, err)
		}
	}
	putShared(t, a, "new", "", "body")
	if err := a.mutateCatalog(ctx, db, func(*sql.Conn) (bool, error) { return false, nil }); err != nil {
		t.Fatal(err)
	}
	if err := a.mutateCatalog(ctx, db, func(*sql.Conn) (bool, error) { return true, Fail("fixture", "abort") }); err == nil {
		t.Fatal("expected rollback")
	}
	if calls != 1 {
		t.Fatalf("notifications=%d", calls)
	}
}

func TestAutoRefreshRendersAfterReceiptAndWarnsOnFailure(t *testing.T) {
	remote := newMemoryRemote()
	a, b := publishWorkspace(t, remote), joinWorkspace(t, remote)
	ctx, dir := t.Context(), t.TempDir()
	if _, err := b.BindProjectWith(ctx, dir, "", "shared", ""); err != nil {
		t.Fatal(err)
	}
	putShared(t, a, "runbook", "", "new body")
	if _, err := a.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, b.DataDir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, ok := b.autoState(ctx)
	if ok || s.lastSuccess != "" {
		t.Fatal("join enabled auto-sync")
	}
	if _, err := db.Exec("UPDATE sync_config SET auto=1"); err != nil {
		t.Fatal(err)
	}
	if s, ok = b.autoState(ctx); !ok || s.lastSuccess == "" {
		t.Fatal("missing join timestamp")
	}
	if _, err := db.Exec("UPDATE sync_progress SET last_success_at=''"); err != nil {
		t.Fatal(err)
	}
	first, err := b.InjectContextAutoSync(ctx, dir, func() error { _, err := b.Sync(ctx); return err })
	if err != nil || !strings.Contains(first.Markdown, "`runbook`") || strings.Contains(first.Markdown, "may be stale") {
		t.Fatal(err, first.Markdown)
	}
	for _, state := range []string{"offline", "auth-required", "conflict"} {
		if _, err := db.Exec("UPDATE sync_state SET outcome=?", state); err != nil {
			t.Fatal(err)
		}
		got, err := b.InjectContextAutoSync(ctx, dir, func() error { t.Fatal("fresh catalog started a driver"); return nil })
		if err != nil || !strings.Contains(got.Markdown, "`runbook`") || strings.Count(got.Markdown, "- Sync: catalog may be stale") != 1 {
			t.Fatal(state, err, got.Markdown)
		}
	}
}

func TestIdleDriverShutdownPublishesConcurrentEdit(t *testing.T) {
	remote := newMemoryRemote()
	a, b := publishWorkspace(t, remote), joinWorkspace(t, remote)
	ctx := t.Context()
	if _, err := a.SyncAuto(ctx, "on"); err != nil {
		t.Fatal(err)
	}
	replacements := 0
	a.OnSharedChange = func() {
		a.KickAutoSync(ctx, func() error {
			replacements++
			return nil
		})
	}
	injected := false
	prev := beforeIdleExit
	beforeIdleExit = func() {
		if injected {
			return
		}
		injected = true
		putShared(t, a, "late-edit", "", "arrived during idle shutdown")
	}
	t.Cleanup(func() { beforeIdleExit = prev })

	if err := a.SyncUntilIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if !injected {
		t.Fatal("beforeIdleExit did not run")
	}
	if replacements != 0 {
		t.Fatalf("replacement drivers=%d, want 0 while departing driver held lock", replacements)
	}
	if _, err := b.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	doc, err := b.GetContext(ctx, "shared", "", "late-edit", "project")
	if err != nil || doc.Document == nil || doc.Document.Body == nil || *doc.Document.Body != "arrived during idle shutdown" {
		t.Fatalf("peer missed concurrent edit: %+v %v", doc, err)
	}
}
