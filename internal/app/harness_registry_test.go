package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeHome(t *testing.T, path, text string) {
	t.Helper()
	path = filepath.Join(os.Getenv("HOME"), filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readHome(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Every harness installs, reports and removes its hook the same way, and
// installing twice changes nothing.
func TestEveryHarnessHookRoundTrips(t *testing.T) {
	for _, h := range harnesses {
		t.Run(h.name, func(t *testing.T) {
			harnessHome(t)
			a := App{}
			dry, err := a.InstallHook(h.name, "install", true)
			if err != nil || dry.Status != "planned" || dry.Change.Action != "insert" {
				t.Fatalf("dry run: %+v %v", dry, err)
			}
			if _, err := os.Stat(dry.Path); !os.IsNotExist(err) {
				t.Fatal("dry run wrote the file")
			}
			if plan, err := a.InstallHook(h.name, "install", false); err != nil || plan.Status != "installed" {
				t.Fatalf("install: %+v %v", plan, err)
			}
			b, _ := os.ReadFile(dry.Path)
			if !strings.Contains(string(b), "--auto-sync") || !strings.Contains(string(b), "ctxferry") || strings.HasSuffix(dry.Path, ".json") && !json.Valid(b) {
				t.Fatalf("written file: %s", b)
			}
			if plan, err := a.InstallHook(h.name, "install", false); err != nil || plan.Status != "unchanged" {
				t.Fatalf("reinstall: %+v %v", plan, err)
			}
			if d, err := a.ReadAgentDelivery(); err != nil || hookState(d, h.name) != "present" {
				t.Fatalf("delivery: %+v %v", d, err)
			}
			if plan, err := a.InstallHook(h.name, "uninstall", false); err != nil || plan.Status != "uninstalled" {
				t.Fatalf("uninstall: %+v %v", plan, err)
			}
			if d, err := a.ReadAgentDelivery(); err != nil || hookState(d, h.name) != "missing" {
				t.Fatalf("delivery after uninstall: %+v %v", d, err)
			}
		})
	}
}

func TestManagedPluginIsUpdatedAndForeignOneIsKept(t *testing.T) {
	harnessHome(t)
	a := App{}
	const path = ".pi/agent/extensions/ctxferry.ts"
	writeHome(t, path, managedFileMarker+"\n// an earlier version\n")
	if d, _ := a.ReadAgentDelivery(); hookState(d, "pi") != "stale" {
		t.Fatalf("earlier version: %s", hookState(d, "pi"))
	}
	if plan, err := a.InstallHook("pi", "install", false); err != nil || plan.Change.Action != "update" || readHome(t, path) != piExtension {
		t.Fatalf("update: %+v %v", plan, err)
	}
	writeHome(t, path, "export default () => {}\n")
	if _, err := a.InstallHook("pi", "install", false); Classify(err).Code != "hook-file-collision" {
		t.Fatalf("foreign file: %v", err)
	}
	if plan, err := a.InstallHook("pi", "uninstall", false); err != nil || plan.Status != "unchanged" || readHome(t, path) != "export default () => {}\n" {
		t.Fatalf("uninstall touched a foreign file: %+v %v", plan, err)
	}
}

func TestCursorHookKeepsOtherHooks(t *testing.T) {
	harnessHome(t)
	writeHome(t, ".cursor/hooks.json", `{"version":1,"hooks":{"sessionStart":[{"command":"other"}],"stop":[{"command":"bell"}]}}`)
	a := App{}
	if _, err := a.InstallHook("cursor", "install", false); err != nil {
		t.Fatal(err)
	}
	if text := readHome(t, ".cursor/hooks.json"); !strings.Contains(text, `"other"`) || !strings.Contains(text, `"bell"`) || !strings.Contains(text, "--format cursor") {
		t.Fatal(text)
	}
	if _, err := a.InstallHook("cursor", "uninstall", false); err != nil {
		t.Fatal(err)
	}
	if text := readHome(t, ".cursor/hooks.json"); !strings.Contains(text, `"other"`) || strings.Contains(text, "ctxferry") {
		t.Fatal(text)
	}
}

func instructionPath(t *testing.T, name string) string {
	t.Helper()
	h, err := findHarness(name)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := h.instructionPaths()
	if err != nil || len(paths) == 0 {
		t.Fatalf("%s: %v %v", name, paths, err)
	}
	rel, err := filepath.Rel(os.Getenv("HOME"), paths[0])
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(rel)
}

// The block goes in the file the harness reads, and never in a new one that
// would hide the user's own.
func TestInstructionFileInEffect(t *testing.T) {
	harnessHome(t)
	want := func(name, path string) {
		t.Helper()
		if got := instructionPath(t, name); got != path {
			t.Errorf("%s: %s, want %s", name, got, path)
		}
	}
	want("pi", ".pi/agent/AGENTS.md")
	writeHome(t, ".pi/agent/CLAUDE.md", "mine")
	want("pi", ".pi/agent/CLAUDE.md")
	writeHome(t, ".pi/agent/AGENTS.override.md", "mine")
	want("pi", ".pi/agent/AGENTS.override.md")
	want("codex", ".codex/AGENTS.md")
	writeHome(t, ".codex/AGENTS.override.md", "mine")
	want("codex", ".codex/AGENTS.override.md")
	want("opencode", ".claude/CLAUDE.md")
	writeHome(t, ".config/opencode/AGENTS.md", "mine")
	want("opencode", ".config/opencode/AGENTS.md")
	want("gemini-cli", ".gemini/GEMINI.md")
	writeHome(t, ".gemini/settings.json", `{"context":{"fileName":["AGENTS.md"]}}`)
	want("gemini-cli", ".gemini/AGENTS.md")
	writeHome(t, ".gemini/settings.json", `{"context":{"fileName":["AGENTS.md","GEMINI.md"]}}`)
	want("gemini-cli", ".gemini/GEMINI.md")
	want("copilot-cli", ".copilot/copilot-instructions.md")
}

func TestBootstrapServesDetectedAndNamedHarnesses(t *testing.T) {
	harnessHome(t)
	a := App{}
	exists := func(path string) bool {
		_, err := os.Stat(filepath.Join(os.Getenv("HOME"), filepath.FromSlash(path)))
		return err == nil
	}
	writeHome(t, ".pi/agent/settings.json", "{}")
	writeHome(t, ".cursor/cli-config.json", "{}")
	plan, err := a.BootstrapAgentEntry("install", BootstrapOptions{Instructions: true, Hook: true})
	if err != nil || len(plan.Instructions) != 3 {
		t.Fatalf("install: %+v %v", plan, err)
	}
	if !exists(".pi/agent/AGENTS.md") || !exists(".pi/agent/extensions/ctxferry.ts") || exists(".cursor/hooks.json") || exists(".gemini") || exists(".copilot") || exists(".codex/hooks.json") {
		t.Fatalf("wrong files: %+v", plan)
	}
	if plan, err = a.BootstrapAgentEntry("install", BootstrapOptions{Hook: true, Harnesses: []string{"cursor", "copilot-cli"}}); err != nil || len(plan.Hooks) != 2 {
		t.Fatalf("named: %+v %v", plan, err)
	}
	if _, err = a.BootstrapAgentEntry("install", BootstrapOptions{Harnesses: []string{"nope"}}); Classify(err).Code != "usage" {
		t.Fatalf("unknown: %v", err)
	}
	// A settings file only its harness can parse does not block removal.
	writeHome(t, ".gemini/settings.json", "{ // comment\n}")
	if plan, err = a.BootstrapAgentEntry("uninstall", BootstrapOptions{}); err != nil || len(plan.Hooks) != 4 {
		t.Fatalf("uninstall: %+v %v", plan, err)
	}
	if exists(".pi/agent/extensions/ctxferry.ts") || exists(".copilot/hooks/ctxferry.json") {
		t.Fatal("uninstall left a plugin behind")
	}
}

func TestSkillTargetNamesSelectTheSharedDirectory(t *testing.T) {
	harnessHome(t)
	shared, err := skillTarget(sharedSkills)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range HarnessNames() {
		if got, err := skillTarget(name); err != nil || (got == shared) == (name == "claude-code") {
			t.Errorf("%s: %s %v", name, got, err)
		}
	}
	if _, err := skillTarget("nope"); Classify(err).Code != "usage" {
		t.Errorf("unknown target: %v", err)
	}
}

func TestFormatInjection(t *testing.T) {
	for format, want := range map[string]string{
		"markdown":    "a \"b\"",
		"gemini-cli":  `{"hookSpecificOutput":{"additionalContext":"a \"b\"","hookEventName":"SessionStart"}}` + "\n",
		"copilot-cli": `{"additionalContext":"a \"b\""}` + "\n",
		"cursor":      `{"additional_context":"a \"b\""}` + "\n",
	} {
		if got, err := FormatInjection(format, `a "b"`); err != nil || got != want {
			t.Errorf("%s: %s %v", format, got, err)
		}
		if got, _ := FormatInjection(format, ""); format != "markdown" && got != "{}\n" {
			t.Errorf("%s with nothing to say: %q", format, got)
		}
	}
	if _, err := FormatInjection("xml", ""); Classify(err).Code != "usage" {
		t.Error(err)
	}
}

func TestLongContextIsMarkedAtBothEnds(t *testing.T) {
	if short := strings.Repeat("x", longContext); markLongContext(short) != short {
		t.Error("a context within the limit was changed")
	}
	long := markLongContext(strings.Repeat("x", longContext+1))
	if !strings.HasPrefix(long, "<!-- ctxferry: this context is long (10001 characters)") || !strings.Contains(long[len(long)-300:], "end of the context") {
		t.Errorf("%q … %q", long[:200], long[len(long)-300:])
	}
	hook := DeliveryEntry{State: "present"}
	d := AgentDelivery{Harnesses: []HarnessDelivery{{Name: "claude-code", Hook: &hook}, {Name: "codex", Hook: &hook}}}
	if got := hookLimitWarning(d, longContext+1); !strings.Contains(got, "Claude Code") || strings.Contains(got, "Codex") {
		t.Error(got)
	}
	if got := hookLimitWarning(d, longContext); got != "" {
		t.Error(got)
	}
}

// OpenCode reads Claude Code's CLAUDE.md, which must not make it look set up
// where it is not installed.
func TestSharedInstructionFileNeedsTheHarness(t *testing.T) {
	harnessHome(t)
	a := App{}
	if _, err := a.BootstrapAgentEntry("install", BootstrapOptions{Instructions: true}); err != nil {
		t.Fatal(err)
	}
	d, err := a.ReadAgentDelivery()
	if err != nil || deliveryOf(d, "opencode").Relevant() || strings.Contains(deliveryCheck(d, true).Evidence, "OpenCode") {
		t.Fatalf("absent OpenCode: %+v %v", deliveryOf(d, "opencode"), err)
	}
	writeHome(t, ".config/opencode/opencode.json", "{}")
	if d, err = a.ReadAgentDelivery(); err != nil || !deliveryOf(d, "opencode").Delivered() {
		t.Fatalf("installed OpenCode: %+v %v", deliveryOf(d, "opencode"), err)
	}
}

// A hooks file that runs context inject beside the user's own hooks is the
// user's: neither install nor uninstall may touch it.
func TestCopilotHookFileWithOtherHooksIsKept(t *testing.T) {
	harnessHome(t)
	home := os.Getenv("HOME")
	a := App{}
	const file = ".copilot/hooks/ctxferry.json"
	command := `{"type":"command","command":"` + InjectCommand + ` --format copilot-cli"}`
	for name, text := range map[string]string{
		"second hook":   `{"version":1,"hooks":{"sessionStart":[` + command + `,{"type":"command","command":"mine"}]}}`,
		"other event":   `{"version":1,"hooks":{"sessionStart":[` + command + `],"sessionEnd":[{"type":"command","command":"mine"}]}}`,
		"other setting": `{"version":1,"hooks":{"sessionStart":[{"type":"command","command":"` + InjectCommand + `","timeoutSec":5}]}}`,
	} {
		writeHome(t, file, text)
		for _, action := range []string{"install", "uninstall"} {
			_, err := a.BootstrapAgentEntry(action, BootstrapOptions{Hook: true, Harnesses: []string{"copilot-cli"}})
			if action == "install" && (err == nil || !strings.Contains(err.Error(), "did not write it")) {
				t.Errorf("%s: install did not refuse: %v", name, err)
			}
			if raw, readErr := os.ReadFile(filepath.Join(home, file)); readErr != nil || string(raw) != text {
				t.Fatalf("%s: %s changed the file: %s %v", name, action, raw, readErr)
			}
		}
	}
	// An older managed file is still updated and removed.
	writeHome(t, file, `{"version":1,"hooks":{"sessionStart":[{"type":"command","command":"`+InjectCommand+`"}]}}`)
	if _, err := a.BootstrapAgentEntry("install", BootstrapOptions{Hook: true, Harnesses: []string{"copilot-cli"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.BootstrapAgentEntry("uninstall", BootstrapOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, file)); !os.IsNotExist(err) {
		t.Fatalf("managed file left behind: %v", err)
	}
}

// Gemini CLI accepts comments in its settings. They are read, and never lost.
func TestGeminiSettingsWithComments(t *testing.T) {
	harnessHome(t)
	home := os.Getenv("HOME")
	a := App{}
	const file = ".gemini/settings.json"
	gemini := BootstrapOptions{Hook: true, Instructions: true, Harnesses: []string{"gemini-cli"}}
	text := `{
  // my "names"
  "context": {"fileName": "AGENTS.md"}, /* a // b */
  "url": "https://example.com/*x*/"
}`
	writeHome(t, file, text)
	h, _ := findHarness("gemini-cli")
	if paths, err := h.instructionPaths(); err != nil || paths[0] != filepath.Join(home, ".gemini", "AGENTS.md") {
		t.Fatalf("fileName ignored: %v %v", paths, err)
	}
	if _, err := a.BootstrapAgentEntry("install", gemini); err == nil || !strings.Contains(err.Error(), "by hand") || !strings.Contains(err.Error(), "--format gemini-cli") {
		t.Fatalf("commented settings: %v", err)
	}
	if raw, _ := os.ReadFile(filepath.Join(home, file)); string(raw) != text {
		t.Fatalf("settings changed: %s", raw)
	}
	// With the entry added by hand, install has nothing left to do there.
	text = strings.Replace(text, `"url"`, `"hooks": {"SessionStart": [`+string(h.hook.entry)+`]}, "url"`, 1)
	writeHome(t, file, text)
	if _, err := a.BootstrapAgentEntry("install", gemini); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(home, file)); string(raw) != text {
		t.Fatalf("settings changed: %s", raw)
	}
	if plain := `{"a":"\\","b":"\"//","c":"/*"}`; string(withoutComments([]byte(plain))) != plain {
		t.Fatal("text inside strings was taken for a comment")
	}
}

// Pi stops at the first name that exists, so the block must join that file
// rather than create one that hides it.
func TestPiInstructionsJoinTheFilePiReads(t *testing.T) {
	for _, name := range []string{"AGENTS.MD", "CLAUDE.MD", "CLAUDE.md"} {
		harnessHome(t)
		writeHome(t, ".pi/agent/"+name, "mine\n")
		a := App{}
		if _, err := a.BootstrapAgentEntry("install", BootstrapOptions{Instructions: true, Harnesses: []string{"pi"}}); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(os.Getenv("HOME"), ".pi", "agent")
		files, _ := os.ReadDir(dir)
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(files) != 1 || !strings.HasPrefix(string(raw), "mine\n") || !strings.Contains(string(raw), InjectCommand) {
			t.Fatalf("%s: %v %q %v", name, files, raw, err)
		}
		if _, err := a.BootstrapAgentEntry("uninstall", BootstrapOptions{}); err != nil {
			t.Fatal(err)
		}
		if raw, _ = os.ReadFile(filepath.Join(dir, name)); strings.Contains(string(raw), InjectCommand) {
			t.Fatalf("%s: block left behind: %q", name, raw)
		}
	}
	harnessHome(t)
	writeHome(t, ".pi/agent/AGENTS.override.md", "")
	h, _ := findHarness("pi")
	if paths, err := h.instructionPaths(); err != nil || filepath.Base(paths[0]) != "AGENTS.override.md" {
		t.Fatalf("empty override: %v %v", paths, err)
	}
}

// OpenCode reads its own AGENTS.md if it exists, even empty, and takes its
// whole configuration from OPENCODE_CONFIG_DIR when that is set.
func TestOpenCodeFilesFollowItsConfiguration(t *testing.T) {
	harnessHome(t)
	home := os.Getenv("HOME")
	h, _ := findHarness("opencode")
	want := func(label, path string) {
		t.Helper()
		if paths, err := h.instructionPaths(); err != nil || paths[0] != path {
			t.Fatalf("%s: %v %v, want %s", label, paths, err, path)
		}
	}
	writeHome(t, ".claude/CLAUDE.md", "mine\n")
	want("no AGENTS.md", filepath.Join(home, ".claude", "CLAUDE.md"))
	writeHome(t, ".config/opencode/AGENTS.md", "")
	want("empty AGENTS.md", filepath.Join(home, ".config", "opencode", "AGENTS.md"))

	profile := filepath.Join(home, "profile")
	t.Setenv("OPENCODE_CONFIG_DIR", profile)
	want("profile without AGENTS.md", filepath.Join(home, ".claude", "CLAUDE.md"))
	writeHome(t, "profile/AGENTS.md", "mine\n")
	want("profile", filepath.Join(profile, "AGENTS.md"))
	a := App{}
	if _, err := a.BootstrapAgentEntry("install", BootstrapOptions{Hook: true, Harnesses: []string{"opencode"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(profile, "plugins", "ctxferry.js")); err != nil {
		t.Fatal(err)
	}
}

func TestPiApprovalExtensionMatchesAgentVariables(t *testing.T) {
	harnessHome(t)
	plan, err := (App{}).InstallHook("pi", "install", false)
	if err != nil {
		t.Fatal(err)
	}
	markers, _ := json.Marshal(AgentVariables())
	for _, want := range []string{managedFileMarker, "AGENT_MARKERS: string[] = " + string(markers), `pi.on("tool_result"`, `pi.registerCommand("ctxferry-approve"`, `["trust", "pending"]`, "CTXFERRY_APPROVED_VIA", `["trust", "deny", key(r)`, `"--request", r.requestId`} {
		if !strings.Contains(plan.Content, want) {
			t.Fatalf("extension missing %s", want)
		}
	}
	if err := os.WriteFile(plan.Path, []byte(strings.Replace(plan.Content, string(markers), "[]", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if d, err := (App{}).ReadAgentDelivery(); err != nil || hookState(d, "pi") != "stale" {
		t.Fatal(d, err)
	}
}
