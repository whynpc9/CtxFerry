package cli

import (
	"context"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const pluginHelp = `Plugins add third-party instructions to what agents receive from context inject:
short text at session start, and guides they read on demand. They hold no
scripts, hooks or secrets and write nothing into an agent's own directories.

  ctxferry plugin add https://github.com/whynpc9/CtxFerry --subdir plugins/t3os
  ctxferry plugin add … --confirm <token>      after reviewing the preview
  ctxferry plugin set t3os hosts=my-box
  ctxferry plugin enable t3os                  everywhere, or with --project or --tag`

func pluginCommand(ctx context.Context, invoke invoker, selector *string) *cobra.Command {
	group := &cobra.Command{Use: "plugin", Short: "Add, enable and disable third-party instructions for agents", Long: pluginHelp}
	command := func(use, short string, args cobra.PositionalArgs, run func(a app.App, cwd string, args []string) (any, error)) *cobra.Command {
		c := &cobra.Command{Use: use, Short: short, Args: args}
		c.RunE = func(cmd *cobra.Command, args []string) error {
			return withCWD(invoke, func(a app.App, cwd string) (any, error) { return run(a, cwd, args) })(cmd, args)
		}
		group.AddCommand(c)
		return c
	}

	var in app.PluginAddInput
	add := command("add <git-url|directory>", "Preview a plugin, or store the previewed one", cobra.ExactArgs(1),
		func(a app.App, _ string, args []string) (any, error) {
			in.Source = args[0]
			return a.AddPlugin(ctx, in)
		})
	add.Flags().StringVar(&in.Subdir, "subdir", "", "Directory of the plugin inside the source")
	add.Flags().StringVar(&in.Ref, "ref", "", "Git tag or full commit hash (default: the default branch's current commit)")
	add.Flags().StringVar(&in.Confirm, "confirm", "", "Token from the preview of exactly this content")

	var ref, confirm string
	update := command("update <name>", "Preview a plugin's new version, or store the previewed one", cobra.ExactArgs(1),
		func(a app.App, _ string, args []string) (any, error) {
			return a.UpdatePlugin(ctx, args[0], ref, confirm)
		})
	update.Flags().StringVar(&ref, "ref", "", "Git tag or full commit hash (required for a plugin pinned to one)")
	update.Flags().StringVar(&confirm, "confirm", "", "Token from the preview of exactly this change")

	var enableTag, disableTag string
	command("enable <name>", "Turn a plugin on everywhere, or for a --project or --tag", cobra.ExactArgs(1),
		func(a app.App, cwd string, args []string) (any, error) {
			return a.EnablePlugin(ctx, args[0], *selector, enableTag, cwd)
		}).Flags().StringVar(&enableTag, "tag", "", "Projects with this tag")
	command("disable <name>", "Turn a plugin off everywhere, or for a --project or --tag", cobra.ExactArgs(1),
		func(a app.App, cwd string, args []string) (any, error) {
			return a.DisablePlugin(ctx, args[0], *selector, disableTag, cwd)
		}).Flags().StringVar(&disableTag, "tag", "", "Projects with this tag")
	command("mute <name>", "Turn a plugin off on this device only", cobra.ExactArgs(1),
		func(a app.App, cwd string, args []string) (any, error) { return a.MutePlugin(ctx, args[0], true, cwd) })
	command("unmute <name>", "Undo plugin mute", cobra.ExactArgs(1),
		func(a app.App, cwd string, args []string) (any, error) { return a.MutePlugin(ctx, args[0], false, cwd) })
	command("set <name> <key>=<value>...", "Set a plugin's settings on this device; an empty value clears one", cobra.MinimumNArgs(2),
		func(a app.App, cwd string, args []string) (any, error) {
			return a.SetPlugin(ctx, args[0], args[1:], cwd)
		})
	command("list", "List plugins, whether each is active here, and what it costs", cobra.NoArgs,
		func(a app.App, cwd string, _ []string) (any, error) { return a.ListPlugins(ctx, cwd) })
	command("show <name>", "Show a plugin and the text it injects here", cobra.ExactArgs(1),
		func(a app.App, cwd string, args []string) (any, error) { return a.ShowPlugin(ctx, args[0], cwd) })
	command("read <name>/<guide>", "Print a plugin's guide", cobra.ExactArgs(1),
		func(a app.App, _ string, args []string) (any, error) { return a.ReadPluginGuide(ctx, args[0]) })
	command("remove <name>", "Delete a plugin and its settings from this device", cobra.ExactArgs(1),
		func(a app.App, _ string, args []string) (any, error) { return a.RemovePlugin(ctx, args[0]) })
	return group
}

func renderPlugin(w io.Writer, result any) error {
	var p textPage
	switch r := result.(type) {
	case app.PluginPlan:
		renderPluginPlan(&p, r)
	case app.PluginList:
		if len(r.Plugins) == 0 {
			p.line("No plugins. Add one with ctxferry plugin add <git-url|directory>.")
			break
		}
		rows := [][]string{}
		for _, v := range r.Plugins {
			rows = append(rows, []string{v.Name, v.Version, v.State, pluginCount(v.Characters), strings.Join(v.Enabled, ", ")})
		}
		p.grid("", rows)
		p.line("\nPlugins add %d of at most %d characters to every session here.", r.Characters, r.Limit)
	case app.PluginDetail:
		renderPluginView(&p, r.PluginView)
		if r.Text != "" {
			label := "Injected here"
			if !r.Active {
				label = "Would inject here"
			}
			p.line("\n%s:\n\n%s", label, strings.TrimRight(r.Text, "\n"))
		}
	case app.PluginReceipt:
		renderPluginView(&p, r.PluginView)
		if !r.Changed {
			p.line("Nothing changed.")
		}
		p.field("Warning", r.Warning)
	case app.PluginRemoval:
		p.line("Removed %s.", r.Name)
	case app.PluginGuideText:
		p.WriteString(strings.TrimRight(r.Body, "\n") + "\n")
	}
	return p.flush(w)
}

func pluginCount(n int) string {
	if n == 1 {
		return "1 character"
	}
	return strconv.Itoa(n) + " characters"
}

func renderPluginPackage(p *textPage, pkg app.PluginPackage) {
	title := pkg.Name
	if pkg.Version != "" {
		title += " " + pkg.Version
	}
	p.line("%s", strings.TrimSpace(title+" "+dash(pkg.Description)))
	source := oneLine(pkg.Source)
	if pkg.Subdir != "" {
		source += " in " + pkg.Subdir
	}
	p.field("Source", source)
	p.field("Ref", pkg.Ref)
	p.field("Commit", pkg.Commit)
}

func renderPluginView(p *textPage, v app.PluginView) {
	renderPluginPackage(p, v.PluginPackage)
	p.field("State", v.State)
	p.field("Enabled", strings.Join(v.Enabled, ", "))
	p.line("Size here: %s", pluginCount(v.Characters))
	for _, name := range slices.Sorted(maps.Keys(v.Settings)) {
		value := "(not set)"
		if set := v.Values[name]; set != "" {
			value = set
		}
		p.line("Setting %s = %s — %s", name, value, v.Settings[name].Description)
	}
}

// renderPluginPlan shows everything that would be stored, including text
// whose conditions do not hold here: it may apply to another device.
func renderPluginPlan(p *textPage, r app.PluginPlan) {
	renderPluginPackage(p, r.Plugin)
	if r.Before != nil && (r.Before.Commit != r.Plugin.Commit || r.Before.Version != r.Plugin.Version) {
		p.line("Was: %s", strings.TrimSpace(r.Before.Version+" "+r.Before.Commit))
	}
	p.line("Always-on text: at most %s of %d", pluginCount(r.Characters), app.PluginTextLimit)
	for _, name := range slices.Sorted(maps.Keys(r.Plugin.Settings)) {
		p.line("Setting %s — %s", name, r.Plugin.Settings[name].Description)
	}
	if r.Status == "added" || r.Status == "updated" || r.Status == "unchanged" {
		p.line("\nThe plugin is %s.", r.Status)
		if r.Status == "added" {
			p.line("It is not enabled yet: run ctxferry plugin enable %s.", r.Plugin.Name)
		}
		return
	}
	for _, f := range r.Files {
		heading := f.File
		if f.When != nil {
			heading += " (every session" + pluginConditions(*f.When) + ")"
		} else if f.Change != "removed" {
			heading += " (guide, read on demand)"
		}
		if r.Before != nil {
			heading += " " + f.Change
		}
		p.line("\n==== %s", heading)
		switch {
		case f.Change == "removed" || r.Before != nil && f.Change == "unchanged":
		case f.Diff != "":
			p.line("%s", strings.TrimRight(f.Diff, "\n"))
		default:
			p.line("%s", strings.TrimRight(f.Body, "\n"))
		}
	}
	if len(r.Unused) > 0 {
		const most = 10
		names := r.Unused[:min(len(r.Unused), most)]
		p.line("\nNot used by CtxFerry and not stored: %s%s", strings.Join(quoteAll(names), ", "),
			map[bool]string{true: ", …", false: ""}[len(r.Unused) > most])
	}
	p.line("\nNothing is stored yet. To accept exactly this, repeat the command with --confirm %s", r.Confirm)
}

func quoteAll(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = oneLine(n)
	}
	return out
}

func pluginConditions(w app.PluginWhen) string {
	var parts []string
	if len(w.DeviceTags) > 0 {
		parts = append(parts, "the device has "+strings.Join(w.DeviceTags, " and "))
	}
	if len(w.Settings) > 0 {
		parts = append(parts, strings.Join(w.Settings, " and ")+" is set")
	}
	if len(parts) == 0 {
		return ""
	}
	return ", when " + strings.Join(parts, " and ")
}
