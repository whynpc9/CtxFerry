package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
)

const (
	decisionOnce   = "once"
	decisionTTL    = "ttl"
	decisionEnable = "enable"
	decisionDeny   = "deny"

	decisionRetention = 30 * 24 * time.Hour
	decisionLogLimit  = 100
)

// surfaceExecPrompt names exec's own confirmation on a terminal.
const surfaceExecPrompt = "exec-prompt"

// TrustDecision is one answered request. Via names the surface the answer
// came through, which is all CtxFerry can observe: a host may answer on the
// user's behalf (ADR 0007).
type TrustDecision struct {
	DecidedAt   string `json:"decidedAt"`
	Decision    string `json:"decision"`
	Via         string `json:"via"`
	ProjectID   string `json:"projectId"`
	ProjectSlug string `json:"projectSlug,omitempty"`
	Variant     string `json:"variant"`
	RepoScope   string `json:"repoScope"`
	// Token and Request describe a confirm-each-run decision, Preview one
	// about persistent trust.
	Token     string        `json:"token,omitempty"`
	Preview   string        `json:"preview,omitempty"`
	Request   *LeaseRequest `json:"request,omitempty"`
	ExpiresAt string        `json:"expiresAt,omitempty"`
}

type TrustLog struct {
	Decisions []TrustDecision `json:"decisions"`
}

// recordDecision logs an answer in the transaction that applies it, and drops
// entries past the retention period.
func recordDecision(ctx context.Context, c *sql.Conn, device string, d TrustDecision) error {
	at := time.Now()
	subject, request := d.Token, ""
	if d.Request != nil {
		raw, err := json.Marshal(d.Request)
		if err != nil {
			return err
		}
		request = string(raw)
	}
	if subject == "" {
		subject = d.Preview
	}
	if _, err := c.ExecContext(ctx, `INSERT INTO trust_decisions(device_id,project_id,variant,repo_scope,subject,decision,via,expires_at,request,decided_at)
 VALUES(?,?,?,?,?,?,?,?,?,?)`, device, d.ProjectID, d.Variant, d.RepoScope, subject, d.Decision, d.Via, d.ExpiresAt, request, trustStamp(at)); err != nil {
		return err
	}
	_, err := c.ExecContext(ctx, "DELETE FROM trust_decisions WHERE decided_at<?", trustStamp(at.Add(-decisionRetention)))
	return err
}

// recordPrompt logs the answer to exec's own prompt. The person at the
// terminal can simply run the command again, so a denial blocks nothing.
func recordPrompt(ctx context.Context, db *sql.DB, plan ExecPlan, approved bool) error {
	request, decision := plan.leaseRequest(), decisionDeny
	if approved {
		decision = decisionOnce
	}
	return store.Write(ctx, db, func(c *sql.Conn) error {
		return recordDecision(ctx, c, plan.device, TrustDecision{Decision: decision, Via: surfaceExecPrompt, ProjectID: plan.reviewed.ProjectID,
			Variant: request.Variant, RepoScope: request.RepoScope, Token: leaseToken(plan.device, plan), Request: &request})
	})
}

// TrustLog reads this device's latest approval decisions, newest first.
func (a App) TrustLog(ctx context.Context) (TrustLog, error) {
	out := TrustLog{Decisions: []TrustDecision{}}
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return out, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT t.decided_at,t.decision,t.via,t.project_id,COALESCE(p.slug,''),t.variant,t.repo_scope,t.subject,t.request,t.expires_at
 FROM trust_decisions t JOIN device d ON d.id=t.device_id LEFT JOIN projects p ON p.id=t.project_id
 WHERE t.decided_at>=? ORDER BY t.id DESC LIMIT ?`, trustStamp(time.Now().Add(-decisionRetention)), decisionLogLimit)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var d TrustDecision
		var subject, request string
		if err := rows.Scan(&d.DecidedAt, &d.Decision, &d.Via, &d.ProjectID, &d.ProjectSlug, &d.Variant, &d.RepoScope, &subject, &request, &d.ExpiresAt); err != nil {
			return out, err
		}
		if request == "" {
			d.Preview = subject
		} else {
			d.Token = subject
			if err := json.Unmarshal([]byte(request), &d.Request); err != nil {
				return out, err
			}
		}
		out.Decisions = append(out.Decisions, d)
	}
	return out, rows.Err()
}
