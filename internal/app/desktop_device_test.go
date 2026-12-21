package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func deviceTestApp(t *testing.T) (App, context.Context) {
	t.Helper()
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	for _, name := range []string{"PI_CODING_AGENT_DIR", "XDG_CONFIG_HOME", "GEMINI_CLI_HOME", "COPILOT_HOME"} {
		t.Setenv(name, "")
	}
	a := App{DataDir: filepath.Join(t.TempDir(), "data")}
	if _, err := a.Init(ctx); err != nil {
		t.Fatal(err)
	}
	return a, ctx
}

func deliveryStates(d AgentDelivery) (skill, instructions []string, hook string) {
	for _, e := range d.Skill {
		skill = append(skill, e.State)
	}
	for _, name := range []string{"claude-code", "codex"} {
		instructions = append(instructions, deliveryOf(d, name).Instructions.State)
	}
	return skill, instructions, hookState(d, "claude-code")
}

func deliveryOf(d AgentDelivery, name string) HarnessDelivery {
	for _, h := range d.Harnesses {
		if h.Name == name {
			return h
		}
	}
	return HarnessDelivery{}
}

func hookState(d AgentDelivery, name string) string { return deliveryOf(d, name).Hook.State }

// Agent delivery is reported as found: nothing, then the Skill with
// instruction blocks, then the hook as well.
func TestReadAgentDeliveryReportsEachFileAsFound(t *testing.T) {
	a, _ := deviceTestApp(t)
	d, err := a.ReadAgentDelivery()
	if err != nil {
		t.Fatal(err)
	}
	skill, instructions, hook := deliveryStates(d)
	for _, s := range append(append(skill, instructions...), hook) {
		if s != "missing" {
			t.Fatalf("fresh home: skill=%v instructions=%v hook=%s", skill, instructions, hook)
		}
	}
	if _, err := a.BootstrapAgentEntry("install", BootstrapOptions{Instructions: true}); err != nil {
		t.Fatal(err)
	}
	if d, err = a.ReadAgentDelivery(); err != nil {
		t.Fatal(err)
	}
	skill, instructions, hook = deliveryStates(d)
	for _, s := range skill {
		if s != "installed" {
			t.Fatalf("skill after install: %v", skill)
		}
	}
	for _, s := range instructions {
		if s != "present" {
			t.Fatalf("instructions after install: %v", instructions)
		}
	}
	if hook != "missing" {
		t.Fatalf("hook installed without being asked: %s", hook)
	}
	if _, err := a.InstallHook("claude-code", "install", false); err != nil {
		t.Fatal(err)
	}
	if d, err = a.ReadAgentDelivery(); err != nil {
		t.Fatal(err)
	}
	if hookState(d, "claude-code") != "present" {
		t.Fatalf("hook after install: %+v", d)
	}
}

// A settings file that is not JSON is reported on the hook, not as a
// failure of the whole read.
func TestReadAgentDeliveryReportsAnUnreadableHookFile(t *testing.T) {
	a, _ := deviceTestApp(t)
	settings := filepath.Join(os.Getenv("HOME"), ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := a.ReadAgentDelivery()
	if err != nil {
		t.Fatal(err)
	}
	if hook := deliveryOf(d, "claude-code").Hook; hook.State != "unreadable" || hook.Error == nil {
		t.Fatalf("hook = %+v, want unreadable with an error", hook)
	}
}

// Every bound Checkout gets its own preview; one without secrets to deliver
// is not-required.
func TestReadCheckoutTrustPreviewsEachCheckout(t *testing.T) {
	a, ctx := deviceTestApp(t)
	first, second := t.TempDir(), t.TempDir()
	if _, err := a.BindProject(ctx, first, "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.BindProject(ctx, second, "web"); err != nil {
		t.Fatal(err)
	}
	trust, err := a.ReadCheckoutTrust(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(trust) != 2 {
		t.Fatalf("got %d Checkouts, want 2", len(trust))
	}
	for _, c := range trust {
		if c.Error != nil || c.Review.State != "not-required" {
			t.Fatalf("%s at %s: state %q error %+v", c.Project, c.Path, c.Review.State, c.Error)
		}
	}
}

// Artifacts of every subscribed Project are listed, and a Project ID narrows
// the list to that Project. Local captures are pinned in the cache.
func TestWorkspaceArtifactsAndCacheAcrossProjects(t *testing.T) {
	a, ctx := deviceTestApp(t)
	api, web := t.TempDir(), t.TempDir()
	apiProject, err := a.BindProject(ctx, api, "api")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.BindProject(ctx, web, "web"); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{api, web} {
		if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# Notes\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := a.AddArtifact(ctx, "", dir, ArtifactAddInput{Paths: []string{"notes.md"}, Local: true}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := a.ListWorkspaceArtifacts(ctx, "", ArtifactFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Artifacts) != 2 || len(all.Projects) != 2 {
		t.Fatalf("all Projects: %d artifacts in %d Projects", len(all.Artifacts), len(all.Projects))
	}
	for _, item := range all.Artifacts {
		if item.State != "local" {
			t.Fatalf("%s state %q, want local", item.Name, item.State)
		}
	}
	one, err := a.ListWorkspaceArtifacts(ctx, apiProject.Project.ID, ArtifactFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(one.Artifacts) != 1 || one.Artifacts[0].ProjectID != apiProject.Project.ID {
		t.Fatalf("one Project: %+v", one.Artifacts)
	}
	if _, err := a.Subscribe(ctx, "web", false); err != nil {
		t.Fatal(err)
	}
	subscribed, err := a.ListWorkspaceArtifacts(ctx, "", ArtifactFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(subscribed.Projects) != 1 || subscribed.Projects[apiProject.Project.ID] != "api" {
		t.Fatalf("after unsubscribing web: %v", subscribed.Projects)
	}
	cache, err := a.ReadArtifactCache(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cache.Bytes == 0 || cache.PinnedBytes != cache.Bytes {
		t.Fatalf("cache %+v: every local blob should be pinned", cache)
	}
	if _, found, err := a.ReadSiteCheck(ctx); err != nil || found {
		t.Fatalf("site check without a store: found=%v err=%v", found, err)
	}
}
