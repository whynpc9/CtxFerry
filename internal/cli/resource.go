package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const resourceAddHelp = `Create or update a named Resource.

The endpoint is one credential-free service URI, such as
mysql://root@127.0.0.1:3306/sakila, postgres://app@db.internal/app,
dm://SYSDBA@10.0.0.5:5236, https://api.example.com, tcp://host:port (or a bare
host:port), unix:///path/to.sock, or a checkout-relative file:// or sqlite://
path. Passwords and token query parameters are refused: bind the secret with
ctxferry secret bind and reference it as {{secret.<res>:<alias>}}.

--parent nests a Resource under another (a database under its server). A child
without an endpoint uses its parent's; a child endpoint that is only a path
(/DMR_BIZ) keeps the parent's scheme, user, host and port. When this device
reaches the service at another address, set it with ctxferry resource override.

Examples:
  ctxferry resource add mysql --endpoint mysql://root@127.0.0.1:3306 --purpose "Local MySQL"
  ctxferry resource add sakila --parent mysql --endpoint /sakila`

const resourceOverrideHelp = `Set or clear this device's endpoint for a Resource.

The override is a full service URI that replaces the shared endpoint on this
device only, such as a local port forward or an absolute SQLite path. It is
never synced. Children that inherit the endpoint inherit the override too.

Examples:
  ctxferry resource override mysql mysql://root@127.0.0.1:13306
  ctxferry resource override mysql --clear`

func resourceCommand(ctx context.Context, invoke invoker, selector *string) *cobra.Command {
	group := &cobra.Command{Use: "resource", Short: "Register the services a Project uses"}
	var in app.ResourceInput
	var attrs []string
	add := &cobra.Command{Use: "add <name>", Short: "Create or update a Resource", Long: resourceAddHelp, Args: cobra.ExactArgs(1)}
	add.Flags().StringVar(&in.Parent, "parent", "", "Parent Resource name")
	add.Flags().StringVar(&in.Purpose, "purpose", "", "What the Project uses it for")
	add.Flags().StringVar(&in.Endpoint, "endpoint", "", "Service URI, or a path under the parent's URI")
	add.Flags().StringArrayVar(&attrs, "attr", nil, "Non-secret attribute key=value (repeatable)")
	add.Flags().BoolVar(&in.Local, "local", false, "Keep the Resource on this device")
	add.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			in.Name = args[0]
			in.Attributes = map[string]string{}
			for _, kv := range attrs {
				k, v, ok := strings.Cut(kv, "=")
				if !ok || k == "" {
					return nil, app.Fail("usage", "--attr requires key=value")
				}
				in.Attributes[k] = v
			}
			return a.AddResource(ctx, *selector, cwd, in)
		})(cmd, args)
	}
	list := &cobra.Command{Use: "list", Short: "List the Project's Resources", Args: cobra.NoArgs,
		RunE: withCWD(invoke, func(a app.App, cwd string) (any, error) { return a.ListResources(ctx, *selector, cwd) })}
	inspect := &cobra.Command{Use: "inspect <name>", Short: "Show a Resource and its endpoint on this device", Args: cobra.ExactArgs(1)}
	inspect.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) { return a.InspectResource(ctx, *selector, cwd, args[0]) })(cmd, args)
	}
	var clearOverride bool
	override := &cobra.Command{Use: "override <name> [endpoint]", Short: "Set or clear this device's endpoint for a Resource",
		Long: resourceOverrideHelp, Args: cobra.RangeArgs(1, 2)}
	override.Flags().BoolVar(&clearOverride, "clear", false, "Remove this device's override")
	override.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			endpoint := ""
			if len(args) > 1 {
				endpoint = args[1]
			}
			if clearOverride && endpoint != "" {
				return nil, app.Fail("usage", "--clear takes no endpoint")
			}
			return a.SetResourceOverride(ctx, *selector, cwd, args[0], endpoint, clearOverride)
		})(cmd, args)
	}
	group.AddCommand(add, list, inspect, override)
	return group
}
