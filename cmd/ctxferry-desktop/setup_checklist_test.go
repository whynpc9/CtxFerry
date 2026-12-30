package main

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const setupTitle = "Finish setting up this device"

func setupDesktop(bindings []app.DesktopBinding, delivery app.AgentDelivery) *desktop {
	return &desktop{
		core:  app.App{DataDir: "/data"},
		route: desktopRoute{Page: pageOverview},
		data: app.DesktopSnapshot{
			ReadAt:   time.Now(),
			Device:   app.Device{ID: "dev", Name: "test-device", OS: "linux", Arch: "amd64"},
			Sync:     app.SyncResult{State: "disabled"},
			Bindings: bindings,
		},
		evidence: deviceEvidence{loaded: true, delivery: delivery},
	}
}

func noDelivery() app.AgentDelivery {
	return app.AgentDelivery{
		Skill: []app.DeliveryEntry{{Path: "/home/u/.agents/skills/ctxferry", State: "missing"}},
		Harnesses: []app.HarnessDelivery{
			{Name: "claude-code", Label: "Claude Code", Hook: &app.DeliveryEntry{Path: "/home/u/.claude/settings.json", State: "missing"}},
			{Name: "codex", Label: "Codex", Instructions: &app.DeliveryEntry{Path: "/home/u/.codex/AGENTS.md", State: "missing"}},
			{Name: "pi", Label: "Pi", Instructions: &app.DeliveryEntry{Path: "/home/u/.pi/agent/AGENTS.md", State: "missing"},
				Hook: &app.DeliveryEntry{Path: "/home/u/.pi/agent/extensions/ctxferry.ts", State: "missing"}},
		},
	}
}

func instructionsDelivery() app.AgentDelivery {
	del := noDelivery()
	del.Skill[0].State = "installed"
	del.Harnesses[1].Instructions.State = "present"
	return del
}

var oneBinding = []app.DesktopBinding{{ProjectID: "p1", Project: "sample", Path: "/checkout/sample"}}

func forbidLabels(t *testing.T, window *ui.Tester, labels ...string) {
	t.Helper()
	for _, label := range labels {
		if _, ok := window.AccessNamed(label); ok {
			t.Errorf("unexpected %q", label)
		}
	}
}

func TestSetupCardOnFreshWorkspace(t *testing.T) {
	d := setupDesktop(nil, noDelivery())
	window := newTester(t, d.view, 1280, 800)
	bind := desktopCommand("/data", "project", "bind", ".")
	requireLabels(t, window, setupTitle, "2 of 2 steps open · read "+d.data.ReadAt.Local().Format("15:04:05"),
		"Projects · Bind a Project directory", "Agent delivery · Deliver context to agents", "Copy command: "+bind,
		"Show commands", "Optional: This device · Shims", "Optional: Artifacts · Store", "Optional: Sync · Repository",
		"Nothing else needs attention · read "+d.data.ReadAt.Local().Format("15:04:05"))
	// The card owns delivery; Attention shows no duplicate, and its empty
	// state is folded into the header.
	forbidLabels(t, window, "Agent delivery incomplete", "Nothing needs attention on this device")
	if got := d.attentionByPage(); got[pageProjects] != 1 || got[pageDevice] != 1 {
		t.Errorf("badges = %v, want one open step each on Projects and This device", got)
	}
	// Show commands reveals the delivery handoff, preview first.
	if err := window.Click("Show commands"); err != nil {
		t.Fatal(err)
	}
	requireLabels(t, window, "Copy command: "+desktopCommand("/data", "skill", "bootstrap", "install", "--instructions", "--dry-run"),
		"Copy command: "+desktopCommand("/data", "skill", "bootstrap", "install", "--hook", "--dry-run"), "Hide commands")
}

func TestSetupCardFollowsReadBackState(t *testing.T) {
	// Bound, delivery missing: step 1 done, step 2 open, no Attention item.
	d := setupDesktop(oneBinding, noDelivery())
	window := newTester(t, d.view, 1280, 800)
	requireLabels(t, window, setupTitle, "1 of 2 steps open · read "+d.data.ReadAt.Local().Format("15:04:05"), "sample at /checkout/sample")
	forbidLabels(t, window, "Agent delivery incomplete", "Copy command: "+desktopCommand("/data", "project", "bind", "."))

	// Installed with instructions: the card clears.
	d.evidence.delivery = instructionsDelivery()
	window = newTester(t, d.view, 1280, 800)
	forbidLabels(t, window, setupTitle)
	requireLabels(t, window, "Nothing needs attention on this device")
	if got := d.attentionByPage(); got[pageDevice] != 0 || got[pageProjects] != 0 {
		t.Errorf("badges after setup = %v", got)
	}

	// The Skill removed: the card returns with step 1 checked, and a
	// plain install restores the Skill beside the working instructions.
	d.evidence.delivery.Skill[0].State = "missing"
	window = newTester(t, d.view, 1280, 800)
	requireLabels(t, window, setupTitle, "1 of 2 steps open · read "+d.data.ReadAt.Local().Format("15:04:05"))
	add, _ := deliveryPlan(deliveryMode(d.evidence.delivery), nil, nil, skillCondition(d.evidence.delivery))
	if len(add) == 0 || add[0].label != "Reinstall the CtxFerry Skill" {
		t.Errorf("no Skill reinstall step for a missing Skill beside instructions: %+v", add)
	}
}

func TestSetupStepNeverDoneWhenUnreadable(t *testing.T) {
	d := setupDesktop(oneBinding, app.AgentDelivery{})
	d.evidence.deliveryErr = errors.New("sensitive home directory diagnostics")
	window := newTester(t, d.view, 1280, 800)
	requireLabels(t, window, setupTitle, "unreadable", "Agent delivery: unreadable")
	forbidLabels(t, window, "sensitive home directory diagnostics", "Show commands", "Agent delivery: none")

	// One delivery file that cannot be parsed is not done either.
	d.evidence.deliveryErr = nil
	d.evidence.delivery = noDelivery()
	d.evidence.delivery.Harnesses[0].Hook.State = "unreadable"
	if s := d.deliveryStep(); s.state != stepUnreadable {
		t.Errorf("unreadable hook with nothing else delivered: state %v", s.state)
	}

	// Bindings that could not be read keep the card, without a handoff.
	d = setupDesktop(nil, instructionsDelivery())
	d.data.BindingsErr = errors.New("sensitive catalog diagnostics")
	window = newTester(t, d.view, 1280, 800)
	requireLabels(t, window, setupTitle, "unreadable")
	forbidLabels(t, window, "sensitive catalog diagnostics", "Copy command: "+desktopCommand("/data", "project", "bind", "."))
}

func TestSetupCardDoesNotFlashWhileEvidenceLoads(t *testing.T) {
	d := setupDesktop(oneBinding, app.AgentDelivery{})
	d.evidence = deviceEvidence{}
	window := newTester(t, d.view, 1280, 800)
	forbidLabels(t, window, setupTitle)

	// Without a binding the card shows at once, delivery still reading.
	d.data.Bindings = nil
	window = newTester(t, d.view, 1280, 800)
	requireLabels(t, window, setupTitle, "reading…")
	if got := d.attentionByPage(); got[pageDevice] != 0 {
		t.Errorf("a step still reading is counted: %v", got)
	}
}

func TestSetupCardKeepsRecentReportsInCompactWindow(t *testing.T) {
	d := setupDesktop(nil, noDelivery())
	d.compact = true
	window := newTester(t, d.view, 1024, 680)
	redraw(window)
	reports, ok := window.AccessNamed("Recent reports")
	if !ok {
		t.Fatal("no Recent reports")
	}
	if reports.Bounds.Y+reports.Bounds.H > 680 {
		t.Errorf("Recent reports is below the fold of a compact window: %+v", reports.Bounds)
	}
}

func TestSetupLinksOpenTargetsAndReturnHome(t *testing.T) {
	ctx := t.Context()
	core := app.App{DataDir: filepath.Join(t.TempDir(), "data")}
	if _, err := core.Init(ctx); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.ReadDesktopSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := &desktop{core: core, ctx: ctx, data: snapshot, route: desktopRoute{Page: pageOverview},
		evidence: deviceEvidence{loaded: true, delivery: noDelivery()}}
	window := newTester(t, d.view, 1280, 800)
	for _, link := range []struct {
		label string
		want  desktopRoute
	}{
		{"Projects · Bind a Project directory", desktopRoute{Page: pageProjects}},
		{"Agent delivery · Deliver context to agents", desktopRoute{Page: pageDevice, Section: deviceDelivery}},
		{"Optional: This device · Shims", desktopRoute{Page: pageDevice, Section: deviceShims}},
		{"Optional: Artifacts · Store", desktopRoute{Page: pageArtifacts, Section: artifactsStore}},
		{"Optional: Sync · Repository", desktopRoute{Page: pageSync}},
	} {
		d.syncState.tab = syncQueueTab
		if err := window.Click(link.label); err != nil {
			t.Fatalf("%s: %v", link.label, err)
		}
		if d.route != link.want {
			t.Errorf("%s opened %+v", link.label, d.route)
		}
		if link.want.Page == pageSync && d.syncState.tab != syncRepositoryTab {
			t.Errorf("first publication opened Sync tab %d", d.syncState.tab)
		}
		if got := d.backLabel(); got != "Home" {
			t.Errorf("%s: back label %q", link.label, got)
		}
		d.back()
		redraw(window)
		if d.route.Page != pageOverview {
			t.Fatalf("Back from %s left %+v", link.label, d.route)
		}
	}
}

func TestHomePathShortensOnlyUnderHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for path, want := range map[string]string{
		filepath.Join(home, ".claude", "settings.json"): filepath.Join("~", ".claude", "settings.json"),
		filepath.Join(home+"-other", "x"):               filepath.Join(home+"-other", "x"),
		"/elsewhere/repo":                               "/elsewhere/repo",
	} {
		if got := homePath(path); got != want {
			t.Errorf("homePath(%q) = %q, want %q", path, got, want)
		}
	}
}

// A ctxferry Skill CtxFerry did not install makes bootstrap refuse every
// install and uninstall without --force (TestSkillBootstrapLeavesForeignSkillsUnlessForced),
// so neither the setup card nor Agent delivery offers one that cannot succeed.
func TestForeignSkillNeedsAnExplicitForce(t *testing.T) {
	del := noDelivery()
	del.Skill = []app.DeliveryEntry{
		{Path: "/home/u/.agents/skills/ctxferry", State: "missing"},
		{Path: "/home/u/.claude/skills/ctxferry", State: "foreign"},
	}
	d := setupDesktop(oneBinding, del)
	window := newTester(t, d.view, 1280, 800)
	requireLabels(t, window, setupTitle, "A ctxferry Skill that CtxFerry did not install is at /home/u/.claude/skills/ctxferry. Move it aside and Refresh, or replace it from Agent delivery.")
	forbidLabels(t, window, "Show commands")

	for _, mode := range []string{"none", "instructions", "hook", "both"} {
		add, remove := deliveryPlan(mode, hooksIn(mode), nil, skillForeign)
		if len(add) == 0 {
			t.Errorf("%s: no way past the foreign Skill", mode)
		}
		for _, s := range append(add, remove...) {
			if s.args[0] == "skill" && !slices.Contains(s.args, "--force") {
				t.Errorf("%s: %v would stop at the foreign Skill", mode, s.args)
			}
		}
	}

	d.route = desktopRoute{Page: pageDevice, Section: deviceDelivery}
	window = newTester(t, d.view, 1280, 800)
	requireLabels(t, window, "Replace the other ctxferry Skill",
		"Copy command: "+desktopCommand("/data", "skill", "bootstrap", "install", "--instructions", "--force", "--dry-run"),
		"Copy command: "+desktopCommand("/data", "skill", "bootstrap", "uninstall", "--force", "--dry-run"))
	forbidLabels(t, window, "Install or update delivery",
		"Copy command: "+desktopCommand("/data", "skill", "bootstrap", "install", "--instructions"),
		"Copy command: "+desktopCommand("/data", "skill", "bootstrap", "uninstall"))
}

// An agent installed after the first setup is offered its own block, and each
// registered hook can be removed by itself.
func TestDeliveryPlanCoversEveryAgentFound(t *testing.T) {
	del := instructionsDelivery()
	del.Harnesses[2].Detected = true
	add, _ := deliveryPlan(deliveryMode(del), presentHooks(del), waitingAgents(del, true), skillCondition(del))
	if len(add) == 0 || add[0].label != "Add the instruction blocks for Pi" {
		t.Fatalf("no step for Pi: %+v", add)
	}
	d := setupDesktop(oneBinding, del)
	d.route = desktopRoute{Page: pageDevice, Section: deviceDelivery}
	window := newTester(t, d.view, 1280, 800)
	requireLabels(t, window, "Active delivery: instructions · no delivery yet: Pi")

	del.Harnesses[2].Hook.State = "present"
	if got := waitingAgents(del, false); len(got) != 0 {
		t.Errorf("Pi has its hook but still waits: %v", got)
	}
	_, remove := deliveryPlan(deliveryMode(del), presentHooks(del), nil, skillReady)
	if len(remove) != 2 || !slices.Equal(remove[0].args, []string{"hook", "uninstall", "pi"}) {
		t.Errorf("removal: %+v", remove)
	}
}
