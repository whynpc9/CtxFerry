package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// trustFormat versions the reviewed field set. Adding a reviewed field changes
// every digest, so devices review again rather than trusting unseen fields.
const trustFormat = "ctxferry-execution-trust-v3"

// ReviewedDefinition is what a device reviews before a Project (or one of its
// variants) may deliver secrets in a repository: the effective env templates,
// the bindings they reference, and every persistent binding of the Project
// (so exec --use can attach any reviewed one). Secret values are never part
// of it.
type ReviewedDefinition struct {
	Format    string            `json:"format"`
	ProjectID string            `json:"projectId"`
	Variant   string            `json:"variant,omitempty"`
	RepoScope string            `json:"repoScope"`
	Subdir    string            `json:"subdir"`
	Env       map[string]string `json:"env"`
	// AutoExec is omitted when empty, so definitions without rules keep the
	// digests they had before ADR 0004.
	AutoExec []string          `json:"autoExec,omitempty"`
	Bindings []ReviewedBinding `json:"bindings"`
}

type ReviewedBinding struct {
	ID              string           `json:"id"`
	Ref             string           `json:"ref"`
	ResourceID      string           `json:"resourceId"`
	TrustMode       string           `json:"trustMode"`
	ProviderProfile provider.Profile `json:"providerProfile"`
	Locator         provider.Locator `json:"locator"`
}

func reviewedBinding(b SecretBinding) ReviewedBinding {
	return ReviewedBinding{ID: b.ID, Ref: b.Ref(), ResourceID: b.ResourceID, TrustMode: b.TrustMode, ProviderProfile: b.ProviderProfile, Locator: b.Locator}
}

// Digest identifies a reviewed definition. It is also the preview token that
// enabling may present, so a definition that changed after the preview is
// never enabled by mistake. The display-only binding refs are excluded.
func (r ReviewedDefinition) Digest() string {
	r.Bindings = slices.Clone(r.Bindings)
	for i := range r.Bindings {
		r.Bindings[i].Ref = ""
	}
	raw, err := json.Marshal(r)
	if err != nil {
		panic(err) // Plain strings, maps and slices always encode.
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ExecutionChange is one reviewed field whose current value differs from the
// enabled one. Values are JSON and never contain secret values.
type ExecutionChange struct {
	Field   string          `json:"field"`
	Enabled json.RawMessage `json:"enabled,omitempty"`
	Current json.RawMessage `json:"current,omitempty"`
}

// ExecutionReview is trust preview and trust enable for one Project (or
// variant) and repository scope on this device.
type ExecutionReview struct {
	Variant   string `json:"variant,omitempty"`
	RepoScope string `json:"repoScope"`
	// State is enabled, not-enabled, execution-definition-changed or
	// not-required (nothing delivers secrets).
	State      string              `json:"state"`
	Preview    string              `json:"preview,omitempty"`
	Definition *ReviewedDefinition `json:"definition,omitempty"`
	Enabled    *ReviewedDefinition `json:"enabled,omitempty"`
	EnabledAt  string              `json:"enabledAt,omitempty"`
	Changes    []ExecutionChange   `json:"changes"`
}

type trustRecord struct {
	digest, enabledAt string
	definition        ReviewedDefinition
}

// loadTrust reads the approval of one Project and variant ("" for the base
// env) in a repository on this device. Projects sharing one clone (a
// monorepo) keep separate approvals.
func loadTrust(ctx context.Context, q rowQuerier, device string, r ReviewedDefinition) (*trustRecord, error) {
	var out trustRecord
	var raw string
	err := q.QueryRowContext(ctx, `SELECT digest,definition,enabled_at FROM execution_trust WHERE device_id=? AND project_id=? AND variant=? AND repo_scope=?`,
		device, r.ProjectID, r.Variant, r.RepoScope).Scan(&out.digest, &raw, &out.enabledAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal([]byte(raw), &out.definition) != nil {
		out.definition = ReviewedDefinition{} // An unreadable record reads as changed.
	}
	return &out, nil
}

// trustStamp uses a fixed-width UTC timestamp so approvals order as text.
func trustStamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000000Z") }

// executionChanges lists reviewed fields that differ.
func executionChanges(enabled, current ReviewedDefinition) []ExecutionChange {
	flat := func(r ReviewedDefinition) map[string]any {
		m := map[string]any{"format": r.Format, "projectId": r.ProjectID, "variant": r.Variant, "repoScope": r.RepoScope, "subdir": r.Subdir}
		for k, v := range r.Env {
			m["env."+k] = v
		}
		for _, rule := range r.AutoExec {
			m["autoExec."+rule] = rule
		}
		for _, b := range r.Bindings {
			m["bindings."+b.ID] = ReviewedBinding{ID: b.ID, ResourceID: b.ResourceID, TrustMode: b.TrustMode, ProviderProfile: b.ProviderProfile, Locator: b.Locator}
		}
		return m
	}
	a, b := flat(enabled), flat(current)
	keys := []string{}
	for k := range a {
		keys = append(keys, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	out := []ExecutionChange{}
	for _, k := range keys {
		var before, after json.RawMessage
		if v, ok := a[k]; ok {
			before, _ = json.Marshal(v)
		}
		if v, ok := b[k]; ok {
			after, _ = json.Marshal(v)
		}
		if string(before) != string(after) {
			out = append(out, ExecutionChange{Field: k, Enabled: before, Current: after})
		}
	}
	return out
}

// trustFailure explains why a reviewed definition is not enabled here.
func trustFailure(current ReviewedDefinition, record *trustRecord) error {
	details := map[string]any{"variant": current.Variant, "repoScope": current.RepoScope, "state": "not-enabled", "preview": current.Digest()}
	if record == nil {
		return &Error{Code: "trust-required", Message: "secret delivery for this Project" + variantPhrase(current.Variant) + " is not enabled in this repository on this device; review it with ctxferry trust preview" + variantFlag(current.Variant) + ", then ctxferry trust enable" + variantFlag(current.Variant) + " (preview " + current.Digest() + ")", Details: details}
	}
	details["state"] = "execution-definition-changed"
	fields := []string{}
	for _, change := range executionChanges(record.definition, current) {
		fields = append(fields, change.Field)
	}
	details["changedFields"] = fields
	return &Error{Code: "execution-definition-changed", Message: "the execution definition of this Project" + variantPhrase(current.Variant) + " changed since it was enabled on this device; review it with ctxferry trust preview" + variantFlag(current.Variant) + " (preview " + current.Digest() + ")", Details: details}
}

func variantPhrase(variant string) string {
	if variant == "" {
		return ""
	}
	return " (variant " + variant + ")"
}

func variantFlag(variant string) string {
	if variant == "" {
		return ""
	}
	return " --variant " + variant
}

// PreviewTrust shows the definition exec would deliver secrets under, compared
// with what this device enabled.
func (a App) PreviewTrust(ctx context.Context, selector, cwd, variant string) (ExecutionReview, error) {
	plan, err := a.prepareExec(ctx, ExecRequest{Project: selector, CWD: cwd, Variant: variant}, nil)
	if err != nil {
		return ExecutionReview{}, err
	}
	return a.review(ctx, plan)
}

func (a App) review(ctx context.Context, plan ExecPlan) (ExecutionReview, error) {
	current := plan.reviewed
	review := ExecutionReview{Variant: current.Variant, RepoScope: current.RepoScope, Changes: []ExecutionChange{}}
	if !plan.trustApplies {
		review.State = "not-required"
		return review, nil
	}
	review.Definition, review.Preview = &current, current.Digest()
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return review, err
	}
	defer db.Close()
	record, err := loadTrust(ctx, db, plan.device, current)
	if err != nil {
		return review, err
	}
	switch {
	case record == nil:
		review.State = "not-enabled"
	case record.digest == review.Preview:
		review.State, review.EnabledAt = "enabled", record.enabledAt
	default:
		review.State, review.EnabledAt = "execution-definition-changed", record.enabledAt
		review.Enabled = &record.definition
		review.Changes = executionChanges(record.definition, current)
	}
	return review, nil
}

// Test seams: enableDiscovered runs after discovery and before the write lock
// is taken, enableLocked once it is held.
var enableDiscovered, enableLocked = func() {}, func() {}

// EnableTrust enables the current definition on this device. With a preview
// token it is refused (preview-stale) unless the definition is unchanged. The
// definition is prepared again while the store write lock is held, so no
// catalog change can commit between the check and the stored approval.
func (a App) EnableTrust(ctx context.Context, selector, cwd, variant, preview string) (ExecutionReview, error) {
	discovered, err := a.prepareExec(ctx, ExecRequest{Project: selector, CWD: cwd, Variant: variant}, nil)
	if err != nil {
		return ExecutionReview{}, err
	}
	if !discovered.trustApplies {
		return ExecutionReview{}, Fail("trust-not-required", "nothing in this Project delivers secrets; exec runs without enabling")
	}
	stale := Fail("preview-stale", "the execution definition differs from the preview; preview it again")
	if preview != "" && discovered.reviewed.Digest() != preview {
		return ExecutionReview{}, stale
	}
	enableDiscovered()
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return ExecutionReview{}, err
	}
	defer db.Close()
	var out ExecutionReview
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		enableLocked()
		plan, err := prepareExecAt(ctx, c, discovered.request, discovered.location)
		if err != nil {
			return err
		}
		current := plan.reviewed
		digest := current.Digest()
		if digest != discovered.reviewed.Digest() || preview != "" && digest != preview {
			return stale
		}
		raw, err := json.Marshal(current)
		if err != nil {
			return err
		}
		stamp := trustStamp(time.Now())
		if _, err := c.ExecContext(ctx, `INSERT INTO execution_trust VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(device_id,project_id,variant,repo_scope) DO UPDATE SET digest=excluded.digest,definition=excluded.definition,enabled_at=excluded.enabled_at`,
			plan.device, current.ProjectID, current.Variant, current.RepoScope, digest, string(raw), stamp); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, `DELETE FROM pending_trust_reviews WHERE device_id=? AND project_id=? AND variant=? AND repo_scope=? AND (digest=? OR denied_at='')`,
			plan.device, current.ProjectID, current.Variant, current.RepoScope, digest); err != nil {
			return err
		}
		if err := recordDecision(ctx, c, plan.device, TrustDecision{Decision: decisionEnable, Via: a.Surface, ProjectID: current.ProjectID,
			Variant: current.Variant, RepoScope: current.RepoScope, Preview: digest}); err != nil {
			return err
		}
		out = ExecutionReview{Variant: current.Variant, RepoScope: current.RepoScope, State: "enabled", Preview: digest,
			Definition: &current, EnabledAt: stamp, Changes: []ExecutionChange{}}
		return nil
	})
	return out, err
}

// requireTrust checks the persistent approval of a plan that delivers secrets.
func requireTrust(ctx context.Context, db *sql.DB, plan ExecPlan) error {
	var pending error
	err := store.Write(ctx, db, func(c *sql.Conn) error {
		current := plan.reviewed
		record, err := loadTrust(ctx, c, plan.device, current)
		if err != nil {
			return err
		}
		digest := current.Digest()
		if record != nil && record.digest == digest {
			return nil
		}
		state := "trust-required"
		changes := []ExecutionChange{}
		if record != nil {
			state = "execution-definition-changed"
			changes = executionChanges(record.definition, current)
		}
		now := time.Now()
		var denied string
		if err := c.QueryRowContext(ctx, "SELECT denied_at FROM pending_trust_reviews WHERE digest=?", digest).Scan(&denied); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if deniedRecently(denied, now) {
			return reviewDenied(current)
		}
		if err := pruneRequests(ctx, c, now); err != nil {
			return err
		}
		// Only the current definition can be enabled, so it replaces the
		// request for an earlier one. A denial stays in force.
		if _, err := c.ExecContext(ctx, `DELETE FROM pending_trust_reviews WHERE device_id=? AND project_id=? AND variant=? AND repo_scope=? AND digest<>? AND denied_at=''`,
			plan.device, current.ProjectID, current.Variant, current.RepoScope, digest); err != nil {
			return err
		}
		definition, _ := json.Marshal(current)
		diff, _ := json.Marshal(changes)
		pending = trustFailure(current, record)
		_, err = c.ExecContext(ctx, `INSERT OR REPLACE INTO pending_trust_reviews
 (digest,device_id,project_id,variant,repo_scope,checkout_dir,state,definition,changes,requested_at)
 VALUES(?,?,?,?,?,?,?,?,?,?)`, digest, plan.device, current.ProjectID, current.Variant, current.RepoScope, plan.Checkout.Root, state, string(definition), string(diff), trustStamp(now))
		return err
	})
	if err != nil {
		return err
	}
	return pending
}

const (
	// denialPeriod is how long a denied request is refused before asking again.
	denialPeriod = 2 * time.Minute
	// requestLifetime is how long an unanswered request stays listed.
	requestLifetime = 24 * time.Hour
)

func deniedRecently(stamp string, now time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, stamp)
	return err == nil && !at.After(now) && now.Sub(at) < denialPeriod
}

func denialFailure(what, approve string) error {
	return Fail("approval-denied", what+" was denied on this device; do not retry it. To approve it after all, a human can run: "+approve)
}

func reviewDenied(r ReviewedDefinition) error {
	return denialFailure("enabling secret delivery", "ctxferry trust enable"+variantFlag(r.Variant)+" --preview "+r.Digest())
}

// pruneRequests drops old requests, except those whose grant or denial is
// recent enough to matter.
func pruneRequests(ctx context.Context, c *sql.Conn, now time.Time) error {
	cutoff := trustStamp(now.Add(-requestLifetime))
	if _, err := c.ExecContext(ctx, "DELETE FROM trust_leases WHERE requested_at<? AND denied_at<? AND (granted_at='' OR expires_at<?)", cutoff, cutoff, cutoff); err != nil {
		return err
	}
	_, err := c.ExecContext(ctx, "DELETE FROM pending_trust_reviews WHERE requested_at<? AND denied_at<?", cutoff, cutoff)
	return err
}

func commandDigest(dir string, command []string) string {
	return digest([]byte(dir + "\x00" + strings.Join(command, "\x00")))
}

// MaxLeaseTTL bounds a trust grant.
const MaxLeaseTTL = time.Hour

// LeaseRequest is what a human approves with trust grant: the confirm-each-run
// bindings an execution needs, in which repository and variant.
type LeaseRequest struct {
	Dir       string            `json:"dir"`
	Variant   string            `json:"variant"`
	RepoScope string            `json:"repoScope"`
	Command   []string          `json:"command"`
	Bindings  []ReviewedBinding `json:"bindings"`
}

type LeaseReceipt struct {
	Token     string       `json:"token"`
	Request   LeaseRequest `json:"request"`
	GrantedAt string       `json:"grantedAt"`
	ExpiresAt string       `json:"expiresAt"`
	// Uses is the number of executions left, or -1 for any number until expiry.
	Uses int `json:"uses"`
}

// leaseScopeToken identifies the confirm-each-run bindings and execution
// definition for TTL grants (which cover any command until expiry).
func leaseScopeToken(device string, plan ExecPlan) string {
	h := sha256.New()
	for _, part := range []string{trustFormat, device, plan.reviewed.ProjectID, plan.reviewed.Variant, plan.reviewed.RepoScope, plan.reviewed.Digest()} {
		h.Write([]byte(part + "\x00"))
	}
	for _, b := range plan.confirm {
		h.Write([]byte(b.ID + "@" + b.Revision + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// leaseToken identifies one pending or one-run approval for a specific
// directory and argv so an unapproved command never overwrites another
// command's unused one-run grant.
func leaseToken(device string, plan ExecPlan) string {
	h := sha256.New()
	h.Write([]byte(leaseScopeToken(device, plan) + "\x00"))
	h.Write([]byte(commandDigest(plan.Dir, plan.Command()) + "\x00"))
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func (a App) spendLease(ctx context.Context, plan ExecPlan) error {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return err
	}
	defer db.Close()
	return checkLease(ctx, db, plan, true)
}

func checkLease(ctx context.Context, db *sql.DB, plan ExecPlan, spend bool) error {
	// Commit the recorded request even when it still awaits approval, so a
	// human can grant its token.
	var pending error
	err := store.Write(ctx, db, func(c *sql.Conn) error {
		err := validateLease(ctx, c, plan, spend)
		if e, ok := err.(*Error); ok && e.Code == "approval-required" {
			pending = err
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	return pending
}

// validateLease checks or spends one use of an active grant for the plan's
// confirm-each-run bindings. Without one it records the request and fails
// with approval-required, naming the token a human grants. A request denied
// moments ago is not recorded again and fails with approval-denied.
func validateLease(ctx context.Context, c *sql.Conn, plan ExecPlan, spend bool) error {
	scope := leaseScopeToken(plan.device, plan)
	token := leaseToken(plan.device, plan)
	wantCmd := commandDigest(plan.Dir, plan.Command())
	nowTime := time.Now()

	// 1. Check any active time-limited (TTL) grant covering this binding scope.
	rows, err := c.QueryContext(ctx, "SELECT expires_at FROM trust_leases WHERE (token=? OR scope_token=?) AND granted_at<>'' AND remaining<0", scope, scope)
	if err != nil {
		return err
	}
	var ttlActive bool
	for rows.Next() {
		var expiresAt string
		if err := rows.Scan(&expiresAt); err != nil {
			rows.Close()
			return err
		}
		if expiry, e := time.Parse(time.RFC3339Nano, expiresAt); e == nil && nowTime.Before(expiry) {
			ttlActive = true
			break
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if ttlActive {
		return nil
	}

	// 2. Check an active one-run grant for this exact command (or a migrated
	// pre-v19 scope row with empty command_digest).
	for _, candidate := range []struct {
		key      string
		allowAny bool
	}{{token, false}, {scope, true}} {
		var grantedAt, expiresAt, command string
		var remaining int
		err := c.QueryRowContext(ctx, "SELECT granted_at,expires_at,remaining,command_digest FROM trust_leases WHERE token=?", candidate.key).Scan(&grantedAt, &expiresAt, &remaining, &command)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		cmdOK := command == wantCmd || command == ""
		if candidate.allowAny {
			cmdOK = command == ""
		}
		if grantedAt != "" && remaining > 0 && cmdOK {
			if expiry, e := time.Parse(time.RFC3339Nano, expiresAt); e == nil && nowTime.Before(expiry) {
				if spend {
					_, err := c.ExecContext(ctx, "UPDATE trust_leases SET remaining=remaining-1 WHERE token=?", candidate.key)
					return err
				}
				return nil
			}
		}
	}

	// 3. Record this command's own pending request without disturbing other
	// commands' unused one-run grants. Asking again keeps an unanswered
	// request's ID, so a person can still answer the one they are reading.
	var denied string
	if err := c.QueryRowContext(ctx, "SELECT denied_at FROM trust_leases WHERE token=?", token).Scan(&denied); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if deniedRecently(denied, nowTime) {
		return denialFailure("this confirm-each-run command", "ctxferry trust grant "+token)
	}
	if err := pruneRequests(ctx, c, nowTime); err != nil {
		return err
	}
	request := plan.leaseRequest()
	raw, _ := json.Marshal(request)
	if _, err := c.ExecContext(ctx, `INSERT INTO trust_leases(token,device_id,project_id,variant,repo_scope,request,requested_at,scope_token,request_id) VALUES(?,?,?,?,?,?,?,?,lower(hex(randomblob(16))))
		ON CONFLICT(token) DO UPDATE SET request_id=CASE WHEN granted_at='' AND denied_at='' THEN request_id ELSE excluded.request_id END,
		request=excluded.request,requested_at=excluded.requested_at,granted_at='',denied_at='',expires_at='',remaining=0,command_digest='',scope_token=excluded.scope_token`,
		token, plan.device, plan.reviewed.ProjectID, plan.reviewed.Variant, plan.reviewed.RepoScope, string(raw), trustStamp(nowTime), scope); err != nil {
		return err
	}
	refs := []string{}
	for _, b := range request.Bindings {
		refs = append(refs, b.Ref)
	}
	return &Error{Code: "approval-required", Message: "this command uses confirm-each-run secrets (" + strings.Join(refs, ", ") +
		"); ask a human to run: ctxferry trust grant " + token + " [--ttl <duration>]",
		Details: map[string]any{"token": token, "request": request}}
}

// GrantLease approves a recorded request for one execution or, with a TTL,
// any number of executions until it expires (at most one hour).
func (a App) GrantLease(ctx context.Context, token string, ttl time.Duration) (LeaseReceipt, error) {
	return a.GrantPendingLease(ctx, token, ttl, "")
}

// GrantPendingLease grants a request the user was shown. With its ID, a
// request answered in the meantime fails with approval-stale. Without one the
// token alone decides, which also overrides a denial.
func (a App) GrantPendingLease(ctx context.Context, token string, ttl time.Duration, requestID string) (LeaseReceipt, error) {
	out := LeaseReceipt{Token: token}
	if ttl < 0 || ttl > MaxLeaseTTL {
		return out, Fail("usage", "--ttl must be positive and at most 1h")
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		row, err := loadLease(ctx, c, token, requestID)
		if err != nil {
			return err
		}
		out.Request = row.request
		command := commandDigest(out.Request.Dir, out.Request.Command)
		granted := time.Now()
		expiry, uses := granted.Add(MaxLeaseTTL), 1
		if ttl > 0 {
			expiry, uses = granted.Add(ttl), -1
			command = ""
		}
		out.GrantedAt, out.ExpiresAt, out.Uses = granted.UTC().Format(time.RFC3339Nano), expiry.UTC().Format(time.RFC3339Nano), uses
		if _, err = c.ExecContext(ctx, "UPDATE trust_leases SET granted_at=?,denied_at='',expires_at=?,remaining=?,command_digest=? WHERE token=?", out.GrantedAt, out.ExpiresAt, uses, command, token); err != nil {
			return err
		}
		decision := decisionOnce
		if ttl > 0 {
			decision = decisionTTL
			if _, err = c.ExecContext(ctx, "DELETE FROM trust_leases WHERE scope_token=? AND granted_at='' AND token<>?", row.scope, token); err != nil {
				return err
			}
		}
		return recordDecision(ctx, c, row.device, row.decision(decision, a.Surface, token, out.ExpiresAt))
	})
	return out, err
}

// leaseRow is a recorded confirm-each-run request.
type leaseRow struct {
	device, project, scope string
	answered               bool
	request                LeaseRequest
}

func (r leaseRow) decision(decision, via, token, expiresAt string) TrustDecision {
	return TrustDecision{Decision: decision, Via: via, ProjectID: r.project, Variant: r.request.Variant, RepoScope: r.request.RepoScope,
		Token: token, Request: &r.request, ExpiresAt: expiresAt}
}

// loadLease reads this device's request by token. A request ID pins the one
// the user was shown.
func loadLease(ctx context.Context, c *sql.Conn, token, requestID string) (leaseRow, error) {
	var r leaseRow
	var raw, id string
	err := c.QueryRowContext(ctx, `SELECT device_id,project_id,scope_token,request,request_id,granted_at<>'' OR denied_at<>''
 FROM trust_leases WHERE token=? AND device_id=(SELECT id FROM device)`, token).Scan(&r.device, &r.project, &r.scope, &raw, &id, &r.answered)
	if errors.Is(err, sql.ErrNoRows) {
		return r, Fail("lease-not-found", "no pending approval has this token; run the command again to get a current one")
	}
	if err != nil {
		return r, err
	}
	if requestID != "" && (requestID != id || r.answered) {
		return r, Fail("approval-stale", "this request was already answered; review the pending one with ctxferry trust pending")
	}
	if r.scope == "" {
		return r, Fail("lease-not-found", "this pending approval predates command-bound grants; run the command again to get a current one")
	}
	return r, json.Unmarshal([]byte(raw), &r.request)
}

// DenialReceipt reports a denied request: a confirm-each-run command with its
// token, or persistent trust with its preview token.
type DenialReceipt struct {
	Token    string        `json:"token,omitempty"`
	Preview  string        `json:"preview,omitempty"`
	Request  *LeaseRequest `json:"request,omitempty"`
	DeniedAt string        `json:"deniedAt"`
	// Until is when the same execution may ask again.
	Until string `json:"until"`
}

// DenyTrust refuses a pending request, named by its grant or preview token.
// The same execution then fails with approval-denied for a while instead of
// asking again. A request ID pins a grant token as in GrantPendingLease.
func (a App) DenyTrust(ctx context.Context, key, requestID string) (DenialReceipt, error) {
	at := time.Now()
	out := DenialReceipt{DeniedAt: trustStamp(at), Until: trustStamp(at.Add(denialPeriod))}
	preview := len(key) == hex.EncodedLen(sha256.Size)
	if preview && requestID != "" {
		return out, Fail("usage", "--request applies to a grant token; a preview token already names one definition")
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		if preview {
			out.Preview = key
			var device string
			d := TrustDecision{Decision: decisionDeny, Via: a.Surface, Preview: key}
			err := c.QueryRowContext(ctx, `UPDATE pending_trust_reviews SET denied_at=? WHERE digest=? AND denied_at='' AND device_id=(SELECT id FROM device)
 RETURNING device_id,project_id,variant,repo_scope`, out.DeniedAt, key).Scan(&device, &d.ProjectID, &d.Variant, &d.RepoScope)
			if errors.Is(err, sql.ErrNoRows) {
				return Fail("lease-not-found", "no pending trust review has this preview token")
			}
			if err != nil {
				return err
			}
			return recordDecision(ctx, c, device, d)
		}
		row, err := loadLease(ctx, c, key, requestID)
		if err != nil {
			return err
		}
		if row.answered {
			return Fail("lease-not-found", "the request with this token was already answered")
		}
		out.Token, out.Request = key, &row.request
		if _, err := c.ExecContext(ctx, "UPDATE trust_leases SET denied_at=? WHERE token=?", out.DeniedAt, key); err != nil {
			return err
		}
		return recordDecision(ctx, c, row.device, row.decision(decisionDeny, a.Surface, key, ""))
	})
	return out, err
}
