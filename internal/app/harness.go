package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Harness delivery of context inject (ADR 0003). CtxFerry never installs a
// hook unasked: Mode B (the default) installs the Skill and suggests, or with
// --instructions writes, a managed snippet in the user-level instruction
// files; Mode A registers context inject as a SessionStart hook of Claude Code or
// Codex.

// InjectCommand is what both modes run.
const InjectCommand = "ctxferry context inject"

const (
	instructionsBegin = "<!-- ctxferry:begin -->"
	instructionsEnd   = "<!-- ctxferry:end -->"
)

// InstructionSnippet is the managed block bootstrap suggests for user-level
// AGENTS.md and CLAUDE.md files.
const InstructionSnippet = instructionsBegin + `
## CtxFerry

At the start of work in any repository, run ` + "`" + InjectCommand + "`" + ` and follow its
output as you would the repository's AGENTS.md. It holds this user's private
instructions for the Project and facts about the checkout: linked Projects,
devices, Resources and how to run commands that need credentials. Empty output
means nothing applies. Use the ctxferry Skill for anything further.
` + instructionsEnd + "\n"

// HarnessChange is one file a harness integration writes or would write.
type HarnessChange struct {
	Path string `json:"path"`
	// Action is insert, update, remove, suggest (bootstrap without
	// --instructions) or unchanged.
	Action string `json:"action"`
}

// HookPlan reports hook install or uninstall.
type HookPlan struct {
	Target string `json:"target"`
	Action string `json:"action"`
	Status string `json:"status"`
	DryRun bool   `json:"dryRun,omitempty"`
	Path   string `json:"path"`
	// Entry is the SessionStart entry CtxFerry manages, exactly as written.
	Entry  json.RawMessage `json:"entry"`
	Change HarnessChange   `json:"change"`
	// Next is what the user must still do for the hook to run.
	Next string `json:"next,omitempty"`
}

// hookTarget is a harness whose hooks file takes a SessionStart entry. The
// supported ones share Claude Code's hooks format.
type hookTarget struct {
	name          string
	homeVar, home string
	file          string
	entry         json.RawMessage
	// next is what the user must still do after an install.
	next string
}

var hookTargets = []hookTarget{
	{name: "claude-code", homeVar: "CLAUDE_CONFIG_DIR", home: ".claude", file: "settings.json",
		entry: json.RawMessage(`{"hooks":[{"type":"command","command":"` + InjectCommand + `"}]}`)},
	// Codex shortens hook output over 2500 tokens to a preview unless the
	// limit is 0. The overlay must arrive whole, like an AGENTS.md.
	{name: "codex", homeVar: "CODEX_HOME", home: ".codex", file: "hooks.json",
		entry: json.RawMessage(`{"hooks":[{"type":"command","command":"` + InjectCommand + `","additionalContextLimit":0}]}`),
		next:  "Codex skips new hooks until you approve them: run /hooks in Codex and trust this one"},
}

func findHookTarget(name string) (hookTarget, error) {
	for _, t := range hookTargets {
		if t.name == name {
			return t, nil
		}
	}
	return hookTarget{}, Fail("usage", "hook target must be claude-code or codex; other harnesses use the instructions from ctxferry skill bootstrap")
}

func (t hookTarget) path() (string, error) {
	home, err := agentConfigHome(t.homeVar, t.home)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, t.file), nil
}

// InstallHook adds or removes the managed SessionStart hook. The hooks
// file keeps every other key, in order; dryRun reports without writing.
func (a App) InstallHook(target, action string, dryRun bool) (HookPlan, error) {
	plan := HookPlan{Target: target, Action: action, Status: "unchanged", DryRun: dryRun}
	if action != "install" && action != "uninstall" {
		return plan, Fail("usage", "hook action must be install or uninstall")
	}
	harness, err := findHookTarget(target)
	if err != nil {
		return plan, err
	}
	path, err := harness.path()
	if err != nil {
		return plan, err
	}
	plan.Path, plan.Entry = path, harness.entry
	if action == "install" {
		plan.Next = harness.next
	}
	updated, change, err := planHook(path, action, harness.entry)
	if err != nil {
		return plan, err
	}
	plan.Change = change
	if change.Action == "unchanged" {
		return plan, nil
	}
	if dryRun {
		plan.Status = "planned"
		return plan, nil
	}
	if err := writeUserFile(path, updated); err != nil {
		return plan, err
	}
	plan.Status = action + "ed"
	return plan, nil
}

// planHook returns the new settings file and what changes.
func planHook(path, action string, entry json.RawMessage) ([]byte, HarnessChange, error) {
	change := HarnessChange{Path: path, Action: "unchanged"}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if action == "uninstall" {
			return nil, change, nil
		}
		raw = []byte("{}")
	} else if err != nil {
		return nil, change, err
	}
	invalid := Fail("invalid-settings", path+" is not a JSON object with a hooks object; fix it or add the SessionStart entry by hand")
	root, err := decodeOrdered(raw)
	if err != nil {
		return nil, change, invalid
	}
	hooks := orderedObject{}
	if v, ok := root.get("hooks"); ok {
		if hooks, err = decodeOrdered(v); err != nil {
			return nil, change, invalid
		}
	}
	var groups []json.RawMessage
	if v, ok := hooks.get("SessionStart"); ok {
		if json.Unmarshal(v, &groups) != nil {
			return nil, change, invalid
		}
	}
	// Keep every entry but CtxFerry's own command.
	kept := []json.RawMessage{}
	found := false
	for _, g := range groups {
		group, err := decodeOrdered(g)
		if err != nil {
			return nil, change, invalid
		}
		var commands []json.RawMessage
		if v, ok := group.get("hooks"); ok && json.Unmarshal(v, &commands) != nil {
			return nil, change, invalid
		}
		rest := []json.RawMessage{}
		for _, c := range commands {
			var h struct{ Type, Command string }
			if json.Unmarshal(c, &h) == nil && h.Type == "command" && strings.TrimSpace(h.Command) == InjectCommand {
				found = true
				continue
			}
			rest = append(rest, c)
		}
		if len(rest) == 0 && len(commands) > 0 {
			continue
		}
		if len(rest) != len(commands) {
			b, _ := json.Marshal(rest)
			group.set("hooks", b)
			g = group.encode()
		}
		kept = append(kept, g)
	}
	switch {
	case action == "install" && found:
		return nil, change, nil
	case action == "uninstall" && !found:
		return nil, change, nil
	case action == "install":
		kept = append(kept, entry)
		change.Action = "insert"
		if len(raw) > 2 {
			change.Action = "update"
		}
	default:
		change.Action = "remove"
	}
	if len(kept) == 0 {
		hooks.remove("SessionStart")
	} else {
		b, _ := json.Marshal(kept)
		hooks.set("SessionStart", b)
	}
	if len(hooks.keys) == 0 {
		root.remove("hooks")
	} else {
		root.set("hooks", hooks.encode())
	}
	var out bytes.Buffer
	if err := json.Indent(&out, root.encode(), "", "  "); err != nil {
		return nil, change, err
	}
	out.WriteByte('\n')
	return out.Bytes(), change, nil
}

// orderedObject is a JSON object that keeps its key order, so editing one
// key of a user's settings leaves the rest as it was.
type orderedObject struct {
	keys   []string
	values map[string]json.RawMessage
}

func decodeOrdered(raw []byte) (orderedObject, error) {
	o := orderedObject{values: map[string]json.RawMessage{}}
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return o, errors.New("not an object")
	}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return o, err
		}
		key := t.(string)
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return o, err
		}
		if _, dup := o.values[key]; dup {
			return o, errors.New("duplicate key")
		}
		o.keys = append(o.keys, key)
		o.values[key] = v
	}
	if _, err := d.Token(); err != nil {
		return o, err
	}
	if _, err := d.Token(); err == nil {
		return o, errors.New("trailing data")
	}
	return o, nil
}

func (o orderedObject) get(key string) (json.RawMessage, bool) {
	v, ok := o.values[key]
	return v, ok
}

func (o *orderedObject) set(key string, v json.RawMessage) {
	if o.values == nil {
		o.values = map[string]json.RawMessage{}
	}
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = v
}

func (o *orderedObject) remove(key string) {
	if _, ok := o.values[key]; !ok {
		return
	}
	delete(o.values, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
}

func (o orderedObject) encode() json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(k)
		b.Write(key)
		b.WriteByte(':')
		b.Write(o.values[k])
	}
	b.WriteByte('}')
	return b.Bytes()
}

// instructionFiles are the user-level instruction files bootstrap manages:
// Codex's AGENTS.md (also read by other agents) and Claude Code's CLAUDE.md.
func instructionFiles() ([]string, error) {
	codex, err := agentConfigHome("CODEX_HOME", ".codex")
	if err != nil {
		return nil, err
	}
	claude, err := agentConfigHome("CLAUDE_CONFIG_DIR", ".claude")
	if err != nil {
		return nil, err
	}
	return []string{filepath.Join(codex, "AGENTS.md"), filepath.Join(claude, "CLAUDE.md")}, nil
}

// planInstructions returns a file's content with the managed block inserted,
// replaced or removed.
func planInstructions(path string, remove bool) ([]byte, HarnessChange, error) {
	return planManagedBlock(path, instructionsBegin, instructionsEnd, InstructionSnippet, remove)
}

// planManagedBlock returns a file's content with the block between begin and
// end inserted, replaced or removed.
func planManagedBlock(path, begin, end, block string, remove bool) ([]byte, HarnessChange, error) {
	change := HarnessChange{Path: path, Action: "unchanged"}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, change, err
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	start := strings.Index(text, begin)
	stop := strings.Index(text, end)
	if start >= 0 && (stop < start || strings.Count(text, begin) > 1) {
		return nil, change, Fail("invalid-instructions", path+" has an unmatched or repeated ctxferry block; fix its markers by hand")
	}
	if start < 0 {
		if remove {
			return nil, change, nil
		}
		change.Action = "insert"
		prefix := strings.TrimRight(text, "\n")
		if prefix != "" {
			prefix += "\n\n"
		}
		return []byte(prefix + block), change, nil
	}
	stop += len(end)
	if stop < len(text) && text[stop] == '\n' {
		stop++
	}
	if remove {
		change.Action = "remove"
		rest := strings.TrimRight(text[:start], "\n")
		if tail := strings.TrimLeft(text[stop:], "\n"); tail != "" {
			if rest != "" {
				rest += "\n\n"
			}
			rest += tail
		} else if rest != "" {
			rest += "\n"
		}
		return []byte(rest), change, nil
	}
	if text[start:stop] == block {
		return nil, change, nil
	}
	change.Action = "update"
	return []byte(text[:start] + block + text[stop:]), change, nil
}

// writeUserFile replaces a user's file atomically, keeping its mode. A
// symlink, such as one into a dotfiles repository, is kept: the file it
// names is replaced instead.
func writeUserFile(path string, data []byte) error {
	if info, err := os.Lstat(path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			return Fail("invalid-path", path+" is a symlink whose target cannot be resolved; fix or remove the link, then retry")
		}
		path = target
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".ctxferry-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
