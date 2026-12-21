package app

import (
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/whynpc9/CtxFerry/internal/platform"
)

//go:embed skill_entry.md
var embeddedEntrySkill string

var entrySkill = normalizeEntrySkill(embeddedEntrySkill)

func normalizeEntrySkill(text string) string {
	return strings.ReplaceAll(text, "\r\n", "\n")
}

const (
	entrySkillName = "ctxferry"
	entryMarker    = "\nmetadata:\n  installed-by: ctxferry-bootstrap\n---\n"
)

// Built-in Skills from before entryMarker, by digest with LF line endings.
var earlierEntrySkills = []string{
	"49c751667abe8dd306cd677a5bf31f14cba03061238b19959ecc016483d0dcb0",
	"594ebdbb3f4f6e60ae67dea124a604e3b6b756affbad08d50f5a02bd8bfd2616",
	"8bdbe305be3b6259111fcebe0cb0da112978526e74295fd5d33472a5b53d1fef",
	"d21233011b7722f8c28972f528718e58e87cb5e5b5109606ccce6290d5a3a636",
}

// AgentEntryPlan reports a user-level bootstrap of the built-in Skill. The
// layout matches `npx skills add -g`: the Skill lives in ~/.agents/skills,
// which Codex, Cursor, Pi and other agents read, and ~/.claude/skills links to
// it because Claude Code reads only its own directory.
//
// Bootstrap also manages harness delivery of context inject (ADR 0003): it
// suggests the instruction snippet for the user-level instruction files of the
// selected harnesses, writes it with Instructions, and registers their session
// hooks with Hook. Uninstall removes all of them, for every harness.
type AgentEntryPlan struct {
	Action string             `json:"action"`
	Status string             `json:"status"`
	DryRun bool               `json:"dryRun,omitempty"`
	Skill  string             `json:"skill"`
	Writes []AgentEntryChange `json:"writes"`
	// Snippet is the managed instruction block; Instructions are the files it
	// goes in, with action suggest when bootstrap leaves them to the user.
	Snippet      string          `json:"snippet"`
	Instructions []HarnessChange `json:"instructions"`
	// Hooks are the hooks install registers, or the ones uninstall removes.
	Hooks []HookPlan `json:"hooks"`
}

// BootstrapOptions select what skill bootstrap changes besides the Skill.
type BootstrapOptions struct {
	DryRun bool
	// Force replaces or removes a ctxferry Skill CtxFerry did not write.
	Force bool
	// Instructions writes the managed snippet into the instruction files.
	Instructions bool
	// Hook registers context inject with each harness at session start.
	Hook bool
	// Harnesses limits instructions and hooks to these; by default they are
	// Claude Code, Codex and every harness detected on this device.
	Harnesses []string
}

// registers reports whether --hook covers h. Naming a harness is enough;
// otherwise it must be in use here and its hook known to work.
func (o BootstrapOptions) registers(h harness) bool {
	return o.Hook && (len(o.Harnesses) > 0 || !h.hook.manual && (h.name == "claude-code" || h.detected()))
}

type AgentEntryChange struct {
	Path   string `json:"path"`
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
}

type entryState int

const (
	entryMissing entryState = iota
	entryCurrent            // the embedded Skill, or a link to the canonical copy
	entryStale              // an earlier CtxFerry Skill
	entryForeign            // anything CtxFerry did not write
)

type entrySlot struct {
	path  string
	link  bool // Claude Code's entry links to the canonical copy
	state entryState
}

// BootstrapAgentEntry installs or removes the built-in Skill and the harness
// integration. Every change is planned before any is made.
func (a App) BootstrapAgentEntry(action string, opts BootstrapOptions) (AgentEntryPlan, error) {
	dryRun, force := opts.DryRun, opts.Force
	if action != "install" && action != "uninstall" {
		return AgentEntryPlan{}, Fail("usage", "bootstrap action must be install or uninstall")
	}
	agents, err := skillTarget(sharedSkills)
	if err != nil {
		return AgentEntryPlan{}, err
	}
	claude, err := skillTarget("claude-code")
	if err != nil {
		return AgentEntryPlan{}, err
	}
	canonical := filepath.Join(agents, entrySkillName)
	slots := []*entrySlot{{path: canonical}}
	if claude != agents {
		slots = append(slots, &entrySlot{path: filepath.Join(claude, entrySkillName), link: true})
	}
	plan := AgentEntryPlan{Action: action, Status: "unchanged", DryRun: dryRun, Skill: canonical, Writes: []AgentEntryChange{},
		Snippet: InstructionSnippet, Instructions: []HarnessChange{}, Hooks: []HookPlan{}}
	for _, slot := range slots {
		if slot.state, err = inspectEntry(slot.path, canonical, slot.link); err != nil {
			return plan, err
		}
		if slot.state == entryForeign && !force {
			return plan, Fail("skill-name-collision", "a ctxferry Skill that CtxFerry did not install exists at "+slot.path+"; move it aside or rerun with --force")
		}
		if change, ok := planEntry(action, slot, canonical); ok {
			plan.Writes = append(plan.Writes, change)
		}
	}
	selected := harnesses
	if action == "install" {
		if selected, err = selectHarnesses(opts.Harnesses); err != nil {
			return plan, err
		}
	}
	var files []userFileChange
	planned := map[string]bool{}
	for _, h := range selected {
		paths, err := h.instructionPaths()
		if err != nil {
			return plan, err
		}
		if action == "install" && len(paths) > 0 {
			paths = paths[:1] // Only the file in effect gets the block.
		}
		for _, path := range paths {
			if planned[path] {
				continue // Harnesses may share a file.
			}
			planned[path] = true
			data, change, err := planInstructions(path, action == "uninstall")
			if err != nil {
				return plan, err
			}
			change.Harness = h.name
			if action == "install" && !opts.Instructions && change.Action != "unchanged" {
				change.Action = "suggest"
			} else if change.Action != "unchanged" {
				files = append(files, userFileChange{path: path, data: data})
			}
			plan.Instructions = append(plan.Instructions, change)
		}
	}
	for _, h := range selected {
		if h.hook == nil || action == "install" && !opts.registers(h) {
			continue
		}
		hook, change, err := planHarnessHook(h, action, dryRun)
		if err != nil {
			return plan, err
		}
		if change != nil {
			files = append(files, *change)
		} else if action == "uninstall" {
			continue
		}
		plan.Hooks = append(plan.Hooks, hook)
	}
	if len(plan.Writes) == 0 && len(files) == 0 {
		return plan, nil
	}
	if dryRun {
		plan.Status = "planned"
		return plan, nil
	}
	for _, f := range files {
		if err := f.apply(); err != nil {
			return plan, err
		}
	}
	for i := range slots {
		var err error
		if action == "install" {
			err = installEntry(slots[i], canonical)
		} else {
			// Remove the link before the Skill it points to.
			err = removeEntry(slots[len(slots)-1-i])
		}
		if err != nil {
			return plan, err
		}
	}
	plan.Status = action + "ed"
	return plan, nil
}

func planEntry(action string, slot *entrySlot, canonical string) (AgentEntryChange, bool) {
	change := AgentEntryChange{Path: slot.path}
	switch {
	case action == "uninstall":
		change.Action = "remove"
		return change, slot.state != entryMissing
	case slot.state == entryCurrent:
		return change, false
	case slot.link:
		change.Action, change.Target = "link", canonical
	case slot.state == entryMissing:
		change.Action = "create"
	default:
		change.Action = "update"
	}
	if slot.state == entryForeign {
		change.Action = "replace-and-" + change.Action
	}
	return change, true
}

func inspectEntry(path, canonical string, link bool) (entryState, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return entryMissing, nil
	}
	if err != nil {
		return 0, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return 0, err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		if link && filepath.Clean(target) == canonical {
			return entryCurrent, nil
		}
		return entryForeign, nil
	}
	if !info.IsDir() {
		return entryForeign, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return 0, err
	}
	if len(entries) != 1 || entries[0].Name() != "SKILL.md" || !entries[0].Type().IsRegular() {
		return entryForeign, nil
	}
	data, err := os.ReadFile(filepath.Join(path, "SKILL.md"))
	if err != nil {
		return 0, err
	}
	text := normalizeEntrySkill(string(data))
	switch {
	case text == entrySkill:
		return entryCurrent, nil
	case strings.HasPrefix(text, "---\nname: "+entrySkillName+"\n") && strings.Contains(text, entryMarker),
		slices.Contains(earlierEntrySkills, digest([]byte(text))):
		return entryStale, nil
	}
	return entryForeign, nil
}

func installEntry(slot *entrySlot, canonical string) error {
	switch slot.state {
	case entryCurrent:
		return nil
	case entryStale:
		if !slot.link {
			return replaceEntrySkill(slot.path)
		}
		fallthrough
	case entryForeign:
		if err := os.RemoveAll(slot.path); err != nil {
			return err
		}
	}
	root := filepath.Dir(slot.path)
	if err := mkdirSkillDirs(root); err != nil {
		return err
	}
	if slot.link {
		target, err := filepath.Rel(root, canonical)
		if err != nil {
			target = canonical
		}
		// Like `npx skills`, copy where the user cannot create symlinks.
		if err := os.Symlink(target, slot.path); err == nil {
			return platform.SyncSkillDirectory(root)
		}
	}
	stage, err := os.MkdirTemp(root, skillStagePrefix)
	if err != nil {
		return err
	}
	file := filepath.Join(stage, "SKILL.md")
	defer func() {
		_ = os.Remove(file)
		_ = os.Remove(stage)
	}()
	if err := writeSkillFile(file, 0644, []byte(entrySkill)); err != nil {
		return err
	}
	if err := os.Chmod(stage, 0755); err != nil {
		return err
	}
	if err := platform.SyncSkillDirectory(stage); err != nil {
		return err
	}
	if err := moveSkillExclusive(stage, slot.path); err != nil {
		return err
	}
	return platform.SyncSkillDirectory(root)
}

func replaceEntrySkill(dir string) error {
	f, err := os.CreateTemp(dir, ".ctxferry-skill-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0644); err == nil {
		_, err = f.WriteString(entrySkill)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := platform.ReplaceSkillRecord(f.Name(), filepath.Join(dir, "SKILL.md")); err != nil {
		return err
	}
	return platform.SyncSkillDirectory(dir)
}

func removeEntry(slot *entrySlot) error {
	if slot.state == entryMissing {
		return nil
	}
	if err := os.RemoveAll(slot.path); err != nil {
		return err
	}
	return platform.SyncSkillDirectory(filepath.Dir(slot.path))
}
