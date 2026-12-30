package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/store"
)

func clickDesktopControl(t *testing.T, w *ui.Tester, name string) {
	t.Helper()
	if err := w.Click(name); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalsFollowRealRequestsAndDecisions(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	core, cwd, _ := setupPerfWorkspace(t)
	core.Surface = "cli"
	if _, err := core.AddProvider(ctx, "team", app.NamedProvider{Provider: "infisical", Method: "universal-auth", ProjectID: "demo", Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.BindSecret(ctx, "", cwd, app.SecretBindInput{Alias: "api", From: "infisical://team/db#TOKEN", ConfirmEachRun: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.ChangeEnv(ctx, "", cwd, app.EnvChange{Variant: "stage", Set: map[string]string{"API_KEY": "{{secret.api}}"}}); err != nil {
		t.Fatal(err)
	}
	// The core stops at authorization, before looking up the binary or a value.
	ask := func(want string) {
		t.Helper()
		plan, err := core.PrepareExec(ctx, app.ExecRequest{CWD: cwd, Variant: "stage", Program: "demo-test", Argv: []string{"one two", ""}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = core.Execute(ctx, plan, nil, nil, io.Discard, io.Discard, nil); err == nil || app.Classify(err).Code != want {
			t.Fatalf("want %s, got %v", want, err)
		}
	}
	ask("trust-required")
	d := &desktop{core: core, ctx: ctx, route: desktopRoute{Page: pageOverview}}
	d.refresh()
	if d.err != nil || len(d.evidence.pending.Reviews) != 1 {
		t.Fatalf("refresh: %v, pending: %+v", d.err, d.evidence.pending)
	}
	r := d.evidence.pending.Reviews[0]
	w := newTester(t, d.view, 1280, 1200)
	requireLabels(t, w, "1 request needs approval")
	clickDesktopControl(t, w, "Approvals")
	if d.backLabel() != "Home" || d.route.RecordID != r.Digest {
		t.Fatalf("wrong selection or back route: %+v", d.route)
	}
	preview := cdCommand(r.CheckoutDir, desktopCommand(core.DataDir, "trust", "preview", "--variant", r.Variant, "--project", r.ProjectID))
	enable := cdCommand(r.CheckoutDir, desktopCommand(core.DataDir, "trust", "enable", "--preview", r.Digest, "--variant", r.Variant, "--project", r.ProjectID))
	const entry = "infisical://team · project demo · env dev · /db#TOKEN"
	requireLabels(t, w, "Persistent trust", "Selected preview digest", r.Digest, entry, `API_KEY = "{{secret.api}}"`,
		"1. Preview the definition in your terminal", "2. Enable only if the preview matches this definition", "Copy command: "+preview, "Copy command: "+enable)
	clickDesktopControl(t, w, "Deny")
	requireLabels(t, w, "Copy command: "+desktopCommand(core.DataDir, "trust", "deny", r.Digest))
	forbidLabels(t, w, "Copy command: "+enable)
	if log, err := core.TrustLog(ctx); err != nil || len(log.Decisions) != 0 {
		t.Fatalf("choosing a command wrote a decision: %+v, %v", log, err)
	}
	if _, err := core.EnableTrust(ctx, r.ProjectID, cwd, r.Variant, r.Digest); err != nil {
		t.Fatal(err)
	}
	ask("approval-required")
	clickDesktopControl(t, w, "Refresh local view")
	requireLabels(t, w, "Selection no longer listed")
	forbidLabels(t, w, "Command approval")
	clickDesktopControl(t, w, "Back to Home")
	clickDesktopControl(t, w, "Approvals")
	l := d.evidence.pending.Leases[0]
	if d.route.RecordID != l.RequestID || l.RequestID == "" {
		t.Fatalf("selection is not pinned to request %q: %+v", l.RequestID, d.route)
	}
	once := desktopCommand(core.DataDir, "trust", "grant", l.Token, "--request", l.RequestID)
	requireLabels(t, w, "Command approval", `demo-test "one two" ""`, entry, "Copy command: "+once)
	requireLabels(t, w, "Selected request ID", l.RequestID)
	for _, c := range []struct{ label, command, help string }{
		{"15 min", desktopCommand(core.DataDir, "trust", "grant", l.Token, "--request", l.RequestID, "--ttl", "15m"), timedGrantScope},
		{"1 hour", desktopCommand(core.DataDir, "trust", "grant", l.Token, "--request", l.RequestID, "--ttl", "1h"), timedGrantScope},
		{"Deny", desktopCommand(core.DataDir, "trust", "deny", l.Token, "--request", l.RequestID), denialScope},
	} {
		clickDesktopControl(t, w, c.label)
		requireLabels(t, w, c.help, "Copy command: "+c.command)
		forbidLabels(t, w, "Copy command: "+once)
	}
	ask("approval-required")
	clickDesktopControl(t, w, "Refresh local view")
	if d.route.RecordID != l.RequestID {
		t.Fatal("retry changed selection")
	}
	requireLabels(t, w, denialScope)
	if _, err := os.Stat(filepath.Join(filepath.Dir(store.Path(core.DataDir)), "trust-watch.sqlite")); !os.IsNotExist(err) {
		t.Fatalf("view started a watcher or failed to inspect lock: %v", err)
	}
	core.Surface = "watch"
	if _, err := core.DenyTrust(ctx, l.Token, l.RequestID); err != nil {
		t.Fatal(err)
	}
	clickDesktopControl(t, w, "Refresh local view")
	requireLabels(t, w, "No pending requests")
	clickDesktopControl(t, w, "Decision log")
	requireLabels(t, w, "Recorded decision", "Denied", "watch", entry, `demo-test "one two" ""`)
	forbidLabels(t, w, "Copy command: "+once)
	if len(d.device.approvals.log.Decisions) != 2 || d.attentionByPage()[pageDevice] != 1 { // setup only
		t.Fatalf("unexpected log or badge: %+v %v", d.device.approvals, d.attentionByPage())
	}
	assertCleanReactivity(t, w)
}

func TestApprovalScopeSelectionAndStaleEvidence(t *testing.T) {
	d := setupDesktop(oneBinding, instructionsDelivery())
	d.evidence.pending = app.PendingTrust{
		Leases: []app.PendingLease{
			{ProjectID: "p2", ProjectSlug: "other", Token: "other-token", RequestID: "id-2", RequestedAt: "2026-12-30T10:25:15Z", LeaseRequest: app.LeaseRequest{Command: []string{"other-cmd"}}},
			{ProjectID: "p1", ProjectSlug: "sample", Token: "token", RequestID: "id-1", RequestedAt: "2026-12-30T10:20:10Z", LeaseRequest: app.LeaseRequest{Command: []string{"run", "one two", "a\nb", "\u202ec"}}},
		},
		Reviews: []app.PendingReview{{ProjectID: "p2", ProjectSlug: "other", Digest: "digest", RequestedAt: "2026-12-30T10:25:16Z"}},
	}
	if d.attentionByPage()[pageDevice] != 3 || d.attentionByPage()[pageProjects] != 0 {
		t.Fatalf("badges: %v", d.attentionByPage())
	}
	if items := d.approvalItems(); items[0].review == nil || items[1].key != "id-2" || items[2].key != "id-1" {
		t.Fatalf("ordering: %v", items)
	}
	d.route = desktopRoute{Page: pageProjects, ProjectID: "p1", Checkout: oneBinding[0].Path, Section: projectEnv}
	d.openApprovals("p1")
	w := newTester(t, d.view, 1024, 680)
	once := "Copy command: " + desktopCommand("/data", "trust", "grant", "token", "--request", "id-1")
	requireLabels(t, w, "1 pending request", `run "one two" "a\nb" "\u202ec"`, once, "Show all Projects", "Home: 3 items need attention", "Selected request ID", "id-1")
	for _, label := range []string{once, desktopCommand("/data", "trust", "grant", "token", "--request", "id-1"), "id-1"} {
		control, ok := w.AccessNamed(label)
		if !ok || control.Bounds.Y+control.Bounds.H > 648 || control.Bounds.H == 0 {
			t.Errorf("compact approval control %q not in view: %+v", label, control.Bounds)
		}
	}
	forbidLabels(t, w, "other-cmd", "Persistent trust")
	if d.backLabel() != "sample · Environment" {
		t.Fatal(d.backLabel())
	}
	clickDesktopControl(t, w, "Set up a watcher or agent dialog")
	requireLabels(t, w, "Watch in a terminal", "Copy command: "+desktopCommand("/data", "trust", "watch"), "The host can answer automatically",
		"Copy command: claude mcp add --scope user ctxferry -- "+desktopCommand("/data", "mcp"),
		"Copy command: codex mcp add ctxferry -- "+desktopCommand("/data", "mcp"),
		"Copy command: "+desktopCommand("/data", "hook", "install", "pi", "--dry-run"))
	d.evidence.deliveryErr = errors.New("private diagnostics")
	redraw(w)
	requireLabels(t, w, "Pi installation status unavailable")
	forbidLabels(t, w, "Extension installed", "private diagnostics", "Copy command: "+desktopCommand("/data", "hook", "install", "pi"))
	d.evidence.deliveryErr = nil
	clickDesktopControl(t, w, "Back to This device · Approvals")
	requireLabels(t, w, once)
	d.err = errors.New("private catalog diagnostics")
	redraw(w)
	forbidLabels(t, w, once, "private catalog diagnostics")
	d.err = nil
	d.evidence.pending.Leases[1].RequestID = "new-request-for-same-token"
	redraw(w)
	requireLabels(t, w, "Selection no longer listed")
	forbidLabels(t, w, once, "Command approval")
	clickDesktopControl(t, w, "Show all Projects")
	requireLabels(t, w, "3 pending requests", "The definition does not match its preview. Request a fresh review.")
	if d.route.RecordID != "digest" {
		t.Fatal(d.route)
	}
	d.evidence.pendingErr = errors.New("private catalog diagnostics")
	redraw(w)
	requireLabels(t, w, "Approval requests unavailable")
	forbidLabels(t, w, "No pending requests", "private catalog diagnostics", "3 pending requests")
	d.route = desktopRoute{Page: pageOverview}
	redraw(w)
	requireLabels(t, w, "Approval requests unavailable")
	forbidLabels(t, w, "Nothing needs attention on this device")
	assertCleanReactivity(t, w)
}
