package tests

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

func bootstrapRun(t *testing.T, h *testcli.Harness, action string, args ...string) testcli.Result {
	t.Helper()
	return h.Run(t, append([]string{"skill", "bootstrap", action, "--format", "json"}, args...)...)
}

func bootstrapPlan(t *testing.T, result testcli.Result) app.AgentEntryPlan {
	t.Helper()
	result.Success(t)
	var envelope struct{ Data app.AgentEntryPlan }
	if err := json.Unmarshal([]byte(result.Stdout), &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.Data
}

func assertBootstrapFile(t *testing.T, path, expected string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != expected {
		t.Fatalf("%s = %q, error %v, want %q", path, data, err, expected)
	}
}

func assertBootstrapAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be absent, got %v", path, err)
	}
}

func bootstrapPaths(t *testing.T, h *testcli.Harness) (agents, claude string) {
	home := skillHome(t, h)
	return filepath.Join(home, ".agents", "skills", "ctxferry"), filepath.Join(home, ".claude", "skills", "ctxferry")
}

func TestSkillBootstrapSharedLayout(t *testing.T) {
	// Bootstrap needs no CtxFerry workspace, like `npx skills add -g`.
	h := testcli.New(t, binary)
	agents, claude := bootstrapPaths(t, h)
	instructions := filepath.Join(skillHome(t, h), ".codex", "AGENTS.md")
	writeSkillFixture(t, instructions, "user instructions\n", 0600)

	dry := bootstrapPlan(t, bootstrapRun(t, h, "install", "--dry-run"))
	if dry.Status != "planned" || !dry.DryRun || dry.Skill != agents || len(dry.Writes) != 2 ||
		dry.Writes[0] != (app.AgentEntryChange{Path: agents, Action: "create"}) ||
		dry.Writes[1] != (app.AgentEntryChange{Path: claude, Action: "link", Target: agents}) {
		t.Fatalf("dry run: %+v", dry)
	}
	assertBootstrapAbsent(t, filepath.Dir(agents))
	assertBootstrapAbsent(t, filepath.Dir(claude))

	if got := bootstrapPlan(t, bootstrapRun(t, h, "install")); got.Status != "installed" || len(got.Writes) != 2 {
		t.Fatalf("install: %+v", got)
	}
	skill, err := os.ReadFile(filepath.Join(agents, "SKILL.md"))
	if err != nil || !strings.Contains(string(skill), "ctxferry context show") {
		t.Fatalf("Skill: %q %v", skill, err)
	}
	assertBootstrapFile(t, filepath.Join(claude, "SKILL.md"), string(skill))
	if runtime.GOOS != "windows" {
		if target, err := os.Readlink(claude); err != nil || target != filepath.Join("..", "..", ".agents", "skills", "ctxferry") {
			t.Fatalf("Claude Code link: %q %v", target, err)
		}
	}
	assertBootstrapFile(t, instructions, "user instructions\n")
	if got := bootstrapPlan(t, bootstrapRun(t, h, "install")); got.Status != "unchanged" || len(got.Writes) != 0 {
		t.Fatalf("repeat install: %+v", got)
	}

	// A Windows-style copy of the current Skill is still current and is not rewritten.
	windowsSkill := strings.ReplaceAll(string(skill), "\n", "\r\n")
	writeSkillFixture(t, filepath.Join(agents, "SKILL.md"), windowsSkill, 0644)
	if got := bootstrapPlan(t, bootstrapRun(t, h, "install")); got.Status != "unchanged" || len(got.Writes) != 0 {
		t.Fatalf("repeat install with CRLF: %+v", got)
	}
	assertBootstrapFile(t, filepath.Join(agents, "SKILL.md"), windowsSkill)

	// An earlier CtxFerry Skill is updated in place.
	writeSkillFixture(t, filepath.Join(agents, "SKILL.md"), "---\nname: ctxferry\ndescription: old\nmetadata:\n  installed-by: ctxferry-bootstrap\n---\n", 0644)
	got := bootstrapPlan(t, bootstrapRun(t, h, "install"))
	if got.Status != "installed" || len(got.Writes) != 1 || got.Writes[0].Action != "update" {
		t.Fatalf("update: %+v", got)
	}
	assertBootstrapFile(t, filepath.Join(agents, "SKILL.md"), string(skill))

	if got := bootstrapPlan(t, bootstrapRun(t, h, "uninstall", "--dry-run")); got.Status != "planned" || len(got.Writes) != 2 {
		t.Fatalf("uninstall dry run: %+v", got)
	}
	assertBootstrapFile(t, filepath.Join(agents, "SKILL.md"), string(skill))
	if got := bootstrapPlan(t, bootstrapRun(t, h, "uninstall")); got.Status != "uninstalled" {
		t.Fatalf("uninstall: %+v", got)
	}
	assertBootstrapAbsent(t, agents)
	assertBootstrapAbsent(t, claude)
	assertBootstrapFile(t, instructions, "user instructions\n")
	if got := bootstrapPlan(t, bootstrapRun(t, h, "uninstall")); got.Status != "unchanged" {
		t.Fatalf("repeat uninstall: %+v", got)
	}
}

func TestSkillBootstrapLeavesForeignSkillsUnlessForced(t *testing.T) {
	h := testcli.New(t, binary)
	agents, claude := bootstrapPaths(t, h)
	writeSkillFixture(t, filepath.Join(claude, "SKILL.md"), "---\nname: someone-else\n---\n", 0600)
	writeSkillFixture(t, filepath.Join(claude, "notes.md"), "user notes", 0600)

	failure(t, bootstrapRun(t, h, "install"), "skill-name-collision")
	assertBootstrapAbsent(t, agents)
	failure(t, bootstrapRun(t, h, "uninstall"), "skill-name-collision")
	assertBootstrapFile(t, filepath.Join(claude, "notes.md"), "user notes")

	got := bootstrapPlan(t, bootstrapRun(t, h, "install", "--force"))
	if got.Status != "installed" || len(got.Writes) != 2 || got.Writes[1].Action != "replace-and-link" {
		t.Fatalf("forced install: %+v", got)
	}
	assertBootstrapAbsent(t, filepath.Join(claude, "notes.md"))
	if _, err := os.Stat(filepath.Join(claude, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
}

func TestSkillBootstrapCustomClaudeConfig(t *testing.T) {
	h := testcli.New(t, binary)
	config := filepath.Join(skillHome(t, h), "custom-claude")
	h.ExtraEnv = append(h.ExtraEnv, "CLAUDE_CONFIG_DIR="+config)
	agents, _ := bootstrapPaths(t, h)
	claude := filepath.Join(config, "skills", "ctxferry")

	got := bootstrapPlan(t, bootstrapRun(t, h, "install"))
	if len(got.Writes) != 2 || got.Writes[1].Path != claude || got.Writes[1].Target != agents {
		t.Fatalf("custom install: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(claude, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	bootstrapPlan(t, bootstrapRun(t, h, "uninstall"))
	assertBootstrapAbsent(t, claude)
	assertBootstrapAbsent(t, agents)
}
