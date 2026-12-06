package app

import (
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// A document updated after delete reads it, but before delete holds the sync
// lock, is not removed.
func TestDeleteContextRechecksUnderTheLock(t *testing.T) {
	ctx := t.Context()
	a := App{DataDir: t.TempDir()}
	if _, err := a.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.BindProject(ctx, t.TempDir(), "shared"); err != nil {
		t.Fatal(err)
	}
	first := putShared(t, a, "runbook", "", "v1")
	release, err := a.syncOwner(ctx)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := a.DeleteContext(ctx, "shared", "", "runbook", "", first.Revision)
		done <- err
	}()
	time.Sleep(300 * time.Millisecond) // let delete read the document and wait for the lock
	// Another writer commits a newer revision in between.
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE records SET metadata=json_set(metadata,'$.revision','newer') WHERE id=?`, first.ID); err != nil {
		t.Fatal(err)
	}
	db.Close()
	release()
	if err := <-done; Classify(err).Code != "revision-conflict" {
		t.Fatalf("delete removed a newer revision: %v", err)
	}
	if body := contextBody(t, a, first.ID); body != "v1" {
		t.Fatalf("document lost: %q", body)
	}
}
