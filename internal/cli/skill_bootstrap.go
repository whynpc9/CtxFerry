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

Install puts the Skill in ~/.agents/skills (read by Codex, Pi, OpenCode, Gemini
CLI, Copilot CLI, Cursor and others) and links it from ~/.claude/skills. Agents
learn about ctxferry context inject, the private AGENTS.md overlay, through one
of two deliveries you choose:

  Instructions (no hooks): a short managed block in each agent's user-level
  instruction file tells it to run ctxferry context inject at the start of
  work. Bootstrap prints the block; --instructions writes it.

  Hooks: --hook registers ctxferry context inject with each agent, so every
  session starts with it. See ctxferry hook --help for what that writes.

Both cover Claude Code, Codex and the other supported agents whose
configuration directory exists here. --agent <name> (repeatable) selects them
instead. Hooks need more to be registered unasked: --hook skips Codex when it is
not set up here, and Cursor unless --agent names it.

Uninstall removes the Skill, and the managed blocks and hooks of every agent.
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
			cmd.Flags().BoolVar(&opts.Instructions, "instructions", false, "Write the managed block into the agents' user-level instruction files")
			cmd.Flags().BoolVar(&opts.Hook, "hook", false, "Also register ctxferry context inject with the agents at session start")
			cmd.Flags().StringArrayVar(&opts.Harnesses, "agent", nil, "Set up this agent instead of the detected ones (repeatable): "+strings.Join(app.HarnessNames(), ", "))
		}
		group.AddCommand(cmd)
	}
	return group
}

const hookHelp = `Add or remove what runs ctxferry context inject when an agent session starts.

Agents:

  claude-code   SessionStart in settings.json under $CLAUDE_CONFIG_DIR or
                ~/.claude
  codex         SessionStart in hooks.json under $CODEX_HOME or ~/.codex. Codex
                skips a new hook until you trust it with /hooks
  pi            an extension, extensions/ctxferry.ts under $PI_CODING_AGENT_DIR
                or ~/.pi/agent
  opencode      a plugin, ~/.config/opencode/plugins/ctxferry.js
  gemini-cli    SessionStart in ~/.gemini/settings.json
  copilot-cli   hooks/ctxferry.json under $COPILOT_HOME or ~/.copilot
  cursor        sessionStart in ~/.cursor/hooks.json. Some Cursor versions drop
                the context a hook returns, so check that it arrives

Every other setting in a shared file is kept, and a file CtxFerry did not write
is never replaced. The exact entry or file is printed; --dry-run shows it
without writing. Other agents use the instructions from ctxferry skill bootstrap
instead.`

func hookCommand(_ context.Context, invoke invoker) *cobra.Command {
	group := &cobra.Command{Use: "hook", Short: "Opt in to (or out of) injecting context at agent session start", Long: hookHelp}
	for _, action := range []string{"install", "uninstall"} {
		var dryRun bool
		cmd := &cobra.Command{Use: action + " <agent>", Short: "Add the session hook for an agent", Long: hookHelp, Args: cobra.ExactArgs(1)}
		if action == "uninstall" {
			cmd.Short = "Remove the session hook CtxFerry added"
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
	if h.Content != "" {
		if h.Action == "install" && h.Status == "planned" {
			p.line("  File content:\n")
			p.line("%s", strings.TrimRight(h.Content, "\n"))
			p.line("")
		}
	} else {
		p.line("  %s entry: %s", h.Event, string(h.Entry))
	}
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
	for _, hook := range plan.Hooks {
		renderHook(&p, hook)
	}
	if len(suggest) > 0 {
		p.line("\nSo agents run ctxferry context inject at session start, add this block to:\n  %s", strings.Join(suggest, "\n  "))
		p.line("(or rerun with --instructions to write it, or --hook to register it with the agents):\n")
		p.line("%s", strings.TrimRight(plan.Snippet, "\n"))
	}
	if plan.DryRun && plan.Status == "planned" {
		p.line("\nTo apply: rerun without --dry-run")
	}
	return p.flush(w)
}
