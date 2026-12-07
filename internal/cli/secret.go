package cli

import (
	"context"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const secretBindHelp = `Create or update a SecretBinding: an alias for one provider entry.

--from names the entry as a URI under a named provider (ctxferry provider add):
  infisical://<provider>/<path>#<KEY>
  bitwarden://<provider>/<entry-id>
--resource attaches the secret to a Resource; it is then addressed as
<resource>:<alias> and inherited by the Resource's children.
--confirm-each-run requires approval for every run that delivers it.

Reference a binding from an env template, e.g.
  ctxferry env set OPENAI_API_KEY '{{secret.openai}}'`

const importEnvHelp = `Create provider entries from env file fields and bind each one.

Each selected field becomes an entry keyed by the field name under --from (a
provider URI without #key) and a SecretBinding whose alias is the field name
as a slug. --set-env also maps each field in the Project's env (or --variant's). Values
never leave the provider transfer.

Entries are created only when absent. --recover <field> verifies an existing
entry against the source field and binds it instead; a failed batch lists the
fields it already created.`

func secretCommands(ctx context.Context, invoke invoker, project *string) (*cobra.Command, *cobra.Command) {
	secret := &cobra.Command{Use: "secret", Short: "Bind provider entries and check their availability"}
	list := &cobra.Command{Use: "list", Short: "List SecretBindings without contacting a provider", Args: cobra.NoArgs,
		RunE: withCWD(invoke, func(a app.App, cwd string) (any, error) { return a.ListSecrets(ctx, *project, cwd) })}
	var statusVariant string
	status := &cobra.Command{Use: "status [alias]", Short: "Check the secrets exec would deliver here (or one) on this device", Args: cobra.MaximumNArgs(1)}
	status.Flags().StringVar(&statusVariant, "variant", "", "Variant (default: the one matching this branch, else none)")
	status.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			ref := ""
			if len(args) > 0 {
				ref = args[0]
			}
			return a.StatusSecret(ctx, *project, cwd, statusVariant, ref)
		})(cmd, args)
	}
	var in app.SecretBindInput
	bind := &cobra.Command{Use: "bind <alias>", Short: "Bind an alias to a provider entry", Long: secretBindHelp, Args: cobra.ExactArgs(1)}
	bind.Flags().StringVar(&in.From, "from", "", "Provider entry URI")
	bind.Flags().StringVar(&in.Resource, "resource", "", "Resource the secret belongs to")
	bind.Flags().StringVar(&in.Purpose, "purpose", "", "What the secret is for")
	bind.Flags().BoolVar(&in.ConfirmEachRun, "confirm-each-run", false, "Require approval for every run that delivers it")
	bind.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			in.Alias = args[0]
			return a.BindSecret(ctx, *project, cwd, in)
		})(cmd, args)
	}
	var imp app.EnvImport
	importEnv := &cobra.Command{Use: "import-env <file>", Short: "Create provider entries from env file fields and bind them", Long: importEnvHelp, Args: cobra.ExactArgs(1)}
	importEnv.Flags().BoolVar(&imp.ScanOnly, "scan-only", false, "Only list the file's field names")
	importEnv.Flags().StringVar(&imp.From, "from", "", "Provider location URI without #key")
	importEnv.Flags().StringVar(&imp.Resource, "resource", "", "Resource the secrets belong to")
	importEnv.Flags().StringArrayVar(&imp.Fields, "field", nil, "Field to import (repeatable; default: every field)")
	importEnv.Flags().StringArrayVar(&imp.Recover, "recover", nil, "Field whose existing entry to verify and bind (repeatable)")
	importEnv.Flags().BoolVar(&imp.ConfirmEachRun, "confirm-each-run", false, "Require approval for every run that delivers them")
	importEnv.Flags().BoolVar(&imp.SetEnv, "set-env", false, "Also map each field in the Project's env")
	importEnv.Flags().StringVar(&imp.Variant, "variant", "", "With --set-env, map the fields in this variant's env")
	importEnv.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			return a.ImportEnv(ctx, *project, cwd, args[0], imp)
		})(cmd, args)
	}
	secret.AddCommand(list, status, bind, importEnv)

	providers := &cobra.Command{Use: "provider", Short: "Configure named providers and authenticate them on this device"}
	var p app.NamedProvider
	add := &cobra.Command{Use: "add <name>", Short: "Add or update a named provider (shared, non-secret settings)", Args: cobra.ExactArgs(1)}
	add.Flags().StringVar(&p.Provider, "provider", "", "Provider adapter: infisical or bitwarden")
	add.Flags().StringVar(&p.Method, "method", "", "Authentication method")
	add.Flags().StringVar(&p.ProjectID, "backend-project", "", "Backend project ID")
	add.Flags().StringVar(&p.Environment, "environment", "", "Backend environment")
	add.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) { return a.AddProvider(ctx, args[0], p) })(cmd, args)
	}
	login := &cobra.Command{Use: "login <name>", Short: "Authenticate a named provider on this device", Args: cobra.ExactArgs(1)}
	login.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) {
			if *project != "" {
				return nil, app.Fail("usage", "provider login applies to this workspace and device")
			}
			return a.LoginNamedProvider(ctx, args[0])
		})(cmd, args)
	}
	plist := &cobra.Command{Use: "list", Short: "List named providers", Args: cobra.NoArgs,
		RunE: invoke(func(a app.App) (any, error) { return a.ListProviders(ctx) })}
	providers.AddCommand(add, login, plist)
	return secret, providers
}
