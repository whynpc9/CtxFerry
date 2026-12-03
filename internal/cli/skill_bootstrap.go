package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

func skillBootstrapCommand(_ context.Context, invoke func(func(app.App) (any, error)) func(*cobra.Command, []string) error) *cobra.Command {
	group := &cobra.Command{Use: "bootstrap", Short: "Manage the user-level CtxFerry agent Skill"}
	for _, action := range []string{"install", "uninstall"} {
		var dryRun, force bool
		short := "Install the CtxFerry Skill in ~/.agents/skills and link it from ~/.claude/skills"
		if action == "uninstall" {
			short = "Remove the CtxFerry Skill from ~/.agents/skills and ~/.claude/skills"
		}
		cmd := &cobra.Command{
			Use:   action,
			Short: short,
			Args:  cobra.NoArgs,
			RunE: invoke(func(a app.App) (any, error) {
				return a.BootstrapAgentEntry(action, dryRun, force)
			}),
		}
		cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show the changes without making them")
		cmd.Flags().BoolVar(&force, "force", false, "Replace or remove a ctxferry Skill that CtxFerry did not install")
		group.AddCommand(cmd)
	}
	return group
}

func renderAgentEntry(w io.Writer, plan app.AgentEntryPlan) error {
	if _, err := fmt.Fprintf(w, "ctxferry Skill %s (%s)\n", plan.Action, plan.Status); err != nil {
		return err
	}
	for _, write := range plan.Writes {
		line := fmt.Sprintf("  %s %s", write.Action, write.Path)
		if write.Target != "" {
			line += " -> " + write.Target
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	if plan.DryRun && len(plan.Writes) > 0 {
		_, err := fmt.Fprintf(w, "\nTo apply: ctxferry skill bootstrap %s\n", plan.Action)
		return err
	}
	return nil
}
