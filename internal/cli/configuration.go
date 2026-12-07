package cli

import (
	"context"
	"encoding/json"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const configSetHelp = `Set one configuration key at a scope.

Scopes, from lowest to highest precedence: global, tag:<name> (Projects with
the tag), project (the default), profile:<name> and local (this device only).
Keys are workflow.* and agent.* preferences and env.<NAME> variables, which
exec delivers as literal values.

The value is stored as a string. With --json a value that is valid JSON (an
object, array, number or boolean) is stored as that JSON instead. Values that
look like credentials are refused: bind them with ctxferry secret bind.`

func configurationCommands(ctx context.Context, invoke invoker, selector *string) (*cobra.Command, *cobra.Command) {
	config := &cobra.Command{Use: "config", Short: "Set configuration at the global, tag, project, profile or local scope"}
	for _, action := range []string{"set", "unset"} {
		var scope string
		cmd := &cobra.Command{Use: "unset <key>", Short: "Remove one key from a scope", Args: cobra.ExactArgs(1)}
		if action == "set" {
			cmd.Use, cmd.Short, cmd.Long, cmd.Args = "set <key> <value>", "Set one key at a scope", configSetHelp, cobra.ExactArgs(2)
		}
		cmd.Flags().StringVar(&scope, "scope", "project", "global, tag:<name>, project, profile:<name> or local")
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			return withCWD(invoke, func(a app.App, cwd string) (any, error) {
				sc, err := app.ParseConfigScope(scope)
				if err != nil {
					return nil, err
				}
				change := app.ConfigurationChange{Scope: sc, Key: args[0]}
				if action == "set" {
					change.Value, err = configValue(cmd, args[1])
					if err != nil {
						return nil, err
					}
				}
				return a.ChangeConfiguration(ctx, *selector, cwd, change)
			})(cmd, args)
		}
		config.AddCommand(cmd)
	}
	var profile string
	var explain bool
	show := &cobra.Command{Use: "show", Short: "Show effective configuration and the scope each key comes from", Args: cobra.NoArgs}
	show.Flags().StringVar(&profile, "profile", "", "Explain for this Profile")
	show.Flags().BoolVar(&explain, "explain", false, "Also list the lower scopes each key overrides")
	show.RunE = withCWD(invoke, func(a app.App, cwd string) (any, error) {
		return a.ExplainConfiguration(ctx, *selector, cwd, profile, explain)
	})
	config.AddCommand(show)
	return config, profileCommand(ctx, invoke, selector)
}

// configValue stores a plain string unless --json is given and the value is
// valid JSON.
func configValue(cmd *cobra.Command, raw string) (json.RawMessage, error) {
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON && json.Valid([]byte(raw)) {
		return json.RawMessage(raw), nil
	}
	return json.Marshal(raw)
}

func profileCommand(ctx context.Context, invoke invoker, selector *string) *cobra.Command {
	profile := &cobra.Command{Use: "profile", Short: "Manage Profiles: env templates, branch patterns and checkout selection"}
	change := func(use, short string, args cobra.PositionalArgs, build func([]string) (string, app.ProfileChange)) *cobra.Command {
		var name string
		cmd := &cobra.Command{Use: use, Short: short, Args: args}
		if build != nil {
			cmd.Flags().StringVar(&name, "profile", "", "Profile to change (default: the active Profile)")
		}
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			return withCWD(invoke, func(a app.App, cwd string) (any, error) {
				target, c := build(args)
				if target == "" {
					target = name
				}
				return a.ChangeProfile(ctx, *selector, cwd, target, c)
			})(cmd, args)
		}
		return cmd
	}
	create := &cobra.Command{Use: "create <name>", Short: "Create a Profile", Args: cobra.ExactArgs(1)}
	create.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			return a.ChangeProfile(ctx, *selector, cwd, args[0], app.ProfileChange{Create: true})
		})(cmd, args)
	}
	sel := &cobra.Command{Use: "select <name>", Short: "Select a Profile for the current checkout", Args: cobra.ExactArgs(1)}
	sel.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			if args[0] == "" {
				return nil, app.Fail("invalid-profile", "Profile name must not be empty")
			}
			return a.SelectProfile(ctx, *selector, cwd, args[0])
		})(cmd, args)
	}
	clearSelection := &cobra.Command{Use: "clear", Short: "Clear the current checkout's Profile selection", Args: cobra.NoArgs,
		RunE: withCWD(invoke, func(a app.App, cwd string) (any, error) { return a.SelectProfile(ctx, *selector, cwd, "") })}
	list := &cobra.Command{Use: "list", Short: "List Profiles and the active one", Args: cobra.NoArgs,
		RunE: withCWD(invoke, func(a app.App, cwd string) (any, error) { return a.ListProfiles(ctx, *selector, cwd) })}
	env := &cobra.Command{Use: "env", Short: "Edit the Profile's env templates"}
	env.AddCommand(
		change("set <NAME> <template>", "Set an env template, e.g. {{res.db.url}} or {{secret.openai}}", cobra.ExactArgs(2), func(a []string) (string, app.ProfileChange) {
			return "", app.ProfileChange{SetEnv: map[string]string{a[0]: a[1]}}
		}),
		change("unset <NAME...>", "Remove env templates", cobra.MinimumNArgs(1), func(a []string) (string, app.ProfileChange) {
			return "", app.ProfileChange{UnsetEnv: a}
		}))
	branch := &cobra.Command{Use: "branch", Short: "Edit the branch patterns that select the Profile"}
	branch.AddCommand(change("set [pattern...]", "Replace the branch patterns (none clears them)", cobra.ArbitraryArgs, func(a []string) (string, app.ProfileChange) {
		patterns := append([]string{}, a...)
		return "", app.ProfileChange{BranchPatterns: &patterns}
	}))
	profile.AddCommand(create, sel, clearSelection, list, env, branch)
	return profile
}

func explicitProfile(names []string) (string, error) {
	if len(names) > 1 {
		return "", app.Fail("ambiguous-profile", "choose a single explicit Profile")
	}
	if len(names) == 1 {
		if names[0] == "" {
			return "", app.Fail("invalid-profile", "Profile name must not be empty")
		}
		return names[0], nil
	}
	return "", nil
}
