package app

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
)

const (
	trustPoll = 250 * time.Millisecond
	// trustPing bounds how long a watcher outlives a reader that went away
	// without a new request to notice it by.
	trustPing = 10 * time.Second
	// trustHandover lets another watcher take over from one that just ended.
	trustHandover = 4 * trustPoll
)

// Types of TrustEvent.
const (
	TrustRequest  = "request"
	TrustReady    = "ready"
	TrustResolved = "resolved"
	TrustPing     = "ping"
)

// TrustEvent is one line of trust watch --json.
//
// A request event carries a Lease or a Review. The same request appears again
// when its command asked again. A ready event follows the requests that were
// already pending. A resolved event names a request that is no longer pending;
// it has no Decision when nobody answered that request itself, for example
// because a time-limited grant for another command covers it. Pings only keep
// the stream alive.
type TrustEvent struct {
	Type      string         `json:"type"`
	Lease     *PendingLease  `json:"lease,omitempty"`
	Review    *PendingReview `json:"review,omitempty"`
	Token     string         `json:"token,omitempty"`
	RequestID string         `json:"requestId,omitempty"`
	Preview   string         `json:"preview,omitempty"`
	Decision  string         `json:"decision,omitempty"`
	Via       string         `json:"via,omitempty"`
}

// Key identifies the request an event is about.
func (e TrustEvent) Key() string {
	switch {
	case e.Lease != nil:
		return e.Lease.RequestID
	case e.Review != nil:
		return e.Review.Digest
	case e.RequestID != "":
		return e.RequestID
	}
	return e.Preview
}

// RequestedAt is when a request event's command last asked.
func (e TrustEvent) RequestedAt() string {
	if e.Lease != nil {
		return e.Lease.RequestedAt
	}
	if e.Review != nil {
		return e.Review.RequestedAt
	}
	return ""
}

// WatchTrust reports this device's approval requests until ctx ends or emit
// fails. While it runs, exec waits for an answer instead of failing at once.
func (a App) WatchTrust(ctx context.Context, emit func(TrustEvent) error) error {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return err
	}
	defer db.Close()
	var release func()
	defer func() {
		if release != nil {
			release()
		}
	}()
	type openRequest struct {
		event    TrustEvent
		decision int64 // The latest decision when the request appeared.
	}
	open := map[string]openRequest{}
	ready := false
	spoke := time.Now()
	send := func(e TrustEvent) error {
		spoke = time.Now()
		return emit(e)
	}
	round := func() error {
		// Of several watchers, one holds the lock and the others stand by.
		if release == nil {
			if release, err = a.announceWatch(ctx); err != nil {
				return err
			}
		}
		var latest int64
		if err := db.QueryRowContext(ctx, "SELECT COALESCE(max(id),0) FROM trust_decisions").Scan(&latest); err != nil {
			return err
		}
		pending, err := pendingTrust(ctx, db)
		if err != nil {
			return err
		}
		current := []TrustEvent{}
		for i := range pending.Leases {
			current = append(current, TrustEvent{Type: TrustRequest, Lease: &pending.Leases[i]})
		}
		for i := range pending.Reviews {
			current = append(current, TrustEvent{Type: TrustRequest, Review: &pending.Reviews[i]})
		}
		slices.SortStableFunc(current, func(x, y TrustEvent) int { return strings.Compare(x.RequestedAt(), y.RequestedAt()) })
		present := map[string]bool{}
		for _, e := range current {
			present[e.Key()] = true
		}
		for key, r := range open {
			if present[key] {
				continue
			}
			e, err := resolution(ctx, db, r.event, r.decision)
			if err != nil {
				return err
			}
			delete(open, key)
			if err := send(e); err != nil {
				return err
			}
		}
		for _, e := range current {
			known, ok := open[e.Key()]
			if ok && known.event.RequestedAt() == e.RequestedAt() {
				continue
			}
			if !ok {
				known.decision = latest
			}
			known.event = e
			open[e.Key()] = known
			if err := send(e); err != nil {
				return err
			}
		}
		if !ready {
			ready = true
			return send(TrustEvent{Type: TrustReady})
		}
		if time.Since(spoke) >= trustPing {
			return send(TrustEvent{Type: TrustPing})
		}
		return nil
	}
	tick := time.NewTicker(trustPoll)
	defer tick.Stop()
	for {
		if err := round(); err != nil && ctx.Err() == nil && Classify(err).Code != "store-busy" {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// resolution describes a request that is no longer pending, with the first
// answer to it since it appeared.
func resolution(ctx context.Context, db *sql.DB, request TrustEvent, after int64) (TrustEvent, error) {
	out := TrustEvent{Type: TrustResolved}
	subject := ""
	if request.Lease != nil {
		out.Token, out.RequestID = request.Lease.Token, request.Lease.RequestID
		subject = out.Token
	} else {
		out.Preview = request.Review.Digest
		subject = out.Preview
	}
	err := db.QueryRowContext(ctx, "SELECT decision,via FROM trust_decisions WHERE subject=? AND id>? ORDER BY id LIMIT 1", subject, after).Scan(&out.Decision, &out.Via)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return out, err
}

func (a App) watchLockPath() string {
	return filepath.Join(filepath.Dir(store.Path(a.DataDir)), "trust-watch.sqlite")
}

// announceWatch takes the lock that tells exec someone can answer. It returns
// nil when another watcher holds it. Like syncLock, a crash releases it. The
// lock is exclusive so that exec can test it by reading: readers never look
// like a watcher to one another.
func (a App) announceWatch(ctx context.Context) (func(), error) {
	db, err := sql.Open("sqlite", a.watchLockPath())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, "PRAGMA busy_timeout=0"); err == nil {
		_, err = db.ExecContext(ctx, "BEGIN EXCLUSIVE")
	}
	if err != nil {
		db.Close()
		if Classify(err).Code == "store-busy" {
			return nil, nil
		}
		return nil, err
	}
	return func() { db.ExecContext(context.Background(), "ROLLBACK"); db.Close() }, nil
}

// trustWatched reports whether a watcher is running.
func (a App) trustWatched(ctx context.Context) bool {
	if _, err := os.Stat(a.watchLockPath()); err != nil {
		return false
	}
	db, err := sql.Open("sqlite", a.watchLockPath())
	if err != nil {
		return false
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout=0"); err != nil {
		return false
	}
	var n int
	err = db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&n)
	return err != nil && Classify(err).Code == "store-busy"
}

// awaitAnswer waits for a person to answer the request that failure reports,
// while a watcher is running and until the deadline. It returns nil once
// answered reports an answer, and failure when none came.
func (a App) awaitAnswer(ctx context.Context, failure error, deadline time.Time, answered func() (bool, error)) error {
	switch Classify(failure).Code {
	case "approval-required", "trust-required", "execution-definition-changed":
	default:
		return failure
	}
	if a.ApprovalWait <= 0 || !a.trustWatched(ctx) {
		return failure
	}
	if a.OnApprovalWait != nil {
		a.OnApprovalWait(a.ApprovalWait)
	}
	watched := time.Now()
	tick := time.NewTicker(trustPoll)
	defer tick.Stop()
	for {
		done, err := answered()
		if ctx.Err() != nil {
			return Fail("interrupted", "execution was interrupted while waiting for approval")
		}
		if err != nil || done {
			return err
		}
		now := time.Now()
		if !now.Before(deadline) {
			late := *Classify(failure)
			late.Message += "; nobody answered in ctxferry trust watch within " + strconv.FormatFloat(a.ApprovalWait.Seconds(), 'f', -1, 64) + " seconds"
			return &late
		}
		if a.trustWatched(ctx) {
			watched = now
		} else if now.Sub(watched) > trustHandover {
			return failure
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
}

// reviewAnswered reports whether the plan's definition was enabled while exec
// waited. Another definition may have replaced it, which needs a new run.
func reviewAnswered(ctx context.Context, db *sql.DB, plan ExecPlan) (bool, error) {
	record, err := loadTrust(ctx, db, plan.device, plan.reviewed)
	if err != nil {
		return false, err
	}
	digest := plan.reviewed.Digest()
	if record != nil && record.digest == digest {
		return true, nil
	}
	var denied string
	err = db.QueryRowContext(ctx, "SELECT denied_at FROM pending_trust_reviews WHERE digest=?", digest).Scan(&denied)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, changedWhileWaiting()
	case err != nil:
		return false, err
	case denied != "":
		return false, reviewDenied(plan.reviewed)
	}
	return false, nil
}

// leaseAnswered reports whether the plan's confirm-each-run request is no
// longer pending. The caller then checks for a grant again.
func leaseAnswered(ctx context.Context, db *sql.DB, plan ExecPlan) (bool, error) {
	if plan.trustApplies {
		record, err := loadTrust(ctx, db, plan.device, plan.reviewed)
		if err != nil {
			return false, err
		}
		if record == nil || record.digest != plan.reviewed.Digest() {
			return false, changedWhileWaiting()
		}
	}
	var pending int
	err := db.QueryRowContext(ctx, "SELECT count(*) FROM trust_leases WHERE token=? AND granted_at='' AND denied_at=''", leaseToken(plan.device, plan)).Scan(&pending)
	return pending == 0, err
}

func changedWhileWaiting() error {
	return Fail("execution-definition-changed", "the execution definition changed while this command waited for approval; run it again")
}
