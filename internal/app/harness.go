package app

import (
	"bytes"
	_ "embed"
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
// files; Mode A registers context inject with the harness itself, as a session
// hook, extension or plugin. harness_registry.go says how for each harness.

// InjectCommand stays offline for manual use and instructions.
const InjectCommand = "ctxferry context inject"
const hookInjectCommand = InjectCommand + " --auto-sync"

const (
	instructionsBegin = "<!-- ctxferry:begin -->"
	instructionsEnd   = "<!-- ctxferry:end -->"
)

// managedFileMarker is on the first line of every plugin CtxFerry writes.
const managedFileMarker = "// ctxferry:managed"

//go:embed harness_pi.ts
var embeddedPiExtension string

//go:embed harness_opencode.js
var embeddedOpenCodePlugin string

// A Windows checkout may embed them with CRLF.
var (
	piExtension    string
	openCodePlugin = strings.ReplaceAll(embeddedOpenCodePlugin, "\r\n", "\n")
)

// Render after the registry has initialized, so staleness checks compare
// the installed file with the exact marker list used by AgentSession.
func init() {
	markers, _ := json.Marshal(AgentVariables())
	piExtension = strings.Replace(strings.ReplaceAll(embeddedPiExtension, "\r\n", "\n"), "__CTXFERRY_AGENT_MARKERS__", string(markers), 1)
	for _, h := range harnesses {
		if h.name == "pi" {
			h.hook.content = piExtension
		}
	}
}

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
	// Harness names the agent the file belongs to, where that applies.
	Harness string `json:"harness,omitempty"`
	Path    string `json:"path"`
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
	// Entry is the entry CtxFerry manages in a hooks file it shares, exactly
	// as written, and Event the event it is registered for.
	Entry json.RawMessage `json:"entry,omitempty"`
	Event string          `json:"event,omitempty"`
	// Content is the whole file, where CtxFerry writes one of its own.
	Content string        `json:"content,omitempty"`
	Change  HarnessChange `json:"change"`
	// Next is what the user must still do for the hook to run.
	Next string `json:"next,omitempty"`
}

// userFileChange is one planned write; remove deletes the file instead.
type userFileChange struct {
	path   string
	data   []byte
	remove bool
}

func (c userFileChange) apply() error {
	if c.remove {
		return os.Remove(c.path)
	}
	return writeUserFile(c.path, c.data)
}

// planHarnessHook plans adding or removing one harness's hook. The change is
// nil when there is nothing to do.
func planHarnessHook(h harness, action string, dryRun bool) (HookPlan, *userFileChange, error) {
	plan := HookPlan{Target: h.name, Action: action, Status: "unchanged", DryRun: dryRun}
	path, err := h.hookPath()
	if err != nil {
		return plan, nil, err
	}
	plan.Path, plan.Entry, plan.Event, plan.Content = path, h.hook.entry, h.hook.event, h.hook.content
	if action == "install" {
		plan.Next = h.hook.next
	}
	data, change, err := h.hook.plan(path, action)
	if err != nil {
		return plan, nil, err
	}
	plan.Change = change
	if change.Action == "unchanged" {
		return plan, nil, nil
	}
	plan.Status = "planned"
	if !dryRun {
		plan.Status = action + "ed"
	}
	return plan, &userFileChange{path: path, data: data, remove: data == nil}, nil
}

// InstallHook adds or removes the managed hook of one harness. A shared hooks
// file keeps every other key, in order; dryRun reports without writing.
func (a App) InstallHook(target, action string, dryRun bool) (HookPlan, error) {
	if action != "install" && action != "uninstall" {
		return HookPlan{Target: target, Action: action}, Fail("usage", "hook action must be install or uninstall")
	}
	h, err := findHarness(target)
	if err != nil {
		return HookPlan{Target: target, Action: action}, err
	}
	plan, change, err := planHarnessHook(h, action, dryRun)
	if err != nil || change == nil || dryRun {
		return plan, err
	}
	return plan, change.apply()
}

// plan returns the file's new content, nil to delete it, and what changes.
func (h harnessHook) plan(path, action string) ([]byte, HarnessChange, error) {
	if h.content != "" {
		return h.planFile(path, action)
	}
	return h.planEntry(path, action)
}

// planFile plans a file only CtxFerry writes. One it did not write is left
// alone.
func (h harnessHook) planFile(path, action string) ([]byte, HarnessChange, error) {
	change := HarnessChange{Path: path, Action: "unchanged"}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if action == "install" {
			change.Action = "insert"
		}
		return []byte(h.content), change, nil
	}
	if err != nil {
		return nil, change, err
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	owned := h.owned(text)
	switch {
	case action == "uninstall" && owned:
		change.Action = "remove"
		return nil, change, nil
	case action == "uninstall" || text == h.content:
		return nil, change, nil
	case !owned:
		return nil, change, Fail("hook-file-collision", path+" exists and CtxFerry did not write it; move it aside, then retry")
	}
	change.Action = "update"
	return []byte(h.content), change, nil
}

func hasManagedMarker(text string) bool { return strings.Contains(text, managedFileMarker) }

// onlyManagedHook reports a JSON hooks file that holds the managed session
// hook and nothing else. JSON has no comment to carry a marker, and a file
// that merely mentions the command may hold the user's own hooks.
func onlyManagedHook(text string) bool {
	var file struct {
		Version int `json:"version"`
		Hooks   map[string][]struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"hooks"`
	}
	d := json.NewDecoder(strings.NewReader(text))
	d.DisallowUnknownFields()
	if d.Decode(&file) != nil || len(file.Hooks) != 1 {
		return false
	}
	entries := file.Hooks["sessionStart"]
	return len(entries) == 1 && managedCommand(entries[0].Command)
}

// managedCommand reports a command CtxFerry registered, in any version.
func managedCommand(command string) bool {
	command = strings.TrimSpace(command)
	return command == hookInjectCommand || strings.HasPrefix(command, hookInjectCommand+" --format ") || command == InjectCommand || strings.HasPrefix(command, InjectCommand+" --format ")
}

// planEntry plans the entry in a hooks file shared with other hooks.
func (h harnessHook) planEntry(path, action string) ([]byte, HarnessChange, error) {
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
	if action == "uninstall" && !bytes.Contains(raw, []byte(InjectCommand)) {
		// Nothing of ours, so a file only its harness can parse is no error.
		return nil, change, nil
	}
	invalid := Fail("invalid-settings", path+" is not a JSON object with a hooks object; fix it or add the "+h.event+" entry by hand")
	plain := withoutComments(raw)
	commented := !bytes.Equal(plain, raw)
	root, err := decodeOrdered(plain)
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
	if v, ok := hooks.get(h.event); ok {
		if json.Unmarshal(v, &groups) != nil {
			return nil, change, invalid
		}
	}
	// Keep every entry but CtxFerry's own command. current is set when that
	// command is the one this version writes.
	kept := []json.RawMessage{}
	found, current := false, false
	ours := func(raw json.RawMessage) bool {
		var c struct{ Command string }
		if json.Unmarshal(raw, &c) != nil || !managedCommand(c.Command) {
			return false
		}
		found = true
		current = current || strings.TrimSpace(c.Command) == h.command()
		return true
	}
	for _, g := range groups {
		group, err := decodeOrdered(g)
		if err != nil {
			return nil, change, invalid
		}
		if h.flat {
			if !ours(g) {
				kept = append(kept, g)
			}
			continue
		}
		var commands []json.RawMessage
		if v, ok := group.get("hooks"); ok && json.Unmarshal(v, &commands) != nil {
			return nil, change, invalid
		}
		rest := []json.RawMessage{}
		for _, c := range commands {
			if !ours(c) {
				rest = append(rest, c)
			}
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
	case action == "install" && current:
		return nil, change, nil
	case action == "uninstall" && !found:
		return nil, change, nil
	case action == "install":
		kept = append(kept, h.entry)
		change.Action = "insert"
		if len(raw) > 2 {
			change.Action = "update"
		}
		if _, ok := root.get("version"); h.version != 0 && !ok {
			version, _ := json.Marshal(h.version)
			root.set("version", version)
		}
	default:
		change.Action = "remove"
	}
	if commented {
		// Writing the file again would drop the user's comments.
		if action == "install" {
			return nil, change, Fail("invalid-settings", path+" has comments, which CtxFerry would lose; add this to hooks."+h.event+" by hand, then retry: "+string(h.entry))
		}
		return nil, change, Fail("invalid-settings", path+" has comments, which CtxFerry would lose; remove the "+InjectCommand+" entry from hooks."+h.event+" by hand, then retry")
	}
	if len(kept) == 0 {
		hooks.remove(h.event)
	} else {
		b, _ := json.Marshal(kept)
		hooks.set(h.event, b)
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

// withoutComments blanks the // and /* */ comments some harnesses allow in
// their JSON settings. JSON without comments comes back unchanged.
func withoutComments(raw []byte) []byte {
	out := bytes.Clone(raw)
	for i := 0; i < len(out); i++ {
		switch {
		case out[i] == '"':
			for i++; i < len(out) && out[i] != '"'; i++ {
				if out[i] == '\\' {
					i++
				}
			}
		case bytes.HasPrefix(out[i:], []byte("//")):
			for ; i < len(out) && out[i] != '\n'; i++ {
				out[i] = ' '
			}
		case bytes.HasPrefix(out[i:], []byte("/*")):
			end := bytes.Index(out[i+2:], []byte("*/"))
			if end < 0 {
				return out // Unterminated: left for the parser to reject.
			}
			for stop := i + 2 + end + 2; i < stop; i++ {
				out[i] = ' '
			}
			i--
		}
	}
	return out
}

// command is the command in the entry this version writes.
func (h harnessHook) command() string {
	var entry struct {
		Command string
		Hooks   []struct{ Command string }
	}
	_ = json.Unmarshal(h.entry, &entry)
	if len(entry.Hooks) > 0 {
		return entry.Hooks[0].Command
	}
	return entry.Command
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
