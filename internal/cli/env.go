package cli

import (
	"context"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const envSetHelp = `Set one variable in the Project's env, or in a variant.

The value is a template rendered by ctxferry exec: literal text plus
placeholders such as {{res.<name>.url}}, {{res.<name>.host}},
{{secret.<alias>}} and {{secret.<resource>:<alias>}}. Values that look like
credentials are refused: bind them with ctxferry secret bind.

Most Projects need only the base env. A variant overlays it for some branches
(--branch, repeatable glob) or when selected with --variant: its entries
replace base entries of the same name and the rest are inherited. --branch
replaces the variant's patterns; with --variant and --branch alone, set only
the patterns.

Examples:
  ctxferry env set DATABASE_URL 'mysql://{{res.sakila.user}}:{{secret.sakila:password}}@{{res.sakila.host}}:{{res.sakila.port}}/sakila'
  ctxferry env set --variant dameng --branch dameng --branch 'dameng/*' DB_URL '{{res.dm.url}}'`

const envUnsetHelp = `Remove variables from the Project's env, or from a variant.

With --variant and no names, remove the whole variant.`

func envCommand(ctx context.Context, invoke invoker, selector *string) *cobra.Command {
	group := &cobra.Command{Use: "env", Short: "Set the env exec renders for the Project and its variants"}
	var variant string
	var branches []string
	set := &cobra.Command{Use: "set [--variant <v>] [--branch <glob>]... <NAME> <template>", Short: "Set one env template", Long: envSetHelp,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 2 || len(args) == 0 && cmd.Flags().Changed("branch") {
				return nil
			}
			return app.Fail("usage", "use ctxferry env set [--variant <v>] [--branch <glob>]... <NAME> <template>")
		}}
	set.Flags().StringVar(&variant, "variant", "", "Variant to edit instead of the base env")
	set.Flags().StringArrayVar(&branches, "branch", nil, "Branch glob that selects the variant (repeatable; replaces its patterns)")
	set.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			change := app.EnvChange{Variant: variant}
			if len(args) == 2 {
				change.Set = map[string]string{args[0]: args[1]}
			}
			if cmd.Flags().Changed("branch") {
				change.BranchPatterns = &branches
			}
			return a.ChangeEnv(ctx, *selector, cwd, change)
		})(cmd, args)
	}
	var unsetVariant string
	unset := &cobra.Command{Use: "unset [--variant <v>] [<NAME>...]", Short: "Remove env entries, or a whole variant", Long: envUnsetHelp,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && unsetVariant == "" {
				return app.Fail("usage", "use ctxferry env unset [--variant <v>] <NAME>...")
			}
			return nil
		}}
	unset.Flags().StringVar(&unsetVariant, "variant", "", "Variant to edit; without names, remove it")
	unset.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			return a.ChangeEnv(ctx, *selector, cwd, app.EnvChange{Variant: unsetVariant, Unset: args, RemoveVariant: len(args) == 0})
		})(cmd, args)
	}
	var listVariant string
	list := &cobra.Command{Use: "list", Short: "Show the env, its variants and what exec renders here", Args: cobra.NoArgs}
	list.Flags().StringVar(&listVariant, "variant", "", "Show the effective env with this variant")
	list.RunE = withCWD(invoke, func(a app.App, cwd string) (any, error) { return a.ListEnv(ctx, *selector, cwd, listVariant) })
	group.AddCommand(set, unset, list, envAutoCommand(ctx, invoke, selector))
	return group
}
