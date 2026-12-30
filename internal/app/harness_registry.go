package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The harness registry is the one place that knows a coding agent by name:
// where it keeps its configuration, which instruction file it reads, how it
// takes context at session start and which variables mark its commands.
// Bootstrap, hook install, doctor, the desktop and the approval gate all read
// it, so supporting another harness means adding one entry here.

type harness struct {
	name, label string
	// markers are variables the harness sets in the commands it runs.
	markers []string
	// home is the harness's user-level configuration directory.
	home func() (string, error)
	// always marks the harnesses bootstrap serves even before their
	// configuration directory exists.
	always bool
	// instructions lists the user-level instruction files under home that may
	// hold the managed block, the one the harness reads first. Nil when the
	// harness has no such file.
	instructions func(home string) ([]string, error)
	hook         *harnessHook
	dialog       *harnessDialog
}

// harnessDialog is how a harness shows the form ctxferry mcp asks with. Only
// harnesses tested live have one: what a form shows and who answers it
// differs between them and with their permission mode (ADR 0007).
type harnessDialog struct {
	// client is the name the harness gives itself as an MCP client.
	client string
	// durations offers to approve for a time as well. It needs a harness that
	// leaves such a choice to a person in every permission mode.
	durations bool
}

// harnessHook is how a harness runs context inject at session start: an entry
// in a JSON hooks file it shares with other hooks, or a file of our own.
type harnessHook struct {
	file string // relative to the harness's home
	// event and entry are the managed entry of a shared hooks file.
	event string
	entry json.RawMessage
	// flat: entries are commands themselves, not groups of commands.
	flat bool
	// version is the top-level version a new hooks file needs, or 0.
	version int
	// content is the whole of a file only CtxFerry writes; owned recognizes
	// any version of it, and nothing that holds someone else's hooks.
	content string
	owned   func(text string) bool
	// limit is how many characters of hook output reach the model whole; 0
	// means no limit that matters.
	limit int
	// manual hooks are installed only by name, never by bootstrap --hook.
	manual bool
	// next is what the user must still do after an install; caveat is what a
	// registered hook does not prove.
	next, caveat string
}

func homeDir(env, relative string) func() (string, error) {
	return func() (string, error) { return agentConfigHome(env, relative) }
}

func hookGroup(command, extra string) json.RawMessage {
	return json.RawMessage(`{"hooks":[{"type":"command","command":"` + command + `"` + extra + `}]}`)
}

var harnesses = []harness{
	{name: "claude-code", label: "Claude Code", markers: []string{"CLAUDECODE", "CLAUDE_CODE_SESSION_ID"},
		home: homeDir("CLAUDE_CONFIG_DIR", ".claude"), always: true, instructions: firstOf("CLAUDE.md"),
		dialog: &harnessDialog{client: "claude-code", durations: true},
		// Claude Code replaces longer hook output with a short preview.
		hook: &harnessHook{file: "settings.json", event: "SessionStart", entry: hookGroup(hookInjectCommand, ""), limit: 10000}},
	{name: "codex", label: "Codex", markers: []string{"CODEX_THREAD_ID"},
		home: homeDir("CODEX_HOME", ".codex"), always: true, instructions: firstOf("AGENTS.override.md", "AGENTS.md"),
		// Without approvals or sandbox, Codex accepts an empty form by itself
		// and declines one with a choice.
		dialog: &harnessDialog{client: "codex-mcp-client"},
		// Codex shortens hook output over 2500 tokens to a preview unless the
		// limit is 0. The overlay must arrive whole, like an AGENTS.md.
		hook: &harnessHook{file: "hooks.json", event: "SessionStart", entry: hookGroup(hookInjectCommand, `,"additionalContextLimit":0`),
			next:   "Codex skips new hooks until you approve them: run /hooks in Codex and trust this one",
			caveat: "Codex runs its hook only once trusted in /hooks, which is not checked"}},
	{name: "pi", label: "Pi", markers: []string{"PI_CODING_AGENT", "PI_SESSION_ID"},
		home:         homeDir("PI_CODING_AGENT_DIR", filepath.Join(".pi", "agent")),
		instructions: firstExisting("AGENTS.override.md", "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"),
		hook: &harnessHook{file: filepath.Join("extensions", "ctxferry.ts"), owned: hasManagedMarker,
			next: "Run /reload in an open Pi session, or start a new one"}},
	{name: "opencode", label: "OpenCode", markers: []string{"OPENCODE_SESSION_ID", "OPENCODE"},
		home: openCodeHome, instructions: openCodeInstructions,
		hook: &harnessHook{file: filepath.Join("plugins", "ctxferry.js"), content: openCodePlugin, owned: hasManagedMarker,
			next: "Restart OpenCode to load the plugin"}},
	{name: "gemini-cli", label: "Gemini CLI", markers: []string{"GEMINI_CLI"},
		home: geminiHome, instructions: geminiInstructions,
		hook: &harnessHook{file: "settings.json", event: "SessionStart", entry: hookGroup(hookInjectCommand+" --format gemini-cli", `,"name":"ctxferry"`)}},
	{name: "copilot-cli", label: "Copilot CLI", markers: []string{"COPILOT_AGENT_SESSION_ID", "COPILOT_CLI"},
		home: homeDir("COPILOT_HOME", ".copilot"), instructions: firstOf("copilot-instructions.md"),
		hook: &harnessHook{file: filepath.Join("hooks", "ctxferry.json"), owned: onlyManagedHook,
			content: `{
  "version": 1,
  "hooks": {
    "sessionStart": [
      {
        "type": "command",
        "command": "` + hookInjectCommand + ` --format copilot-cli"
      }
    ]
  }
}
`}},
	// Cursor keeps user rules in its settings, not in a file.
	{name: "cursor", label: "Cursor", markers: []string{"CURSOR_AGENT"},
		home: homeDir("", ".cursor"),
		hook: &harnessHook{file: "hooks.json", event: "sessionStart", entry: json.RawMessage(`{"command":"` + hookInjectCommand + ` --format cursor"}`),
			flat: true, version: 1, manual: true,
			next:   "Some Cursor versions drop the context a sessionStart hook returns: start a session and ask whether it sees the CtxFerry context",
			caveat: "some Cursor versions drop the context its hook returns, which is not checked"}},
}

// otherMarkers belong to agents without a registry entry. AI_AGENT is the
// generic marker, so it comes last.
var otherMarkers = []struct{ variable, agent string }{
	{"ANTIGRAVITY_AGENT", "Antigravity"},
	{"GROK_AGENT", "Grok Build"},
	{"HERMES_SESSION_KEY", "Hermes"},
	{"AI_AGENT", "a coding agent"},
}

// agentMarker carries the calling agent's name into an exec child, whose
// environment holds none of the harness's own variables.
const agentMarker = "CTXFERRY_AGENT"

// AgentVariables are the variables that mark an agent's session, for tests
// that must behave the same when an agent runs them.
func AgentVariables() []string {
	out := []string{agentMarker}
	for _, h := range harnesses {
		out = append(out, h.markers...)
	}
	for _, m := range otherMarkers {
		out = append(out, m.variable)
	}
	return out
}

// AgentSession names the coding agent this process runs under, or "".
func AgentSession() string {
	if agent := os.Getenv(agentMarker); agent != "" {
		return agent
	}
	for _, h := range harnesses {
		for _, variable := range h.markers {
			if os.Getenv(variable) != "" {
				return h.label
			}
		}
	}
	for _, m := range otherMarkers {
		if os.Getenv(m.variable) != "" {
			return m.agent
		}
	}
	return ""
}

// ApprovalDialog reports whether ctxferry mcp may ask through the dialogs of
// an MCP client, under which surface it logs the answers, and whether an
// answer may approve for a time.
func ApprovalDialog(client string) (surface string, durations, ok bool) {
	for _, h := range harnesses {
		if h.dialog != nil && h.dialog.client == client {
			return h.name + "-mcp", h.dialog.durations, true
		}
	}
	return "", false, false
}

// HarnessNames lists the harnesses in registry order.
func HarnessNames() []string {
	out := make([]string, len(harnesses))
	for i, h := range harnesses {
		out[i] = h.name
	}
	return out
}

// HarnessLabel is a harness's display name.
func HarnessLabel(name string) string {
	if h, err := findHarness(name); err == nil {
		return h.label
	}
	return name
}

func findHarness(name string) (harness, error) {
	for _, h := range harnesses {
		if h.name == name {
			return h, nil
		}
	}
	return harness{}, Fail("usage", "unknown agent "+name+"; choose one of "+strings.Join(HarnessNames(), ", "))
}

// detected reports that the harness's configuration directory exists.
func (h harness) detected() bool {
	home, err := h.home()
	if err != nil {
		return false
	}
	info, err := os.Stat(home)
	return err == nil && info.IsDir()
}

// ownsFile reports a file inside the harness's configuration directory.
func (h harness) ownsFile(path string) bool {
	home, err := h.home()
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(home, path)
	return err == nil && filepath.IsLocal(rel)
}

func (h harness) hookPath() (string, error) {
	home, err := h.home()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, h.hook.file), nil
}

// instructionPaths returns the files that may hold the managed block, the one
// in effect first, or nil.
func (h harness) instructionPaths() ([]string, error) {
	if h.instructions == nil {
		return nil, nil
	}
	home, err := h.home()
	if err != nil {
		return nil, err
	}
	return h.instructions(home)
}

// firstOf is for harnesses that read only the first of the named files that
// has content. AGENTS.md is created when none does, unless another name is
// the only choice.
func firstOf(names ...string) func(string) ([]string, error) {
	return firstMatching(hasContent, names)
}

// firstExisting is for harnesses that stop at the first of the named files
// that exists, even an empty one.
func firstExisting(names ...string) func(string) ([]string, error) {
	return firstMatching(isFile, names)
}

func firstMatching(match func(string) bool, names []string) func(string) ([]string, error) {
	return func(home string) ([]string, error) {
		var paths []string
		var seen []os.FileInfo
		for _, name := range names {
			path := filepath.Join(home, name)
			if info, err := os.Stat(path); err == nil {
				// Names that differ in case are one file on some systems.
				if slices.ContainsFunc(seen, func(o os.FileInfo) bool { return os.SameFile(o, info) }) {
					continue
				}
				seen = append(seen, info)
			}
			paths = append(paths, path)
		}
		effective := slices.IndexFunc(paths, match)
		if effective < 0 {
			effective = max(0, slices.Index(paths, filepath.Join(home, "AGENTS.md")))
		}
		return moveToFront(paths, effective), nil
	}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func hasContent(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func moveToFront(paths []string, i int) []string {
	first := paths[i]
	return append([]string{first}, slices.Delete(slices.Clone(paths), i, i+1)...)
}

func openCodeHome() (string, error) {
	if os.Getenv("OPENCODE_CONFIG_DIR") != "" {
		return agentConfigHome("OPENCODE_CONFIG_DIR", "")
	}
	base, err := agentConfigHome("XDG_CONFIG_HOME", ".config")
	return filepath.Join(base, "opencode"), err
}

// openCodeInstructions: OpenCode reads ~/.claude/CLAUDE.md until it has an
// AGENTS.md of its own. Creating that file would hide the user's CLAUDE.md
// from it, so the block goes where OpenCode already looks. Even an empty
// AGENTS.md hides it.
func openCodeInstructions(home string) ([]string, error) {
	own := filepath.Join(home, "AGENTS.md")
	shared, err := agentConfigHome("", filepath.Join(".claude", "CLAUDE.md"))
	if err != nil {
		return nil, err
	}
	if isFile(own) || !hasContent(shared) && os.Getenv("CLAUDE_CONFIG_DIR") != "" {
		return []string{own}, nil
	}
	return []string{shared, own}, nil
}

func geminiHome() (string, error) {
	base, err := agentConfigHome("GEMINI_CLI_HOME", "")
	return filepath.Join(base, ".gemini"), err
}

// geminiInstructions honours context.fileName, which renames GEMINI.md. Gemini
// CLI reads every name listed there.
func geminiInstructions(home string) ([]string, error) {
	names := []string{"GEMINI.md"}
	var settings struct {
		Context struct {
			FileName json.RawMessage `json:"fileName"`
		} `json:"context"`
	}
	if raw, err := os.ReadFile(filepath.Join(home, "settings.json")); err == nil && json.Unmarshal(withoutComments(raw), &settings) == nil {
		var one string
		var many []string
		if json.Unmarshal(settings.Context.FileName, &one) == nil && one != "" {
			many = []string{one}
		} else {
			_ = json.Unmarshal(settings.Context.FileName, &many)
		}
		many = slices.DeleteFunc(many, func(name string) bool { return name == "" || filepath.Base(name) != name })
		if len(many) > 0 && !slices.Contains(many, "GEMINI.md") {
			names = append(many, names...)
		}
	}
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(home, name)
	}
	return paths, nil
}

// selectHarnesses returns the named harnesses, or by default the ones always
// served and those detected on this device.
func selectHarnesses(names []string) ([]harness, error) {
	if len(names) == 0 {
		return slices.DeleteFunc(slices.Clone(harnesses), func(h harness) bool { return !h.always && !h.detected() }), nil
	}
	var out []harness
	for _, name := range names {
		h, err := findHarness(name)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(out, func(o harness) bool { return o.name == name }) {
			out = append(out, h)
		}
	}
	return out, nil
}
