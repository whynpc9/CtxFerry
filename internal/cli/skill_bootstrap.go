package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const bootstrapHelp = `Install or remove the user-level CtxFerry agent Skill and its harness delivery.

Install puts the Skill in ~/.agents/skills (read by Codex and other agents)
and links it from ~/.claude/skills. Agents learn about ctxferry context inject,
the private AGENTS.md overlay, through one of two deliveries you choose:

  Instructions (no hooks): a short managed block in ~/.codex/AGENTS.md and
  ~/.claude/CLAUDE.md tells the agent to run ctxferry context inject at the
  start of work. Bootstrap prints the block; --instructions writes it.

  Hook: --hook registers ctxferry context inject as a Claude Code SessionStart
  hook in ~/.claude/settings.json, so every session starts with it. The same
  as ctxferry hook install claude-code.

  Codex has the same hook through ctxferry hook install codex.

Uninstall removes the Skill, the managed block and the hooks where present.
--dry-run shows every change without making it.`

func skillBootstrapCommand(_ context.Context, invoke invoker) *cobra.Command {
	group := &cobra.Command{Use: "bootstrap", Short: "Manage the user-level CtxFerry agent Skill and harness delivery", Long: bootstrapHelp}
	for _, action := range []string{"install", "uninstall"} {
		var opts app.BootstrapOptions
		short := "Install the CtxFerry Skill and suggest (or write) the session instructions"
		if action == "uninstall" {
			short = "Remove the CtxFerry Skill, its session instructions and hook"
		}
		cmd := &cobra.Command{
			Use:   action,
			Short: short,
			Long:  bootstrapHelp,
			Args:  cobra.NoArgs,
			RunE: invoke(func(a app.App) (any, error) {
				return a.BootstrapAgentEntry(action, opts)
			}),
		}
		cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "Show the changes without making them")
		cmd.Flags().BoolVar(&opts.Force, "force", false, "Replace or remove a ctxferry Skill that CtxFerry did not install")
		if action == "install" {
			cmd.Flags().BoolVar(&opts.Instructions, "instructions", false, "Write the managed block into ~/.codex/AGENTS.md and ~/.claude/CLAUDE.md")
			cmd.Flags().BoolVar(&opts.Hook, "hook", false, "Also register ctxferry context inject as a Claude Code SessionStart hook")
		}
		group.AddCommand(cmd)
	}
	return group
}

const hookHelp = `Add or remove the SessionStart hook that runs ctxferry context inject.

Targets:

  claude-code   settings.json under $CLAUDE_CONFIG_DIR or ~/.claude
  codex         hooks.json under $CODEX_HOME or ~/.codex. Codex skips a new
                hook until you trust it with /hooks

Every other setting in the file is kept. The exact entry is printed; --dry-run
shows it without writing. Other harnesses use the instructions from
ctxferry skill bootstrap instead.`

func hookCommand(_ context.Context, invoke invoker) *cobra.Command {
	group := &cobra.Command{Use: "hook", Short: "Opt in to (or out of) injecting context at agent session start", Long: hookHelp}
	for _, action := range []string{"install", "uninstall"} {
		var dryRun bool
		cmd := &cobra.Command{Use: action + " <target>", Short: "Add the SessionStart hook for a harness (claude-code or codex)", Long: hookHelp, Args: cobra.ExactArgs(1)}
		if action == "uninstall" {
			cmd.Short = "Remove the SessionStart hook CtxFerry added"
		}
		cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show the change without making it")
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			return invoke(func(a app.App) (any, error) { return a.InstallHook(args[0], action, dryRun) })(cmd, args)
		}
		group.AddCommand(cmd)
	}
	return group
}

func renderHook(p *textPage, h app.HookPlan) {
	p.line("%s hook %s (%s): %s", h.Target, h.Action, h.Status, h.Change.Action)
	p.line("  %s", h.Path)
	p.line("  SessionStart entry: %s", string(h.Entry))
	if h.Next != "" {
		p.line("  Next: %s", h.Next)
	}
}

func renderHookPlan(w io.Writer, h app.HookPlan) error {
	var p textPage
	renderHook(&p, h)
	if h.DryRun && h.Status == "planned" {
		p.line("\nTo apply: ctxferry hook %s %s", h.Action, h.Target)
	}
	return p.flush(w)
}

func renderAgentEntry(w io.Writer, plan app.AgentEntryPlan) error {
	var p textPage
	p.line("ctxferry Skill %s (%s)", plan.Action, plan.Status)
	for _, write := range plan.Writes {
		line := fmt.Sprintf("  %s %s", write.Action, write.Path)
		if write.Target != "" {
			line += " -> " + write.Target
		}
		p.line("%s", line)
	}
	suggest := []string{}
	for _, c := range plan.Instructions {
		switch c.Action {
		case "unchanged":
		case "suggest":
			suggest = append(suggest, c.Path)
		default:
			p.line("  %s %s", c.Action, c.Path)
		}
	}
	if plan.Hook != nil {
		renderHook(&p, *plan.Hook)
	}
	if plan.CodexHook != nil {
		renderHook(&p, *plan.CodexHook)
	}
	if len(suggest) > 0 {
		p.line("\nSo agents run ctxferry context inject at session start, add this block to %s", strings.Join(suggest, " and "))
		p.line("(or rerun with --instructions to write it, or --hook for a Claude Code SessionStart hook):\n")
		p.line("%s", strings.TrimRight(plan.Snippet, "\n"))
	}
	if plan.DryRun && plan.Status == "planned" {
		p.line("\nTo apply: rerun without --dry-run")
	}
	return p.flush(w)
}
