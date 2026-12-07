package cli

import (
	"context"
	"os"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// withCWD runs fn with the current working directory.
func withCWD(invoke invoker, fn func(app.App, string) (any, error)) func(*cobra.Command, []string) error {
	return invoke(func(a app.App) (any, error) {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		return fn(a, cwd)
	})
}

func projectCommand(ctx context.Context, invoke invoker, selector *string) *cobra.Command {
	project := &cobra.Command{Use: "project", Short: "Bind and describe Projects"}
	var slug, summary string
	bind := &cobra.Command{Use: "bind [path]", Short: "Bind a directory (default: the current one) to a Project", Args: cobra.MaximumNArgs(1)}
	bind.Flags().StringVar(&slug, "slug", "", "Explicit unique Project slug")
	bind.Flags().StringVar(&summary, "summary", "", "One-line Project summary for agents")
	bind.RunE = func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("slug") && slug == "" {
			return invoke(func(app.App) (any, error) { return nil, app.Fail("usage", "slug must not be empty") })(cmd, args)
		}
		return invoke(func(a app.App) (any, error) {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}
			return a.BindProjectWith(ctx, path, slug, *selector, summary)
		})(cmd, args)
	}
	var all bool
	list := &cobra.Command{Use: "list", Short: "List local Projects", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) { return a.ListProjectsAll(ctx, all) })}
	list.Flags().BoolVar(&all, "all", false, "Include unsubscribed Projects")
	inspect := &cobra.Command{Use: "inspect [uuid-or-slug]", Short: "Inspect a Project, its checkouts and its topology", Args: cobra.MaximumNArgs(1)}
	inspect.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			sel := *selector
			if len(args) > 0 {
				if sel != "" && sel != args[0] {
					return nil, app.Fail("usage", "conflicting Project selectors")
				}
				sel = args[0]
			}
			return a.InspectProject(ctx, sel, cwd)
		})(cmd, args)
	}
	for _, enabled := range []bool{true, false} {
		name := "unsubscribe"
		if enabled {
			name = "subscribe"
		}
		command := &cobra.Command{Use: name + " <project>", Short: "Change whether this device syncs a Project", Args: cobra.ExactArgs(1)}
		command.RunE = func(cmd *cobra.Command, args []string) error {
			return invoke(func(a app.App) (any, error) { return a.Subscribe(ctx, args[0], enabled) })(cmd, args)
		}
		project.AddCommand(command)
	}
	change := func(use, short string, args cobra.PositionalArgs, build func([]string) app.ProjectChange) *cobra.Command {
		cmd := &cobra.Command{Use: use, Short: short, Args: args}
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			return withCWD(invoke, func(a app.App, cwd string) (any, error) {
				return a.ChangeProject(ctx, *selector, cwd, build(args))
			})(cmd, args)
		}
		return cmd
	}
	remote := &cobra.Command{Use: "remote", Short: "Manage the Project's Git remotes"}
	remote.AddCommand(change("add <url>", "Accept a Git remote URL as this Project's repository", cobra.ExactArgs(1),
		func(a []string) app.ProjectChange { return app.ProjectChange{AddRemote: a[0]} }))
	tag := &cobra.Command{Use: "tag", Short: "Manage Project tags (they select tag-scoped config and context)"}
	tag.AddCommand(change("add <tag...>", "Add tags", cobra.MinimumNArgs(1), func(a []string) app.ProjectChange { return app.ProjectChange{AddTags: a} }),
		change("remove <tag...>", "Remove tags", cobra.MinimumNArgs(1), func(a []string) app.ProjectChange { return app.ProjectChange{RemoveTags: a} }))
	link := &cobra.Command{Use: "link", Short: "Manage links to related Projects"}
	var purpose string
	addLink := change("add <project>", "Link a related Project with a purpose", cobra.ExactArgs(1), func(a []string) app.ProjectChange {
		return app.ProjectChange{AddLink: &app.ProjectLinkInput{Target: a[0], Purpose: purpose}}
	})
	addLink.Flags().StringVar(&purpose, "purpose", "", "Why the Projects are related")
	link.AddCommand(addLink, change("remove <project>", "Remove a link", cobra.ExactArgs(1),
		func(a []string) app.ProjectChange { return app.ProjectChange{RemoveLink: a[0]} }))
	var newSummary string
	setSummary := change("summary <text>", "Replace the Project summary", cobra.ExactArgs(1), func(a []string) app.ProjectChange {
		newSummary = a[0]
		return app.ProjectChange{Summary: &newSummary}
	})
	project.AddCommand(bind, list, inspect, remote, tag, link, setSummary)
	return project
}
