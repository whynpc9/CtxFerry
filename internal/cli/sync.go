package cli

import (
	"context"
	"io"
	"os"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/platform"
	"github.com/whynpc9/CtxFerry/internal/store"
)

func syncCommand(ctx context.Context, invoke func(func(app.App) (any, error)) func(*cobra.Command, []string) error) *cobra.Command {
	group := &cobra.Command{Use: "sync", Short: "Synchronize shared plaintext context", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) { return a.Sync(ctx) })}
	var remote, branch, preview string
	enable := &cobra.Command{Use: "enable", Short: "Verify Git access and private GitHub identity (no upload)", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) { return a.EnableSync(ctx, remote, branch) })}
	enable.Flags().StringVar(&remote, "remote", "", "Dedicated private GitHub repository URL")
	enable.Flags().StringVar(&branch, "branch", "ctxferry-v1", "Sync branch")
	plan := &cobra.Command{Use: "preview", Short: "List exact plaintext upload files; inspect shared source material before publishing", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) { return a.PreviewSync(ctx) })}
	init := &cobra.Command{Use: "init", Short: "Explicitly create the sync branch with an expected-absent lease", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) { return a.InitSync(ctx, preview) })}
	init.Flags().StringVar(&preview, "preview", "", "Required current preview ID")
	status := &cobra.Command{Use: "status", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) { return a.SyncStatus(ctx) })}
	check := &cobra.Command{Use: "check", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) { return a.CheckSync(ctx) })}
	var take, token, file string
	detail := &cobra.Command{Use: "conflicts <record-uuid>", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) { return a.Conflict(ctx, args[0]) })(c, args)
	}}
	resolve := &cobra.Command{Use: "resolve <record-uuid>", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) {
			var b []byte
			if file != "" {
				f, e := os.Open(file)
				if e != nil {
					return nil, app.Fail("usage", "cannot open resolution file")
				}
				defer f.Close()
				b, e = io.ReadAll(io.LimitReader(f, app.BodyLimit+app.MetadataLimit+1))
				if e != nil || len(b) > app.BodyLimit+app.MetadataLimit {
					return nil, app.Fail("size-limit", "resolution file exceeds limit")
				}
			}
			return a.Resolve(ctx, args[0], token, take, b)
		})(c, args)
	}}
	resolve.Flags().StringVar(&take, "take", "", "Explicit choice: local or remote")
	resolve.Flags().StringVar(&token, "if-conflict", "", "Required conflict ID from sync status")
	resolve.Flags().StringVar(&file, "file", "", "Strict context replacement JSON with inline body")
	auto := &cobra.Command{Use: "auto [on|off|status]", Short: "Set or inspect automatic sync on this device", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		mode := "status"
		if len(args) == 1 {
			mode = args[0]
		}
		return invoke(func(a app.App) (any, error) { return a.SyncAuto(ctx, mode) })(cmd, args)
	}}
	uninstall := &cobra.Command{Use: "uninstall-service", Short: "Remove the user sync service for this data directory", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) { return platform.UninstallSyncService(ctx, a.DataDir) })}
	var untilIdle bool
	serve := &cobra.Command{Use: "serve", Short: "Run the sync service in the foreground", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) {
		if untilIdle {
			return nil, a.SyncUntilIdle(ctx)
		}
		return nil, a.ServeSync(ctx)
	})}
	serve.Flags().BoolVar(&untilIdle, "until-idle", false, "Exit after queued work settles")
	_ = serve.Flags().MarkHidden("until-idle")
	install := &cobra.Command{Use: "install-service", Short: "Start background sync with the user session", Args: cobra.NoArgs, RunE: invoke(func(a app.App) (any, error) {
		if _, err := os.Stat(store.Path(a.DataDir)); err != nil {
			if os.IsNotExist(err) {
				return nil, store.ErrNotInitialized
			}
			return nil, err
		}
		return platform.InstallSyncService(ctx, a.DataDir)
	})}
	group.AddCommand(auto, uninstall, serve, install, enable, plan, init, status, check, detail, resolve)
	return group
}

func joinCommand(ctx context.Context, invoke func(func(app.App) (any, error)) func(*cobra.Command, []string) error) *cobra.Command {
	var branch string
	var projects []string
	var all bool
	cmd := &cobra.Command{Use: "join <git-remote>", Args: cobra.ExactArgs(1)}
	cmd.Flags().StringVar(&branch, "branch", "ctxferry-v1", "Existing sync branch")
	cmd.Flags().StringArrayVar(&projects, "subscribe", nil, "Project UUID or slug to subscribe to")
	cmd.Flags().BoolVar(&all, "all-projects", false, "Subscribe to every Project")
	cmd.RunE = func(c *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) {
			return refreshedShims(ctx, a)(a.Join(ctx, args[0], branch, projects, all))
		})(c, args)
	}
	return cmd
}

// refreshedShims brings enabled shims up to date after join installed
// rules (sync rounds refresh them themselves). A refresh failure does not
// undo the join; shim status reports it.
func refreshedShims(ctx context.Context, a app.App) func(app.SyncResult, error) (any, error) {
	return func(r app.SyncResult, err error) (any, error) {
		if err == nil {
			_ = a.RefreshShims(ctx)
		}
		return r, err
	}
}
