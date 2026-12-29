package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/whynpc9/CtxFerry/internal/platform"
	"github.com/whynpc9/CtxFerry/internal/store"
)

const autoSyncHint = "Run ctxferry sync auto on to sync shared edits and refresh context on this device."

func markSyncSuccess(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}) error {
	_, err := db.ExecContext(ctx, "UPDATE sync_progress SET last_success_at=?", now())
	return err
}

func syncPaused(state string) bool {
	switch state {
	case "", "disabled", "enabled", "synced", "pending", "offline", "git-error", "sync-busy", "store-busy", "push-pending", "lease-rejected", "conflict":
		return false
	}
	return true
}

// SyncAuto changes only this device's preference, independently of the OS service.
func (a App) SyncAuto(ctx context.Context, mode string) (SyncResult, error) {
	r := SyncResult{Auto: "off", State: "disabled"}
	if mode != "status" && mode != "on" && mode != "off" {
		return r, Fail("usage", "sync auto takes on, off or status")
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil && !errors.Is(err, store.ErrNotInitialized) {
		return r, err
	}
	if db != nil {
		defer db.Close()
		if mode != "status" {
			if _, err := db.ExecContext(ctx, "UPDATE sync_config SET auto=?", mode == "on"); err != nil {
				return r, err
			}
		}
		status, err := readSyncStatus(ctx, db)
		if err == nil {
			r = status
		} else if Classify(err).Code != "sync-disabled" {
			return r, err
		}
	}
	if mode == "on" && r.Config == nil {
		return r, Fail("sync-disabled", "configure sync on this device first")
	}
	service := platform.SyncServiceStatus(ctx, a.DataDir)
	r.Service = &service
	if mode == "off" && (service.Installed || service.Running) {
		r.Hint = "The OS sync service is still installed. Run ctxferry sync uninstall-service to remove it."
	}
	return r, nil
}

type autoSyncState struct {
	lastSuccess, outcome string
	conflict             bool
}

// Opening read-only first keeps unconfigured hooks offline and migration-free.
func (a App) autoState(ctx context.Context) (autoSyncState, bool) {
	var s autoSyncState
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return s, false
	}
	defer db.Close()
	err = db.QueryRowContext(ctx, `SELECT last_success_at,outcome,EXISTS(SELECT 1 FROM sync_conflicts WHERE active=1)
 FROM sync_progress,sync_state,sync_config WHERE auto=1 AND confirmed_head<>''`).Scan(&s.lastSuccess, &s.outcome, &s.conflict)
	return s, err == nil
}

// KickAutoSync is best effort. The outbox survives a failed launch.
func (a App) KickAutoSync(ctx context.Context, start func() error) {
	if state, ok := a.autoState(ctx); ok && !syncPaused(state.outcome) {
		_ = a.startSyncDriver(ctx, start)
	}
}

// The child elects itself again, closing the race between probe and start.
func (a App) startSyncDriver(ctx context.Context, start func() error) error {
	release, err := a.syncDriver(ctx)
	if err != nil {
		if Classify(err).Code == "sync-busy" {
			return nil
		}
		return err
	}
	release()
	return start()
}

func (a App) InjectContextAutoSync(ctx context.Context, cwd string, start func() error) (ContextInjection, error) {
	reason := a.refreshContext(ctx, start)
	warning := ""
	if reason != "" {
		warning = "- Sync: catalog may be stale (" + reason + ") — run `ctxferry sync status`"
	}
	return a.injectContext(ctx, cwd, warning)
}

// Bound only the wait for a receipt. The driver owns its own context.
func (a App) refreshContext(ctx context.Context, start func() error) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	state, ok := a.autoState(ctx)
	if !ok {
		return ""
	}
	if state.conflict || state.outcome == "conflict" {
		return "conflict"
	}
	if syncPaused(state.outcome) {
		return "paused"
	}
	if stamp, err := time.Parse(time.RFC3339Nano, state.lastSuccess); err == nil {
		if age := time.Since(stamp); age >= 0 && age < syncCatchup {
			if state.outcome == "offline" {
				return "offline"
			}
			return ""
		}
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return "unavailable"
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, "PRAGMA busy_timeout=250"); err != nil {
		return "busy"
	}
	var ticket int64
	err = db.QueryRowContext(ctx, `UPDATE sync_progress SET requested=requested+1
 WHERE EXISTS(SELECT 1 FROM sync_config WHERE auto=1) RETURNING requested`).Scan(&ticket)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	if err != nil {
		return "busy"
	}
	if err = a.startSyncDriver(ctx, start); err != nil {
		return "could not start sync"
	}
	poll := time.NewTicker(syncPoll)
	defer poll.Stop()
	for {
		result, done, err := completedSync(ctx, db, ticket)
		if ctx.Err() != nil {
			return "timed out"
		}
		if err != nil {
			if Classify(err).Code == "offline" {
				return "offline"
			}
			return "sync failed"
		}
		if done {
			if result.State == "synced" {
				return ""
			}
			if result.State == "conflict" {
				return "conflict"
			}
			return "pending"
		}
		select {
		case <-ctx.Done():
			return "timed out"
		case <-poll.C:
		}
	}
}
