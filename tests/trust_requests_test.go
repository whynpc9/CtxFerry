package tests

import (
	"database/sql"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/store"
)

func (w *execWorld) pendingTrust(t *testing.T) app.PendingTrust {
	t.Helper()
	r := w.run(t, "trust", "pending", "--json").Success(t)
	var out app.PendingTrust
	if json.Unmarshal(r.Data["leases"], &out.Leases) != nil || json.Unmarshal(r.Data["reviews"], &out.Reviews) != nil {
		t.Fatal(r.Data)
	}
	return out
}

func (w *execWorld) trustLog(t *testing.T) []app.TrustDecision {
	t.Helper()
	r := w.run(t, "trust", "log", "--json").Success(t)
	var out []app.TrustDecision
	if err := json.Unmarshal(r.Data["decisions"], &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// catalog runs SQL against the device's catalog, to age stored requests.
func (w *execWorld) catalog(t *testing.T, run func(*sql.DB) error) {
	t.Helper()
	db, err := store.Open(t.Context(), w.h.DataDir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := run(db); err != nil {
		t.Fatal(err)
	}
}

func (w *execWorld) age(t *testing.T, statement string, by time.Duration) {
	t.Helper()
	w.catalog(t, func(db *sql.DB) error {
		_, err := db.Exec(statement, time.Now().Add(-by).UTC().Format("2006-01-02T15:04:05.000000000Z"))
		return err
	})
}

func confirmedWorld(t *testing.T) (*execWorld, []string) {
	t.Helper()
	w := newExecWorld(t)
	w.run(t, "secret", "bind", "api", "--from", "fake://team/apps#API_KEY", "--confirm-each-run", "--json").Success(t)
	w.run(t, "env", "set", "API_KEY", "{{secret.api}}", "--json").Success(t)
	return w, []string{"exec", "--json", "--", w.program, "credentials", "API_KEY"}
}

func TestRequestIDSurvivesRetriesUntilAnswered(t *testing.T) {
	w, args := confirmedWorld(t)
	w.enableTrust(t)
	token := execFailure(t, w.run(t, args...), "approval-required")["token"].(string)
	shown := w.pendingTrust(t).Leases[0]
	if len(shown.RequestID) != 32 {
		t.Fatalf("request ID %q", shown.RequestID)
	}
	// The agent asks again while a person is still reading the request.
	execFailure(t, w.run(t, args...), "approval-required")
	again := w.pendingTrust(t).Leases
	if len(again) != 1 || again[0].RequestID != shown.RequestID || again[0].RequestedAt <= shown.RequestedAt {
		t.Fatalf("retry replaced the request: %+v, then %+v", shown, again)
	}
	w.run(t, "trust", "grant", token, "--request", shown.RequestID, "--json").Success(t)
	execReport(t, w.run(t, args...))

	// The answer covered that request only.
	execFailure(t, w.run(t, args...), "approval-required")
	next := w.pendingTrust(t).Leases
	if len(next) != 1 || next[0].Token != token || next[0].RequestID == shown.RequestID {
		t.Fatalf("spent request kept its ID: %+v", next)
	}
	failure(t, w.run(t, "trust", "grant", token, "--request", shown.RequestID, "--json"), "approval-stale")
	failure(t, w.run(t, "trust", "deny", token, "--request", shown.RequestID, "--json"), "approval-stale")
	execFailure(t, w.run(t, args...), "approval-required")
	failure(t, w.run(t, "trust", "grant", "--request", shown.RequestID, "--json"), "usage")
}

func TestDeniedCommandStopsAskingForAWhile(t *testing.T) {
	w, args := confirmedWorld(t)
	w.enableTrust(t)
	token := execFailure(t, w.run(t, args...), "approval-required")["token"].(string)
	first := w.pendingTrust(t).Leases[0].RequestID
	t.Setenv("CLAUDECODE", "1")
	failure(t, w.run(t, "trust", "deny", token, "--json"), "human-required")
	os.Unsetenv("CLAUDECODE")
	w.run(t, "trust", "deny", token, "--request", first, "--json").Success(t)

	execFailure(t, w.run(t, args...), "approval-denied")
	if p := w.pendingTrust(t); len(p.Leases) != 0 {
		t.Fatalf("denied request still pending: %+v", p.Leases)
	}
	failure(t, w.run(t, "trust", "deny", token, "--json"), "lease-not-found")
	failure(t, w.run(t, "trust", "grant", token, "--request", first, "--json"), "approval-stale")
	// The denial covers this command, not others with the same secrets.
	execFailure(t, w.run(t, append(slices.Clone(args), "LOG_LEVEL")...), "approval-required")
	if len(w.fake.Lookups()) != 0 {
		t.Fatal("denied command accessed the vault")
	}

	w.age(t, "UPDATE trust_leases SET denied_at=? WHERE denied_at<>''", 3*time.Minute)
	execFailure(t, w.run(t, args...), "approval-required")
	i := slices.IndexFunc(w.pendingTrust(t).Leases, func(l app.PendingLease) bool { return l.Token == token })
	if i < 0 || w.pendingTrust(t).Leases[i].RequestID == first {
		t.Fatal("a request after a denial needs a new ID")
	}

	// A person who changes their mind can grant the token after all.
	w.run(t, "trust", "deny", token, "--json").Success(t)
	w.run(t, "trust", "grant", token, "--json").Success(t)
	execReport(t, w.run(t, args...))
	execFailure(t, w.run(t, args...), "approval-required")
	failure(t, w.run(t, "trust", "deny", "000000000000000000000000", "--json"), "lease-not-found")
}

func TestDeniedAndSupersededTrustReviews(t *testing.T) {
	w, args := confirmedWorld(t)
	preview := execFailure(t, w.run(t, args...), "trust-required")["preview"].(string)
	failure(t, w.run(t, "trust", "deny", preview, "--request", "x", "--json"), "usage")
	w.run(t, "trust", "deny", preview, "--json").Success(t)
	execFailure(t, w.run(t, args...), "approval-denied")
	if p := w.pendingTrust(t); len(p.Reviews) != 0 {
		t.Fatalf("denied review still pending: %+v", p.Reviews)
	}
	failure(t, w.run(t, "trust", "deny", preview, "--json"), "lease-not-found")
	w.age(t, "UPDATE pending_trust_reviews SET denied_at=?", 3*time.Minute)
	execFailure(t, w.run(t, args...), "trust-required")
	if p := w.pendingTrust(t); len(p.Reviews) != 1 || p.Reviews[0].Digest != preview {
		t.Fatalf("review did not return: %+v", p.Reviews)
	}

	// Another definition is a new question and replaces the old one.
	w.run(t, "trust", "deny", preview, "--json").Success(t)
	w.run(t, "env", "set", "LOG_LEVEL", "warn", "--json").Success(t)
	execFailure(t, w.run(t, args...), "trust-required")
	// Going back to the denied definition does not ask again.
	w.run(t, "env", "set", "LOG_LEVEL", "debug", "--json").Success(t)
	execFailure(t, w.run(t, args...), "approval-denied")
	if p := w.pendingTrust(t); len(p.Reviews) != 1 || p.Reviews[0].Digest == preview {
		t.Fatalf("denied review listed again: %+v", p.Reviews)
	}
	w.run(t, "env", "set", "LOG_LEVEL", "info", "--json").Success(t)
	current := execFailure(t, w.run(t, args...), "trust-required")["preview"].(string)
	if p := w.pendingTrust(t); len(p.Reviews) != 1 || p.Reviews[0].Digest != current {
		t.Fatalf("superseded reviews still pending: %+v", p.Reviews)
	}
	w.run(t, "trust", "deny", current, "--json").Success(t)
	w.enableTrust(t)
	execFailure(t, w.run(t, args...), "approval-required")
	// Enabling overrides the denial of that definition, not of another one.
	w.run(t, "env", "set", "LOG_LEVEL", "debug", "--json").Success(t)
	execFailure(t, w.run(t, args...), "approval-denied")
	w.enableTrust(t)
	execFailure(t, w.run(t, args...), "approval-required")
}

func TestTrustLogNamesTheSurface(t *testing.T) {
	w, args := confirmedWorld(t)
	if log := w.trustLog(t); len(log) != 0 {
		t.Fatalf("log starts with %+v", log)
	}
	w.enableTrust(t)
	token := execFailure(t, w.run(t, args...), "approval-required")["token"].(string)
	t.Setenv("CTXFERRY_APPROVED_VIA", "Pi UI\n")
	failure(t, w.run(t, "trust", "deny", token, "--json"), "usage")
	os.Setenv("CTXFERRY_APPROVED_VIA", "pi-ui")
	w.run(t, "trust", "deny", token, "--json").Success(t)
	w.run(t, "trust", "grant", token, "--json").Success(t)
	os.Unsetenv("CTXFERRY_APPROVED_VIA")
	w.run(t, "trust", "grant", token, "--ttl", "10m", "--json").Success(t)
	answer := true
	w.services.Confirm = func(app.ExecConfirmation) bool { return answer }
	execReport(t, w.run(t, args...))
	answer = false
	execFailure(t, w.run(t, args...), "approval-denied")
	w.services.Confirm = nil
	// Declining the prompt leaves the grant and later requests alone.
	execReport(t, w.run(t, args...))

	log := w.trustLog(t)
	got := []string{}
	for _, d := range log {
		got = append(got, d.Decision+" "+d.Via)
		if d.ProjectSlug != "app" || d.RepoScope == "" || d.DecidedAt == "" {
			t.Fatalf("incomplete entry %+v", d)
		}
		if d.Decision == "enable" {
			if len(d.Preview) != 64 || d.Token != "" || d.Request != nil {
				t.Fatalf("enable entry %+v", d)
			}
		} else if d.Token != token || d.Request == nil || !slices.Equal(d.Request.Command, args[3:]) || (d.Decision == "ttl") != (d.ExpiresAt != "" && d.Via == "cli") {
			t.Fatalf("lease entry %+v", d)
		}
	}
	if want := []string{"deny exec-prompt", "once exec-prompt", "ttl cli", "once pi-ui", "deny pi-ui", "enable cli"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	// A refused decision leaves no entry, and old ones expire.
	failure(t, w.run(t, "trust", "grant", "000000000000000000000000", "--json"), "lease-not-found")
	w.age(t, "UPDATE trust_decisions SET decided_at=?", 31*24*time.Hour)
	if log := w.trustLog(t); len(log) != 0 {
		t.Fatalf("expired entries listed: %+v", log)
	}
}

func TestOldRequestsArePrunedAndActiveGrantsKept(t *testing.T) {
	w, args := confirmedWorld(t)
	execFailure(t, w.run(t, args...), "trust-required")
	w.age(t, "UPDATE pending_trust_reviews SET requested_at=?", 25*time.Hour)
	if p := w.pendingTrust(t); len(p.Reviews) != 0 {
		t.Fatalf("old review listed: %+v", p.Reviews)
	}
	w.enableTrust(t)
	granted := execFailure(t, w.run(t, args...), "approval-required")["token"].(string)
	stale := append(slices.Clone(args), "LOG_LEVEL")
	execFailure(t, w.run(t, stale...), "approval-required")
	// A request may be granted long after it was made.
	w.run(t, "trust", "grant", granted, "--json").Success(t)
	w.age(t, "UPDATE trust_leases SET requested_at=?", 25*time.Hour)
	if p := w.pendingTrust(t); len(p.Leases) != 0 {
		t.Fatalf("old request listed: %+v", p.Leases)
	}
	execFailure(t, w.run(t, append(slices.Clone(stale), "REGION")...), "approval-required")
	w.catalog(t, func(db *sql.DB) error {
		var n int
		if err := db.QueryRow("SELECT count(*) FROM trust_leases").Scan(&n); err != nil {
			return err
		}
		if n != 2 {
			t.Fatalf("%d requests stored, want the active grant and the new request", n)
		}
		return nil
	})
	execReport(t, w.run(t, args...))
}

// A request denied near the end of its lifetime is pruned only once the
// denial is over too.
func TestPruningKeepsRecentDenials(t *testing.T) {
	w, args := confirmedWorld(t)
	other := append(slices.Clone(args), "LOG_LEVEL")
	preview := execFailure(t, w.run(t, args...), "trust-required")["preview"].(string)
	w.run(t, "trust", "deny", preview, "--json").Success(t)
	w.age(t, "UPDATE pending_trust_reviews SET requested_at=?", 25*time.Hour)
	// A review of another variant prunes old requests.
	variant := []string{"exec", "--json", "--variant", "dev", "--", w.program, "credentials", "DATABASE_URL"}
	execFailure(t, w.run(t, variant...), "trust-required")
	execFailure(t, w.run(t, args...), "approval-denied")

	w.enableTrust(t)
	token := execFailure(t, w.run(t, args...), "approval-required")["token"].(string)
	w.run(t, "trust", "deny", token, "--json").Success(t)
	w.age(t, "UPDATE trust_leases SET requested_at=?", 25*time.Hour)
	execFailure(t, w.run(t, other...), "approval-required")
	execFailure(t, w.run(t, args...), "approval-denied")

	w.age(t, "UPDATE trust_leases SET denied_at=? WHERE denied_at<>''", 25*time.Hour)
	execFailure(t, w.run(t, append(other, "REGION")...), "approval-required")
	w.catalog(t, func(db *sql.DB) error {
		var n int
		if err := db.QueryRow("SELECT count(*) FROM trust_leases WHERE token=?", token).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("an old denial was kept")
		}
		return nil
	})
}
