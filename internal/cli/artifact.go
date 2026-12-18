package cli

import (
	"context"
	"os"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const artifactHelp = `Store run outputs, validation material and reports outside Git (ADR 0005).

An artifact is an immutable bundle of files in a Project: a report (Markdown or
HTML, published to the Workspace's report site), a result (evidence such as
*.trx files), a trace (logs and experiment output) or a fixture (inputs to
pull on another device). Bytes go to the Workspace's Cloudflare R2 bucket
(ctxferry artifact store set); sync carries only the small records. A name
refers to the newest version; <name>@<id-prefix> or a UUID picks one.`

func artifactCommand(ctx context.Context, invoke invoker, selector *string) *cobra.Command {
	group := &cobra.Command{Use: "artifact", Short: "Store, publish and retrieve artifacts in the object store", Long: artifactHelp}
	cwdRun := func(fn func(app.App, string) (any, error)) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			return invoke(func(a app.App) (any, error) {
				cwd, err := os.Getwd()
				if err != nil {
					return nil, err
				}
				return fn(a, cwd)
			})(cmd, args)
		}
	}
	group.RunE = func(cmd *cobra.Command, _ []string) error {
		return invoke(func(app.App) (any, error) { return map[string]any{"help": cmd.UsageString()}, nil })(cmd, nil)
	}

	var in app.ArtifactAddInput
	var encrypt, noEncrypt bool
	add := &cobra.Command{Use: "add <path>...", Short: "Capture files or directories as one artifact and upload it", Args: cobra.MinimumNArgs(1)}
	add.Flags().StringVar(&in.Kind, "kind", "", "report, result, trace or fixture (default: report for one .md/.html page, else result)")
	add.Flags().StringVar(&in.Name, "name", "", "Series name (default: from the first path)")
	add.Flags().StringVar(&in.Summary, "summary", "", "One line for lists and context inject")
	add.Flags().StringVar(&in.RunID, "run", "", "Attach to a run (default: $CTXFERRY_RUN_ID inside exec --run)")
	add.Flags().BoolVar(&in.Local, "local", false, "Keep on this device; never upload")
	add.Flags().BoolVar(&in.NoWait, "no-wait", false, "Queue the upload for the next sync instead of uploading now")
	add.Flags().BoolVar(&encrypt, "encrypt", false, "Encrypt with the store's age recipient (never published to the site)")
	add.Flags().BoolVar(&noEncrypt, "no-encrypt", false, "Do not encrypt, even if the store encrypts by default")
	add.Flags().BoolVar(&in.IncludeHidden, "include-hidden", false, "Also store dotfiles inside the given directories (.git is always left out)")
	add.Flags().StringArrayVar(&in.AcceptFiles, "accept-file", nil, "Store this bundle path although it has credential-like content (repeatable)")
	add.Flags().BoolVar(&in.Yes, "yes", false, "Confirm a bundle larger than 1 GiB")
	add.RunE = func(cmd *cobra.Command, args []string) error {
		return cwdRun(func(a app.App, cwd string) (any, error) {
			if encrypt && noEncrypt {
				return nil, app.Fail("usage", "choose --encrypt or --no-encrypt")
			}
			if encrypt || noEncrypt {
				in.Encrypt = &encrypt
			}
			if cmd.Flags().Changed("run") && in.RunID == "" {
				return nil, app.Fail("usage", "run must not be empty")
			}
			if run := os.Getenv("CTXFERRY_RUN_ID"); in.RunID == "" && run != "" || in.RunID != "" && in.RunID == run {
				in.RunID, in.PendingRun = run, true
			}
			in.Paths = args
			return a.AddArtifact(ctx, *selector, cwd, in)
		})(cmd, args)
	}

	var filter app.ArtifactFilter
	list := &cobra.Command{Use: "list", Short: "List the Project's artifacts, newest first", Args: cobra.NoArgs}
	list.Flags().StringVar(&filter.Kind, "kind", "", "Only this kind")
	list.Flags().StringVar(&filter.Name, "name", "", "Only versions of this name")
	list.Flags().StringVar(&filter.Run, "run", "", "Only artifacts of this run")
	list.Flags().BoolVar(&filter.Latest, "latest", false, "Only the newest version of each name")
	list.RunE = cwdRun(func(a app.App, cwd string) (any, error) { return a.ListArtifacts(ctx, *selector, cwd, filter) })

	inspect := &cobra.Command{Use: "inspect <ref>", Short: "Show an artifact, its run and its files", Args: cobra.ExactArgs(1)}
	inspect.RunE = func(cmd *cobra.Command, args []string) error {
		return cwdRun(func(a app.App, cwd string) (any, error) { return a.InspectArtifact(ctx, *selector, cwd, args[0]) })(cmd, args)
	}

	var to string
	pull := &cobra.Command{Use: "pull <ref>", Short: "Download, verify and write an artifact into a new directory", Args: cobra.ExactArgs(1)}
	pull.Flags().StringVar(&to, "to", "", "New destination directory (default: ./<name>)")
	pull.RunE = func(cmd *cobra.Command, args []string) error {
		return cwdRun(func(a app.App, cwd string) (any, error) { return a.PullArtifact(ctx, *selector, cwd, args[0], to) })(cmd, args)
	}

	var local bool
	open := &cobra.Command{Use: "open <ref>", Short: "Print the report URL, or the path of a local rendered copy", Args: cobra.ExactArgs(1)}
	open.Flags().BoolVar(&local, "local", false, "Render a local copy even when the site has the artifact")
	open.RunE = func(cmd *cobra.Command, args []string) error {
		return cwdRun(func(a app.App, cwd string) (any, error) { return a.OpenArtifact(ctx, *selector, cwd, args[0], local) })(cmd, args)
	}

	var allLocal bool
	push := &cobra.Command{Use: "push [<ref>...]", Short: "Upload queued artifacts now (or the named ones)"}
	push.Flags().BoolVar(&allLocal, "all-local", false, "Also upload artifacts kept on this device, such as migrated ones")
	push.RunE = func(cmd *cobra.Command, args []string) error {
		return cwdRun(func(a app.App, cwd string) (any, error) { return a.PushArtifacts(ctx, *selector, cwd, args, allLocal) })(cmd, args)
	}

	del := &cobra.Command{Use: "delete <ref>", Short: "Delete one artifact version and its site pages", Args: cobra.ExactArgs(1)}
	del.RunE = func(cmd *cobra.Command, args []string) error {
		return cwdRun(func(a app.App, cwd string) (any, error) { return a.DeleteArtifact(ctx, *selector, cwd, args[0]) })(cmd, args)
	}

	var pruneKind, olderThan, preview string
	prune := &cobra.Command{Use: "prune", Short: "Preview, then delete artifacts of a kind older than a period", Args: cobra.NoArgs}
	prune.Flags().StringVar(&pruneKind, "kind", app.ArtifactTrace, "Kind to prune")
	prune.Flags().StringVar(&olderThan, "older-than", "30d", "Age such as 30d or 12h")
	prune.Flags().StringVar(&preview, "preview", "", "Delete exactly the set an earlier preview showed")
	prune.RunE = cwdRun(func(a app.App, cwd string) (any, error) {
		return a.PruneArtifacts(ctx, *selector, cwd, pruneKind, olderThan, preview)
	})

	var dryRun bool
	gc := &cobra.Command{Use: "gc", Short: "Delete stored blobs and site pages no live artifact references", Args: cobra.NoArgs}
	gc.Flags().BoolVar(&dryRun, "dry-run", false, "Only report what would be deleted")
	gc.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) { return a.CollectArtifactGarbage(ctx, dryRun) })(cmd, args)
	}

	group.AddCommand(add, list, inspect, pull, open, push, del, prune, gc, artifactStoreCommand(ctx, invoke))
	return group
}

const storeHelp = `Configure the Workspace's Cloudflare R2 artifact store.

Blobs go to --bucket through the R2 S3 API of --account, signed with an R2
API token whose access key ID and secret access key are read from your
secret provider (--access-key-id-from and --secret-access-key-from take the
same sources as secret bind --from). Reports go to --site-bucket, which a
custom domain behind Cloudflare Access serves at --site-url. Optional age
encryption seals artifacts to --encryption-recipient; --encryption-identity-from
names the provider entry holding its AGE-SECRET-KEY-1… identity.

set replaces the whole configuration. check probes the bucket and confirms
that the site refuses anonymous requests before reports are published.`

func artifactStoreCommand(ctx context.Context, invoke invoker) *cobra.Command {
	group := &cobra.Command{Use: "store", Short: "Configure and check the Cloudflare R2 artifact store", Long: storeHelp}
	group.RunE = func(cmd *cobra.Command, _ []string) error {
		return invoke(func(app.App) (any, error) { return map[string]any{"help": cmd.UsageString()}, nil })(cmd, nil)
	}
	var in app.ArtifactStoreInput
	set := &cobra.Command{Use: "set", Short: "Replace the Workspace's artifact store configuration", Args: cobra.NoArgs, Long: storeHelp}
	f := set.Flags()
	f.StringVar(&in.Account, "account", "", "Cloudflare account ID")
	f.StringVar(&in.Endpoint, "endpoint", "", "S3 API endpoint (default: https://<account>.r2.cloudflarestorage.com)")
	_ = f.MarkHidden("endpoint")
	f.StringVar(&in.Bucket, "bucket", "", "R2 bucket for blobs")
	f.StringVar(&in.AccessKeyIDFrom, "access-key-id-from", "", "Secret source of the R2 access key ID")
	f.StringVar(&in.SecretKeyFrom, "secret-access-key-from", "", "Secret source of the R2 secret access key")
	f.StringVar(&in.SiteBucket, "site-bucket", "", "R2 bucket served as the report site")
	f.StringVar(&in.SiteURL, "site-url", "", "https:// URL of the site's custom domain")
	f.StringVar(&in.EncryptionRecipient, "encryption-recipient", "", "age1… recipient for encrypted artifacts")
	f.StringVar(&in.EncryptionIdentityFrom, "encryption-identity-from", "", "Secret source of the AGE-SECRET-KEY-1… identity")
	f.BoolVar(&in.EncryptByDefault, "encrypt-by-default", false, "Encrypt every artifact unless add --no-encrypt")
	set.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) { return a.SetArtifactStore(ctx, in) })(cmd, args)
	}
	show := &cobra.Command{Use: "show", Short: "Show the artifact store configuration", Args: cobra.NoArgs}
	show.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) { return a.ShowArtifactStore(ctx) })(cmd, args)
	}
	check := &cobra.Command{Use: "check", Short: "Probe the bucket and the site's access protection", Args: cobra.NoArgs}
	check.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) { return a.CheckArtifactStore(ctx) })(cmd, args)
	}
	group.AddCommand(set, show, check)
	return group
}

func runCommand(ctx context.Context, invoke invoker, selector *string) *cobra.Command {
	group := &cobra.Command{Use: "run", Short: "List runs recorded by exec --run"}
	cwdRun := func(fn func(app.App, string) (any, error)) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			return invoke(func(a app.App) (any, error) {
				cwd, err := os.Getwd()
				if err != nil {
					return nil, err
				}
				return fn(a, cwd)
			})(cmd, args)
		}
	}
	group.RunE = func(cmd *cobra.Command, _ []string) error {
		return invoke(func(app.App) (any, error) { return map[string]any{"help": cmd.UsageString()}, nil })(cmd, nil)
	}
	list := &cobra.Command{Use: "list", Short: "List the Project's runs, newest first", Args: cobra.NoArgs}
	list.RunE = cwdRun(func(a app.App, cwd string) (any, error) { return a.ListRuns(ctx, *selector, cwd) })
	inspect := &cobra.Command{Use: "inspect <run-id>", Short: "Show a run and its artifacts", Args: cobra.ExactArgs(1)}
	inspect.RunE = func(cmd *cobra.Command, args []string) error {
		return cwdRun(func(a app.App, cwd string) (any, error) { return a.InspectRun(ctx, *selector, cwd, args[0]) })(cmd, args)
	}
	var summary string
	note := &cobra.Command{Use: "note <run-id>", Short: "Set a run's summary", Args: cobra.ExactArgs(1)}
	note.Flags().StringVar(&summary, "summary", "", "Conclusion to record")
	note.RunE = func(cmd *cobra.Command, args []string) error {
		return cwdRun(func(a app.App, cwd string) (any, error) { return a.NoteRun(ctx, *selector, cwd, args[0], summary) })(cmd, args)
	}
	group.AddCommand(list, inspect, note)
	return group
}
