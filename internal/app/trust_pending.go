package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
)

type PendingTrust struct {
	Leases  []PendingLease  `json:"leases"`
	Reviews []PendingReview `json:"reviews"`
}

type PendingLease struct {
	Token       string `json:"token"`
	ProjectID   string `json:"projectId"`
	ProjectSlug string `json:"projectSlug"`
	LeaseRequest
	// RequestID stays the same while the command asks again and changes once
	// the request is answered. RequestedAt is when it was last asked.
	RequestID   string `json:"requestId"`
	RequestedAt string `json:"requestedAt"`
}

type PendingReview struct {
	Digest      string             `json:"digest"`
	ProjectID   string             `json:"projectId"`
	ProjectSlug string             `json:"projectSlug"`
	Variant     string             `json:"variant"`
	RepoScope   string             `json:"repoScope"`
	CheckoutDir string             `json:"checkoutDir"`
	State       string             `json:"state"`
	Definition  ReviewedDefinition `json:"definition"`
	Changes     []ExecutionChange  `json:"changes"`
	RequestedAt string             `json:"requestedAt"`
}

// PendingTrust reads only this device's unanswered requests from the last day,
// newest first.
func (a App) PendingTrust(ctx context.Context) (PendingTrust, error) {
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return PendingTrust{}, err
	}
	defer db.Close()
	return pendingTrust(ctx, db)
}

// PendingLease reads one unanswered command by its grant token.
func (a App) PendingLease(ctx context.Context, token string) (PendingLease, error) {
	pending, err := a.PendingTrust(ctx)
	if err != nil {
		return PendingLease{}, err
	}
	for _, l := range pending.Leases {
		if l.Token == token {
			return l, nil
		}
	}
	return PendingLease{}, Fail("lease-not-found", "no request with this token is waiting for an answer; run the command again, which names a current token if it still needs one")
}

func pendingTrust(ctx context.Context, db *sql.DB) (PendingTrust, error) {
	out := PendingTrust{Leases: []PendingLease{}, Reviews: []PendingReview{}}
	since := trustStamp(time.Now().Add(-requestLifetime))
	rows, err := db.QueryContext(ctx, `SELECT l.token,p.id,p.slug,l.request,l.request_id,l.requested_at FROM trust_leases l
 JOIN projects p ON p.id=l.project_id JOIN device d ON d.id=l.device_id WHERE l.granted_at='' AND l.denied_at='' AND l.scope_token<>'' AND l.requested_at>=? ORDER BY l.requested_at DESC`, since)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var r PendingLease
		var raw string
		if err := rows.Scan(&r.Token, &r.ProjectID, &r.ProjectSlug, &raw, &r.RequestID, &r.RequestedAt); err != nil {
			return out, err
		}
		if err := json.Unmarshal([]byte(raw), &r.LeaseRequest); err != nil {
			return out, err
		}
		out.Leases = append(out.Leases, r)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows, err = db.QueryContext(ctx, `SELECT r.digest,p.id,p.slug,r.variant,r.repo_scope,r.checkout_dir,r.state,r.definition,r.changes,r.requested_at
 FROM pending_trust_reviews r JOIN projects p ON p.id=r.project_id JOIN device d ON d.id=r.device_id
 WHERE r.denied_at='' AND r.requested_at>=? ORDER BY r.requested_at DESC`, since)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var r PendingReview
		var def, diff string
		if err := rows.Scan(&r.Digest, &r.ProjectID, &r.ProjectSlug, &r.Variant, &r.RepoScope, &r.CheckoutDir, &r.State, &def, &diff, &r.RequestedAt); err != nil {
			return out, err
		}
		if err := json.Unmarshal([]byte(def), &r.Definition); err != nil {
			return out, err
		}
		if err := json.Unmarshal([]byte(diff), &r.Changes); err != nil {
			return out, err
		}
		out.Reviews = append(out.Reviews, r)
	}
	return out, rows.Err()
}
