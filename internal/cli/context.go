package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const putHelp = `Create or replace a context document addressed by name.

A name is unique within its scope: project (the default), tag:<name>, global,
or device (stays on this device and never synchronizes). --body gives the
Markdown inline, --file reads it from a file (- reads stdin). --title and
--summary are optional and agent-visible; a replacement keeps the title,
summary and overlay setting unless they are passed again.

--overlay makes the document part of the private AGENTS.md overlay: context
inject prints its whole body at the start of every agent session in the
scope's Projects (global and device: everywhere). Use it for personal working
agreements you would otherwise commit to AGENTS.md; --overlay=false makes it a
reference document again. Everything in a document is agent-visible: keep
secrets in SecretBindings.`

const injectHelp = `Print the private AGENTS.md overlay for the current directory.

The output is Markdown for an agent harness to add at session start: the
overlay documents of the global scope, the Project's tags, the Project and this
device, then a short block of live facts (checkout, branch, devices, exec and
reference documents). Outside a bound Project only global and device overlays
are printed, and with nothing to print the output is empty. By default it only reads the local catalog.
With --auto-sync and sync auto on, wait up to three seconds for a refresh.

Deliver it with ctxferry hook install <agent> (a session hook, extension or
plugin), or let the ctxferry Skill and user-level instructions run it
(ctxferry skill bootstrap).

--format prints the JSON a harness expects from its session hook instead of
Markdown. The hooks CtxFerry installs pass it. The directory is then the one the
harness names in its environment or in the event on stdin, because some
harnesses run hooks elsewhere. --dir names the directory outright.`

func contextCommand(ctx context.Context, invoke invoker, selector *string) *cobra.Command {
	group := &cobra.Command{Use: "context", Short: "Read and write Project context"}
	var scope, title, summary, body, file, ifRevision string
	var overlay bool
	put := &cobra.Command{Use: "put <name>", Short: "Create or replace a named document", Long: putHelp, Args: cobra.ExactArgs(1)}
	put.Flags().StringVar(&scope, "scope", "", "project (default), tag:<name>, global or device (local-only)")
	put.Flags().BoolVar(&overlay, "overlay", false, "Inject the whole document at agent session start (private AGENTS.md overlay)")
	put.Flags().StringVar(&title, "title", "", "Agent-visible title")
	put.Flags().StringVar(&summary, "summary", "", "Agent-visible one-paragraph summary")
	put.Flags().StringVar(&body, "body", "", "Inline UTF-8 Markdown body")
	put.Flags().StringVar(&file, "file", "", "UTF-8 Markdown file; - reads stdin")
	put.Flags().StringVar(&ifRevision, "if-revision", "", "Replace only at this current revision")
	put.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			inline, fromFile := cmd.Flags().Changed("body"), cmd.Flags().Changed("file")
			if inline == fromFile || fromFile && file == "" {
				return nil, app.Fail("usage", "pass one of --body or --file")
			}
			sc, err := app.ParseContextScope(scope)
			if err != nil {
				return nil, err
			}
			var reader io.Reader = cmd.InOrStdin()
			if inline {
				reader = strings.NewReader(body)
			} else if file != "-" {
				f, e := os.Open(file)
				if e != nil {
					return nil, app.Fail("invalid-document", "cannot open body file")
				}
				defer f.Close()
				reader = f
			}
			b, e := io.ReadAll(io.LimitReader(reader, app.BodyLimit+1))
			if e != nil {
				return nil, app.Fail("invalid-document", "cannot read body")
			}
			if len(b) > app.BodyLimit {
				return nil, app.Fail("size-limit", "Markdown body exceeds 1048576 bytes")
			}
			if !utf8.Valid(b) {
				return nil, app.Fail("invalid-document", "body must be UTF-8")
			}
			in := app.ContextInput{Name: args[0], Scope: sc, Body: string(b), IfRevision: ifRevision}
			if cmd.Flags().Changed("title") {
				in.Title = &title
			}
			if cmd.Flags().Changed("summary") {
				in.Summary = &summary
			}
			if cmd.Flags().Changed("overlay") {
				in.Overlay = &overlay
			}
			return a.PutContext(ctx, *selector, cwd, in)
		})(cmd, args)
	}
	var cursor, variant string
	show := &cobra.Command{Use: "show", Short: "Landing page: Project, environment, topology, env, devices, Resources and documents (8 KiB)", Args: cobra.NoArgs}
	show.Flags().StringVar(&variant, "variant", "", "Show this env variant as active")
	show.Flags().StringVar(&cursor, "cursor", "", "Continue the indexes after this cursor")
	show.RunE = withCWD(invoke, func(a app.App, cwd string) (any, error) {
		return a.ShowContext(ctx, *selector, cwd, variant, cursor)
	})
	inject := &cobra.Command{Use: "inject", Short: "Print the private AGENTS.md overlay for this directory (for session hooks)", Long: injectHelp, Args: cobra.NoArgs}
	var format, dir string
	var auto bool
	inject.Flags().BoolVar(&auto, "auto-sync", false, "Refresh stale context when sync auto is on")
	inject.Flags().StringVar(&format, "format", "markdown", "Output format: "+strings.Join(app.InjectFormats, ", "))
	inject.Flags().StringVar(&dir, "dir", "", "Render for this directory (default: the current one)")
	inject.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			if _, err := app.FormatInjection(format, ""); err != nil {
				return nil, err
			}
			hook := format != "markdown"
			if asJSON, _ := cmd.Flags().GetBool("json"); asJSON && hook {
				return nil, app.Fail("usage", "--format prints its own JSON; leave out --json")
			}
			switch {
			case dir != "":
				cwd = dir
			case hook:
				cwd = hookDirectory(format, cmd.InOrStdin(), cwd)
			}
			var out app.ContextInjection
			var err error
			if auto && os.Getenv("CTXFERRY_AUTO_SYNC") != "off" {
				out, err = a.InjectContextAutoSync(ctx, cwd, func() error { return startDetachedSync(a.DataDir) })
			} else {
				out, err = a.InjectContext(ctx, cwd)
			}
			if err != nil || !hook {
				return out, err
			}
			text, err := app.FormatInjection(format, out.Markdown)
			return hookOutput(text), err
		})(cmd, args)
	}
	var getScope string
	get := &cobra.Command{Use: "get <name>", Short: "Read a document by name (device, project, tag, then global scope)", Args: cobra.ExactArgs(1)}
	get.Flags().StringVar(&getScope, "scope", "", "Read from this scope only")
	get.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			return a.GetContext(ctx, *selector, cwd, args[0], getScope)
		})(cmd, args)
	}
	var searchCursor string
	search := &cobra.Command{Use: "search <query>", Short: "Keyword search over visible documents", Args: cobra.ExactArgs(1)}
	search.Flags().StringVar(&searchCursor, "cursor", "", "Continue the results after this cursor")
	search.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			return a.SearchContext(ctx, *selector, cwd, args[0], searchCursor)
		})(cmd, args)
	}
	for _, cmd := range []*cobra.Command{show, get, search} {
		var wait bool
		cmd.Flags().BoolVar(&wait, "sync", false, "Wait for a successful sync before querying")
		original := cmd.RunE
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			if wait {
				if err := invoke(func(a app.App) (any, error) { return a.Sync(ctx) })(cmd, args); err != nil {
					return err
				}
			}
			return original(cmd, args)
		}
	}
	var deleteScope, deleteRevision string
	remove := &cobra.Command{Use: "delete <name>", Short: "Delete a document by name", Args: cobra.ExactArgs(1)}
	remove.Flags().StringVar(&deleteScope, "scope", "", "Scope of the document (default: as context get resolves it)")
	remove.Flags().StringVar(&deleteRevision, "if-revision", "", "Delete only at this current revision")
	remove.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			return a.DeleteContext(ctx, *selector, cwd, args[0], deleteScope, deleteRevision)
		})(cmd, args)
	}
	var restoreRevision, commit string
	restore := &cobra.Command{Use: "restore <document-uuid>", Short: "Restore a synchronized deletion from history", Args: cobra.ExactArgs(1)}
	restore.Flags().StringVar(&restoreRevision, "if-revision", "", "Required current revision")
	restore.Flags().StringVar(&commit, "from-commit", "", "Required ancestor commit SHA")
	restore.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) {
			if commit == "" {
				return nil, app.Fail("usage", "restore requires --from-commit")
			}
			return a.RestoreContext(ctx, args[0], restoreRevision, commit)
		})(cmd, args)
	}
	var in app.ContextImport
	var importScope string
	imp := &cobra.Command{Use: "import <file>", Short: "Import a Markdown note as a document after a credential scan", Args: cobra.ExactArgs(1)}
	imp.Flags().BoolVar(&in.ScanOnly, "scan", false, "Only report credential-like findings")
	imp.Flags().StringVar(&in.Name, "name", "", "Document name (default: from the file name)")
	imp.Flags().StringVar(&importScope, "scope", "", "project (default), tag:<name>, global or device (local-only)")
	imp.Flags().StringVar(&in.Title, "title", "", "Agent-visible title")
	imp.Flags().StringArrayVar(&in.AcceptFields, "accept-field", nil, "Import although this credential-like field is present (repeatable)")
	imp.RunE = func(cmd *cobra.Command, args []string) error {
		return withCWD(invoke, func(a app.App, cwd string) (any, error) {
			sc, err := app.ParseContextScope(importScope)
			if err != nil {
				return nil, err
			}
			in.Scope = sc
			return a.ImportContext(ctx, *selector, cwd, args[0], in)
		})(cmd, args)
	}
	group.AddCommand(put, show, inject, get, search, remove, restore, imp)
	return group
}

// Budget the actual envelope/text representation, never serialized fragments.
func budgetContext(result any, asJSON bool) (any, error) {
	r, ok := result.(app.ContextResult)
	if !ok || r.Document != nil {
		return result, nil
	}
	return app.FitContextPage(r, app.ContextShowBudget, func(r app.ContextResult) (int, error) {
		if asJSON {
			b, err := json.Marshal(envelope{1, true, r, nil})
			return len(b) + 1, err
		}
		var buf bytes.Buffer
		err := render(&buf, r)
		return buf.Len(), err
	})
}
