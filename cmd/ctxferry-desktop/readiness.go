package main

import (
	"regexp"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type setupState struct {
	join          bool
	createConfirm bool
	creating      bool
	remote        string
	subscriptions string
	checkout      string
	err           string
}

func shellArgument(value string) string {
	if runtime.GOOS == "windows" {
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// joinArgs subscribes to the listed Projects, or to all of them when none is listed.
func joinArgs(remote, subscriptions string) []string {
	args := []string{"join", remote}
	for _, subscription := range strings.FieldsFunc(subscriptions, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		args = append(args, "--subscribe", subscription)
	}
	if len(args) == 2 {
		args = append(args, "--all-projects")
	}
	return args
}

// Leave simple CLI words and long options legible in terminal handoffs.
// Paths, substitutions, empty arguments and shell punctuation stay quoted.
var plainCLIWord = regexp.MustCompile(`^(--)?[a-z][a-z-]*$`)

func desktopCommand(dataRoot string, args ...string) string {
	parts := []string{"ctxferry"}
	parts = append(parts, args...)
	parts = append(parts, "--data-dir", dataRoot)
	for i := 1; i < len(parts); i++ {
		if !plainCLIWord.MatchString(parts[i]) {
			parts[i] = shellArgument(parts[i])
		}
	}
	return strings.Join(parts, " ")
}

func (d *desktop) commandBlock(command string, primary bool) ui.Element {
	return d.labeledCommand("Run in a terminal", command, primary)
}

func (d *desktop) labeledCommand(label, command string, primary bool) ui.Element {
	return ui.Column().Style(s.Gap(sp2)).Children(func() {
		ui.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			ico(icTerminal, 13, tk.Muted)
			muted(label).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0))
			d.copyCommandButton(command, primary)
		})
		commandText(command)
	})
}

func (d *desktop) copyCommandButton(command string, primary bool) {
	label := "Copy command"
	if d.copiedCommand == command {
		label = "Copied"
	}
	iconButton(icCopy, label, primary).Label("Copy command: " + command).Tooltip("Copies the full command, including --data-dir").OnClick(act(func() {
		mygo.Clipboard.WriteText(command)
		d.copiedCommand = command
	}))
}

func commandText(command string) {
	ui.Row().Style(s.Background(s.Hex("#11161C")), s.Radius(radiusControl), s.Padding(sp2+2, sp3), s.Gap(sp3), s.Align(s.Start)).Children(func() {
		ui.Text("$").Style(s.Font(fontMono), s.FontSize(fsMono), s.TextColor(s.Hex("#94A0AE")), s.NoShrink(true))
		ui.Text(command).Style(s.Font(fontMono), s.FontSize(fsMono), s.TextColor(s.Hex("#E6EDF3")), s.LineHeight(1.5), s.Grow(1)).Selectable()
	})
}

func (d *desktop) afterRun(text string) ui.Element {
	return ui.Row().Style(s.Gap(sp2), s.Padding(sp2, 0, 0, 0), s.BorderColor(tk.Border), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		muted(text).Style(s.Grow(1), s.Shrink(1))
		quietButton(icSync, "Refresh").OnClick(act(d.refresh))
	})
}

func (d *desktop) readinessView() {
	if d.loading && d.err == nil {
		pageHeader("Opening this Workspace", "Reading the local catalog and its device evidence.", nil)
		card().Children(func() {
			cardHeader(icDatabase, "Data root", d.core.DataDir, nil)
		})
		return
	}
	heading, subtitle := readinessError(d.err)
	pageHeader(heading, subtitle, nil)
	card().Children(func() {
		cardHeader(icDatabase, "Data root", "Every action on this screen uses this exact location.", nil)
		mono(d.core.DataDir).Style(s.Width(s.Fill)).Selectable()
		ui.Divider()
		muted("Wrong location? Restart CtxFerry with CTXFERRY_DATA_DIR set to another data root. Every copied command carries the same explicit --data-dir.")
	})
	state := app.ClassifyCatalog(d.err)
	switch state {
	case app.CatalogUninitialized:
		d.setupView()
	case app.CatalogMigrationRequired:
		d.recoveryCommand("Migrate with the matching CLI", "Open the catalog once with the matching CtxFerry CLI. The migration preserves the data root.", desktopCommand(d.core.DataDir, "project", "list"))
	case app.CatalogUnsupportedSchema:
		banner(toneUnknown, "Update required", "No write action is available for a newer schema.", nil)
	default:
		d.recoveryCommand("Diagnose this data root", "The desktop does not expose raw database diagnostics. Use the CLI report to identify the failed catalog check.", desktopCommand(d.core.DataDir, "doctor", "--json"))
	}
	if state != app.CatalogReady && state != app.CatalogUninitialized {
		ui.Row().Style(s.Justify(s.End)).Children(func() {
			iconButton(icSync, "Refresh", false).OnClick(act(d.refresh))
		})
	}
}

func (d *desktop) setupView() {
	ui.Box().Style(s.Columns(s.Tracks(s.Fr(1), s.Fr(1))), s.GapX(sp4), s.Align(s.Start)).Children(func() {
		card().Children(func() {
			cardHeader(icDatabase, "Create a Workspace", "Start locally; configure private publication later.", nil)
			body("Initialize the catalog on this device.")
			body("Bind a directory to create the first Project.")
			body("Nothing is written until you confirm.")
			if !d.setup.createConfirm {
				ui.PrimaryButton("Create Workspace").OnClick(act(func() {
					d.setup.join = false
					d.setup.createConfirm = true
				}))
			}
		})
		card().Children(func() {
			cardHeader(icDownload, "Join a Workspace", "Read an existing private repository onto this device.", nil)
			body("Subscribe to Projects by slug or ID.")
			body("Bind directories after Refresh resolves their Project IDs.")
			ui.Divider()
			muted("Requires Git access to the private repository · not checked yet")
			ui.Button("Join a Workspace…").OnClick(act(func() {
				d.setup.join = true
				d.setup.createConfirm = false
			}))
		})
	})
	if d.setup.err != "" {
		banner(toneBlocked, "Setup did not complete", d.setup.err, nil)
	}
	if d.setup.createConfirm && !d.setup.join {
		previewPanel("Create a local Workspace", "Target data root: "+d.core.DataDir, []effect{
			{toneAccent, "Local catalog", "Creates a new Workspace and this device's identity; no remote is configured."},
			{toneNeutral, "Publication", "Nothing is uploaded. Projects and Sync remain available locally."},
		}, nil, func() {
			ui.Row().Style(s.Gap(sp2), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").Disabled(d.setup.creating).OnClick(act(func() { d.setup.createConfirm = false }))
				ui.PrimaryButton("Create Workspace here").Disabled(d.setup.creating).OnClick(act(d.createWorkspace))
			})
		})
	}
	if d.setup.join {
		d.joinView()
	}
}

func (d *desktop) createWorkspace() {
	if d.setup.creating {
		return
	}
	d.setup.creating, d.setup.err = true, ""
	runDesktop(d, d.core.Init, func(_ app.InitResult, err error) {
		d.setup.creating = false
		if err != nil {
			d.setup.err = "The Workspace was not created. Check the data root and try again (" + app.Classify(err).Code + ")."
			return
		}
		d.refresh()
	})
}

func (d *desktop) joinView() {
	ui.Box().Style(s.Columns(s.Tracks(s.Fr(1), s.Fr(1))), s.GapX(sp4), s.Align(s.Start)).Children(func() {
		card().Children(func() {
			cardHeader(icLink, "Join details", "Stage 1 of 2 · join and subscribe. Bind after Refresh.", nil)
			ui.Text("Private repository").Style(s.FontSize(fsMeta), s.TextColor(tk.Muted))
			textInput(&d.setup.remote, "readiness.d.setup.remote").Placeholder("git@github.com:OWNER/REPO.git").Style(s.Width(s.Fill)).Label("Private repository")
			ui.Text("Subscribe to (comma-separated slugs or IDs)").Style(s.FontSize(fsMeta), s.TextColor(tk.Muted))
			textInput(&d.setup.subscriptions, "readiness.d.setup.subscriptions").Placeholder("atlas-api, billing-worker").Style(s.Width(s.Fill)).Label("Project subscriptions")
			ui.Text("Checkout directory (optional, for stage 2)").Style(s.FontSize(fsMeta), s.TextColor(tk.Muted))
			textInput(&d.setup.checkout, "readiness.d.setup.checkout").Placeholder("/absolute/path/to/checkout").Style(s.Width(s.Fill)).Label("Checkout directory")
			muted("Copying changes nothing. Join runs only in your terminal.")
		})
		card().Children(func() {
			cardHeader(icTerminal, "Join in two stages", "Review the exact command before opening a terminal.", nil)
			live(func() {
				remote := strings.TrimSpace(d.setup.remote)
				if remote == "" {
					banner(toneUnknown, "Repository required", "Enter the private Git remote to generate the join command.", nil)
					return
				}
				d.commandBlock(desktopCommand(d.core.DataDir, joinArgs(remote, d.setup.subscriptions)...), true)
				d.afterRun("After it finishes, Refresh reads the joined catalog and resolves each Project ID. Bind a Checkout from Projects.")
			})
		})
	})
}

func (d *desktop) recoveryCommand(heading, description, command string) {
	card().Children(func() {
		cardHeader(icTerminal, heading, description, nil)
		d.commandBlock(command, true)
		d.afterRun("After it finishes, Refresh rereads this same data root.")
	})
}
