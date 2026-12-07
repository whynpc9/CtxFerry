package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const resourceAddHelp = `Create or update a named Resource.

Endpoints are typed URIs: tcp://host:port (or a bare host:port),
local-tcp://127.0.0.1:port, http(s)://host[:port]/path, unix:///path and
file://path. A shared Resource's endpoints must be routable from other
devices; this device's own address goes in ctxferry resource route.

--parent nests a Resource under another (a database under its server); a child
without endpoints inherits its parent's route. --requires-tag limits the
Resource to devices with every listed tag (see ctxferry device tag).

Examples:
  ctxferry resource add pg --endpoint tcp://db.internal:5432 --requires-tag corp-vpn
  ctxferry resource add app-db --parent pg --attr database=app`

func resourceCommand(ctx context.Context, invoke invoker, selector *string) *cobra.Command {
	group := &cobra.Command{Use: "resource", Short: "Register, route and check Project services"}
	var in app.ResourceInput
	var attrs []string
	add := &cobra.Command{Use: "add <name>", Short: "Create or update a Resource", Long: resourceAddHelp, Args: cobra.ExactArgs(1)}
	add.Flags().StringVar(&in.Parent, "parent", "", "Parent Resource name")
	add.Flags().StringVar(&in.Purpose, "purpose", "", "What the Project uses it for")
	add.Flags().StringArrayVar(&in.Endpoints, "endpoint", nil, "Endpoint URI (repeatable)")
	add.Flags().StringArrayVar(&in.Tags, "tag", nil, "Descriptive tag (repeatable)")
	add.Flags().StringArrayVar(&in.RequiresTags, "requires-tag", nil, "Device tag required to use it (repeatable)")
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
	var tag string
	list := &cobra.Command{Use: "list", Short: "List the Project's Resources", Args: cobra.NoArgs,
		RunE: withCWD(invoke, func(a app.App, cwd string) (any, error) { return a.ListResources(ctx, *selector, cwd, tag) })}
	list.Flags().StringVar(&tag, "tag", "", "Only Resources with this tag")
	inspect := &cobra.Command{Use: "inspect <name>", Short: "Show a Resource, its route on this device and probe history", Args: cobra.ExactArgs(1)}
	inspect.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) { return a.InspectResource(ctx, *selector, cwd, args[0]) })(cmd, args)
	}
	check := &cobra.Command{Use: "check <name>", Short: "Probe the resolved endpoint and record reachability", Args: cobra.ExactArgs(1)}
	check.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) { return a.CheckResource(ctx, *selector, cwd, args[0]) })(cmd, args)
	}
	var proxy string
	var clearRoute bool
	route := &cobra.Command{Use: "route <name> [endpoint]", Short: "Set or clear this device's endpoint and proxy for a Resource", Args: cobra.RangeArgs(1, 2)}
	route.Flags().StringVar(&proxy, "proxy", "", "Device-local proxy host:port")
	route.Flags().BoolVar(&clearRoute, "clear", false, "Remove this device's route")
	route.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			endpoint := ""
			if len(args) > 1 {
				endpoint = args[1]
			}
			if clearRoute && (endpoint != "" || proxy != "") {
				return nil, app.Fail("usage", "--clear takes no endpoint or proxy")
			}
			return a.SetResourceRoute(ctx, *selector, cwd, args[0], endpoint, proxy, clearRoute)
		})(cmd, args)
	}
	group.AddCommand(add, list, inspect, check, route)
	return group
}
