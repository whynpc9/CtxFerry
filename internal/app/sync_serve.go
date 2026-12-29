package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
)

const (
	syncPoll     = 200 * time.Millisecond
	syncQuiet    = time.Second
	syncMaxDelay = 5 * time.Second
	syncCatchup  = 30 * time.Second
)

type syncReceipt struct {
	Result SyncResult
	Error  *Error
}

// The driver lock elects one service or one-shot sync across remote I/O.
func (a App) syncDriver(ctx context.Context) (func(), error) {
	return a.syncLock(ctx, "sync-driver.sqlite", "0")
}

func (a App) Sync(ctx context.Context) (SyncResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return SyncResult{}, err
	}
	defer db.Close()

	var ticket int64
	if err := db.QueryRowContext(ctx, "UPDATE sync_progress SET requested=requested+1 RETURNING requested").Scan(&ticket); err != nil {
		return SyncResult{}, err
	}
	poll := time.NewTicker(syncPoll)
	defer poll.Stop()
	for {
		if result, done, err := completedSync(ctx, db, ticket); done || err != nil {
			return result, err
		}
		release, err := a.syncDriver(ctx)
		if err == nil {
			defer release()
			// The previous driver may have finished just before we took over.
			if result, done, err := completedSync(ctx, db, ticket); done || err != nil {
				return result, err
			}
			return a.runSync(ctx, db, syncWork{requested: true})
		}
		if Classify(err).Code != "sync-busy" {
			return SyncResult{}, err
		}
		select {
		case <-ctx.Done():
			return SyncResult{}, Fail("sync-busy", "stopped waiting for the local sync owner")
		case <-poll.C:
		}
	}
}

func completedSync(ctx context.Context, db *sql.DB, ticket int64) (SyncResult, bool, error) {
	var encoded string
	err := db.QueryRowContext(ctx, "SELECT receipt FROM sync_progress WHERE completed>=?", ticket).Scan(&encoded)
	if err == sql.ErrNoRows {
		return SyncResult{}, false, nil
	}
	if err != nil {
		return SyncResult{}, false, err
	}
	var receipt syncReceipt
	if err := json.Unmarshal([]byte(encoded), &receipt); err != nil {
		return SyncResult{}, false, err
	}
	if receipt.Error != nil {
		return receipt.Result, true, receipt.Error
	}
	return receipt.Result, true, nil
}

func (a App) runSync(ctx context.Context, db *sql.DB, work syncWork) (SyncResult, error) {
	var covered int64
	round := func(ctx context.Context) (SyncResult, error) {
		covered = 0
		return a.syncRound(ctx, db, work, &covered)
	}
	uploads := a.drainUploads(ctx, db)
	result, err := retrySync(ctx, round)
	result.Uploads = uploads
	if err == nil && result.State == "synced" {
		err = markSyncSuccess(ctx, db)
	}
	if err == nil {
		// A round may install auto-exec rules; enabled shims follow them. A
		// refresh failure leaves the round's result alone: shim status shows it.
		_ = a.RefreshShims(ctx)
	}
	if ctx.Err() != nil || covered == 0 {
		return result, err
	}
	receipt := syncReceipt{Result: result}
	if err != nil {
		receipt.Error = Classify(err)
	}
	encoded, encodeErr := json.Marshal(receipt)
	if encodeErr != nil {
		return result, encodeErr
	}
	if _, writeErr := db.ExecContext(ctx, "UPDATE sync_progress SET completed=?, receipt=? WHERE completed<?", covered, string(encoded), covered); writeErr != nil {
		return result, writeErr
	}
	return result, err
}

type syncWork struct {
	requested bool
	ready     bool
	outbox    string
}

func pendingSyncWork(ctx context.Context, db *sql.DB) (syncWork, error) {
	var work syncWork
	err := db.QueryRowContext(ctx, `
SELECT requested>completed,
       EXISTS (SELECT 1 FROM sync_state WHERE confirmed_head<>''),
       coalesce((SELECT group_concat(operation_id, '' ORDER BY id) FROM sync_outbox), '')
FROM sync_progress`).Scan(&work.requested, &work.ready, &work.outbox)
	return work, err
}

// ServeSync watches committed outbox changes and periodically catches up with
// remote edits. Startup also catches work queued while the service was stopped.
func (a App) ServeSync(ctx context.Context) error {
	return a.serveSync(ctx, false)
}

func (a App) SyncUntilIdle(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return a.serveSync(ctx, true)
}

// Test seam: runs after the idle driver observes an empty queue and before it
// releases the driver lock, matching the race window where a concurrent edit
// sees sync-busy and relies on the departing driver to publish it.
var beforeIdleExit = func() {}

func (a App) serveSync(ctx context.Context, untilIdle bool) error {
	release, err := a.syncDriver(ctx)
	if err != nil {
		if untilIdle && Classify(err).Code == "sync-busy" {
			return nil
		}
		return err
	}
	defer func() {
		if release != nil {
			release()
		}
	}()

	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return err
	}
	defer db.Close()
	poll := time.NewTicker(syncPoll)
	defer poll.Stop()
	var nextCatchup, changed, firstChange, quietSince time.Time
	var previous string
	var backoff time.Duration
	paused := false
	// Release the driver lock before the final queue check so any concurrent
	// writer or refresh that observed sync-busy has already committed its
	// outbox/request row before we re-read, and any later caller can acquire
	// the lock and start a replacement driver.
	tryIdleExit := func(onlyReady bool) (syncWork, bool, error) {
		beforeIdleExit()
		release()
		release = nil
		finalWork, err := pendingSyncWork(ctx, db)
		if err != nil {
			if ctx.Err() != nil {
				return syncWork{}, true, nil
			}
			return syncWork{}, false, err
		}
		hasWork := finalWork.outbox != "" || finalWork.requested
		if onlyReady {
			hasWork = finalWork.ready || finalWork.requested
		}
		if !hasWork {
			return syncWork{}, true, nil
		}
		reclaimed, err := a.syncDriver(ctx)
		if err != nil {
			if Classify(err).Code == "sync-busy" {
				return syncWork{}, true, nil
			}
			return syncWork{}, false, err
		}
		release = reclaimed
		return finalWork, false, nil
	}
	for ctx.Err() == nil {
		work, err := pendingSyncWork(ctx, db)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			return err
		}
		now := time.Now()
		if untilIdle {
			if !work.ready && !work.requested {
				nextWork, exit, err := tryIdleExit(true)
				if err != nil || exit {
					return err
				}
				work = nextWork
			}
			if work.outbox != "" || work.requested {
				quietSince = time.Time{}
			}
			if !quietSince.IsZero() && now.Sub(quietSince) >= 2*time.Second {
				nextWork, exit, err := tryIdleExit(false)
				if err != nil || exit {
					return err
				}
				work = nextWork
				quietSince = time.Time{}
			}
		}
		if work.outbox == "" {
			changed, firstChange = time.Time{}, time.Time{}
		} else if previous != work.outbox {
			if firstChange.IsZero() {
				firstChange = now
			}
			changed = now
		}
		previous = work.outbox
		coalesced := !changed.IsZero() && (now.Sub(changed) >= syncQuiet || now.Sub(firstChange) >= syncMaxDelay)
		// A scheduled catch-up yields to edits currently being coalesced.
		due := changed.IsZero() && !now.Before(nextCatchup)
		if backoff != 0 && now.Before(nextCatchup) {
			coalesced = false
		}
		if work.requested || (work.ready && !paused && (coalesced || due)) {
			result, err := a.runSync(ctx, db, work)
			changed, firstChange = time.Time{}, time.Time{}
			delay := syncCatchup
			var code string
			if err != nil {
				code = Classify(err).Code
			}
			switch code {
			case "":
				backoff, paused = 0, false
				if untilIdle {
					if result.State != "synced" {
						return nil
					}
					quietSince = time.Now()
				}
			case "offline", "git-error", "lease-rejected", "sync-busy", "store-busy", "push-pending":
				backoff = min(max(2*time.Second, 2*backoff), time.Minute)
				delay, paused = backoff, false
			case "sync-disabled", "initialization-required":
				backoff, paused = 0, false
			default:
				// Definitive failures need user action. Explicit sync can
				// resume the loop after credentials or data are repaired.
				paused = true
			}
			if untilIdle && (paused || code == "sync-disabled" || code == "initialization-required") {
				return nil
			}
			nextCatchup = time.Now().Add(delay)
		}
		select {
		case <-ctx.Done():
		case <-poll.C:
		}
	}
	return nil
}

// Edits can arrive during a scheduled catch-up fetch. Give that burst the
// same quiet window as edits observed by the poll loop, without blocking
// writers or fetching again. An explicit ticket bypasses the wait.
func (a App) lockFetchedRound(ctx context.Context, db *sql.DB, work syncWork) (func(), error) {
	start := time.Now()
	var changed time.Time
	for {
		release, err := a.syncOwner(ctx)
		if err != nil {
			if work.requested && Classify(err).Code == "sync-busy" && ctx.Err() == nil {
				continue
			}
			return nil, err
		}
		if work.requested || time.Since(start) >= syncMaxDelay {
			return release, nil
		}
		latest, err := pendingSyncWork(ctx, db)
		if err != nil {
			release()
			return nil, err
		}
		if latest.requested || latest.outbox == "" {
			return release, nil
		}
		if latest.outbox != work.outbox {
			changed = time.Now()
			work = latest
		}
		if changed.IsZero() || time.Since(changed) >= syncQuiet {
			return release, nil
		}
		release()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(syncPoll):
		}
	}
}
