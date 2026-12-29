package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func harnessHome(t *testing.T) (settings, agents, claudeMD string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	for _, name := range []string{"PI_CODING_AGENT_DIR", "OPENCODE_CONFIG_DIR", "XDG_CONFIG_HOME", "GEMINI_CLI_HOME", "COPILOT_HOME"} {
		t.Setenv(name, "")
	}
	return filepath.Join(home, ".claude", "settings.json"), filepath.Join(home, ".codex", "AGENTS.md"), filepath.Join(home, ".claude", "CLAUDE.md")
}

// Read the mode as reported by the filesystem, including on Windows where
// the writable bit maps to the read-only attribute.
func harnessFilePerm(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestHookInstallKeepsOtherSettings(t *testing.T) {
	settings, _, _ := harnessHome(t)
	a := App{}
	original := `{
  "model": "opus",
  "hooks": {
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "audit"}]}],
    "SessionStart": [{"hooks": [{"type": "command", "command": "echo hi"}]}]
  },
  "env": {"A": "1"}
}`
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	originalMode := harnessFilePerm(t, settings)
	plan, err := a.InstallHook("claude-code", "install", true)
	if err != nil || plan.Status != "planned" || plan.Change.Action != "update" {
		t.Fatalf("dry run: %+v %v", plan, err)
	}
	if b, _ := os.ReadFile(settings); string(b) != original {
		t.Fatal("dry run wrote the settings")
	}
	if plan, err = a.InstallHook("claude-code", "install", false); err != nil || plan.Status != "installed" {
		t.Fatalf("install: %+v %v", plan, err)
	}
	b, _ := os.ReadFile(settings)
	text := string(b)
	for _, want := range []string{`"model": "opus"`, `"command": "audit"`, `"command": "echo hi"`, `"command": "ctxferry context inject --auto-sync"`, `"A": "1"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("settings lost %s:\n%s", want, text)
		}
	}
	if strings.Index(text, `"model"`) > strings.Index(text, `"hooks"`) || strings.Index(text, `"hooks"`) > strings.Index(text, `"env"`) {
		t.Fatalf("key order changed:\n%s", text)
	}
	if mode := harnessFilePerm(t, settings); mode != originalMode {
		t.Fatalf("mode changed from %v to %v", originalMode, mode)
	}
	// Installing again changes nothing.
	if plan, err = a.InstallHook("claude-code", "install", false); err != nil || plan.Status != "unchanged" {
		t.Fatalf("reinstall: %+v %v", plan, err)
	}
	if plan, err = a.InstallHook("claude-code", "uninstall", false); err != nil || plan.Status != "uninstalled" {
		t.Fatalf("uninstall: %+v %v", plan, err)
	}
	b, _ = os.ReadFile(settings)
	if strings.Contains(string(b), "ctxferry") || !strings.Contains(string(b), "echo hi") {
		t.Fatalf("uninstall:\n%s", b)
	}
	if _, err := a.InstallHook("unknown", "install", false); Classify(err).Code != "usage" {
		t.Fatalf("unsupported target: %v", err)
	}
	if err := os.WriteFile(settings, []byte(`{"hooks": [1]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.InstallHook("claude-code", "install", false); Classify(err).Code != "invalid-settings" {
		t.Fatalf("malformed settings: %v", err)
	}
}

func TestHookInstallCreatesSettingsAndRemovesEmptyGroups(t *testing.T) {
	settings, _, _ := harnessHome(t)
	a := App{}
	if _, err := a.InstallHook("claude-code", "install", false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(settings)
	if !strings.Contains(string(b), `"SessionStart"`) {
		t.Fatal(string(b))
	}
	if _, err := a.InstallHook("claude-code", "uninstall", false); err != nil {
		t.Fatal(err)
	}
	if b, _ = os.ReadFile(settings); strings.TrimSpace(string(b)) != "{}" {
		t.Fatalf("empty hook groups remain: %s", b)
	}
}

func TestBootstrapManagesInstructionsAndHook(t *testing.T) {
	settings, agents, claudeMD := harnessHome(t)
	if err := os.MkdirAll(filepath.Dir(claudeMD), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeMD, []byte("# My rules\n\nBe terse.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := App{}
	// By default the snippet is only suggested.
	plan, err := a.BootstrapAgentEntry("install", BootstrapOptions{})
	if err != nil || len(plan.Instructions) != 2 || plan.Instructions[0].Action != "suggest" || len(plan.Hooks) != 0 || plan.Snippet != InstructionSnippet {
		t.Fatalf("default install: %+v %v", plan, err)
	}
	if _, err := os.Stat(agents); !os.IsNotExist(err) {
		t.Fatal("default install wrote instructions")
	}
	plan, err = a.BootstrapAgentEntry("install", BootstrapOptions{Instructions: true, Hook: true})
	if err != nil || plan.Instructions[0].Action != "insert" || plan.Instructions[1].Action != "insert" || len(plan.Hooks) != 1 || plan.Hooks[0].Target != "claude-code" || plan.Hooks[0].Status != "installed" {
		t.Fatalf("install with instructions and hook: %+v %v", plan, err)
	}
	b, _ := os.ReadFile(claudeMD)
	if !strings.HasPrefix(string(b), "# My rules\n\nBe terse.\n\n"+instructionsBegin) || strings.Count(string(b), instructionsBegin) != 1 {
		t.Fatalf("CLAUDE.md:\n%s", b)
	}
	if b, _ := os.ReadFile(agents); string(b) != InstructionSnippet {
		t.Fatalf("AGENTS.md:\n%s", b)
	}
	// An edited block is restored; a second install changes nothing else.
	if err := os.WriteFile(agents, []byte(strings.Replace(InstructionSnippet, "## CtxFerry", "## Edited", 1)+"\nAfter.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if plan, err = a.BootstrapAgentEntry("install", BootstrapOptions{Instructions: true}); err != nil || plan.Instructions[1].Action != "update" || plan.Instructions[0].Action != "unchanged" {
		t.Fatalf("reinstall: %+v %v", plan, err)
	}
	if b, _ := os.ReadFile(agents); string(b) != InstructionSnippet+"\nAfter.\n" {
		t.Fatalf("updated AGENTS.md: %q", b)
	}
	if plan, err = a.BootstrapAgentEntry("uninstall", BootstrapOptions{}); err != nil || plan.Status != "uninstalled" || len(plan.Hooks) != 1 {
		t.Fatalf("uninstall: %+v %v", plan, err)
	}
	if b, _ := os.ReadFile(claudeMD); string(b) != "# My rules\n\nBe terse.\n" {
		t.Fatalf("CLAUDE.md after uninstall: %q", b)
	}
	if b, _ := os.ReadFile(agents); string(b) != "After.\n" {
		t.Fatalf("AGENTS.md after uninstall: %q", b)
	}
	if b, _ := os.ReadFile(settings); strings.Contains(string(b), "ctxferry") {
		t.Fatalf("hook left behind: %s", b)
	}
	// A broken block is reported rather than guessed at.
	if err := os.WriteFile(agents, []byte(instructionsBegin+"\nno end\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.BootstrapAgentEntry("install", BootstrapOptions{Instructions: true}); Classify(err).Code != "invalid-instructions" {
		t.Fatalf("unmatched markers: %v", err)
	}
}

// A configuration file linked from a dotfiles repository stays a link; the
// file it names receives the change.
func TestWriteUserFileKeepsSymlinks(t *testing.T) {
	dir := t.TempDir()
	dotfiles := filepath.Join(dir, "dotfiles", "CLAUDE.md")
	if err := os.MkdirAll(filepath.Dir(dotfiles), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dotfiles, []byte("# Mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	originalMode := harnessFilePerm(t, dotfiles)
	link := filepath.Join(dir, "CLAUDE.md")
	if err := os.Symlink(dotfiles, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if err := writeUserFile(link, []byte("# Mine\nmanaged\n")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced: %v %v", info, err)
	}
	got, err := os.ReadFile(dotfiles)
	if err != nil || string(got) != "# Mine\nmanaged\n" {
		t.Fatalf("link target: %q %v", got, err)
	}
	if mode := harnessFilePerm(t, dotfiles); mode != originalMode {
		t.Fatalf("target mode changed from %v to %v", originalMode, mode)
	}
	dangling := filepath.Join(dir, "settings.json")
	if err := os.Symlink(filepath.Join(dir, "missing", "settings.json"), dangling); err != nil {
		t.Fatal(err)
	}
	if err := writeUserFile(dangling, []byte("{}")); Classify(err).Code != "invalid-path" {
		t.Fatalf("dangling link: %v", err)
	}
}

func TestCodexHookSharesItsFileAndAsksForTrust(t *testing.T) {
	settings, agents, _ := harnessHome(t)
	hooks := filepath.Join(filepath.Dir(agents), "hooks.json")
	if err := os.MkdirAll(filepath.Dir(hooks), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hooks, []byte(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"other"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := App{}
	if d, err := a.ReadAgentDelivery(); err != nil || hookState(d, "codex") != "missing" {
		t.Fatalf("another hook is not ours: %+v %v", d, err)
	}
	plan, err := a.InstallHook("codex", "install", false)
	if err != nil || plan.Status != "installed" || plan.Path != hooks || !strings.Contains(plan.Next, "/hooks") {
		t.Fatalf("install: %+v %v", plan, err)
	}
	b, _ := os.ReadFile(hooks)
	for _, want := range []string{`"command": "other"`, `"command": "ctxferry context inject --auto-sync"`, `"additionalContextLimit": 0`} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("hooks.json lacks %s:\n%s", want, b)
		}
	}
	if _, err := os.Stat(settings); !os.IsNotExist(err) {
		t.Fatal("the Codex hook touched Claude Code's settings")
	}
	if d, err := a.ReadAgentDelivery(); err != nil || hookState(d, "codex") != "present" || hookState(d, "claude-code") != "missing" {
		t.Fatalf("delivery: %+v %v", d, err)
	}
	un, err := a.BootstrapAgentEntry("uninstall", BootstrapOptions{})
	if err != nil || len(un.Hooks) != 1 || un.Hooks[0].Target != "codex" {
		t.Fatalf("uninstall: %+v %v", un, err)
	}
	if b, _ := os.ReadFile(hooks); strings.Contains(string(b), "ctxferry") || !strings.Contains(string(b), "other") {
		t.Fatalf("after uninstall: %s", b)
	}
}
