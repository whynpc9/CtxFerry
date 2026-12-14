package main

import (
	"context"
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/platform"
)

type desktop struct {
	core          app.App
	window        *mygo.Window
	update        func(func())
	ctx           context.Context
	route         desktopRoute
	origins       []desktopRoute
	setup         setupState
	loading       bool
	reload        bool
	compact       bool
	data          app.DesktopSnapshot
	err           error
	copiedCommand string
	// scrolls keeps where each page, by its key, is scrolled.
	scrolls map[string]*ui.ScrollState

	overviewState    overviewState
	project          projectPage
	syncState        syncPageState
	conflict         *conflictPage
	resolvedRevision string
	workProjects     workProjects
	skills           skillsState
	artifacts        artifactsState
	runs             runsState
	uploads          uploadsState
	storePage        storeState
	retention        retentionState
	device           devicePage
	evidence         deviceEvidence

	managementGeneration uint64
	projects             desktopProjects
	secrets              secretsView
	fleet                fleetView
}

func main() {
	registerFonts()
	dir, err := platform.DataDir("", false)
	if err != nil {
		log.Fatal(err)
	}
	mygo.App.SetName("CtxFerry")
	mygo.App.WhenReady(func() {
		ctx, cancel := context.WithCancel(context.Background())
		// Shims refreshed from the desktop must run the ctxferry CLI, never
		// the desktop itself.
		core := app.App{DataDir: dir, Providers: platform.ProviderServices(), ShimTarget: cliShimTarget()}
		d := &desktop{core: core, ctx: ctx, route: desktopRoute{Page: pageOverview}}
		options := mygo.WindowOptions{Title: "CtxFerry", Width: 1280, Height: 800, MinWidth: 1024, MinHeight: 680, Content: ui.View(d.view)}
		applyDesktopSmokeWindowOptions(&options)
		if _, isolated := os.LookupEnv("CTXFERRY_DATA_DIR"); !isolated {
			options.StateKey = "workspace"
		}
		d.window = mygo.NewWindow(options)
		d.window.OnClosed(cancel)
		d.refresh()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// Work leaves the render thread. Each call site owns its in-flight state and
// decides whether the result still belongs to the current view.
func runDesktop[T any](d *desktop, work func(context.Context) (T, error), apply func(T, error)) {
	update := d.update
	if update == nil {
		update = d.window.Update
	}
	go func() {
		result, err := work(d.ctx)
		if d.ctx.Err() == nil {
			update(func() {
				if d.ctx.Err() == nil {
					apply(result, err)
					invalidate()
				}
			})
		}
	}()
}

// background reports whether work can leave the render thread: a window,
// or a test's update hook, applies its result.
func (d *desktop) background() bool { return d.window != nil || d.update != nil }

func (d *desktop) refresh() {
	if d.loading {
		d.reload = true
		return
	}
	d.loading = true
	read := runDesktop[app.DesktopSnapshot]
	if !d.background() {
		// Without a window (tests) the read runs in place.
		read = func(d *desktop, work func(context.Context) (app.DesktopSnapshot, error), apply func(app.DesktopSnapshot, error)) {
			apply(work(context.Background()))
			invalidate()
		}
	}
	read(d, d.core.ReadDesktopSnapshot, func(snapshot app.DesktopSnapshot, err error) {
		if err == nil {
			if snapshot.Workspace.ID != d.data.Workspace.ID || snapshot.Device.ID != d.data.Device.ID {
				d.overviewState = overviewState{}
				d.syncState = syncPageState{}
				d.conflict, d.resolvedRevision = nil, ""
				if d.route.Page == pageConflict {
					d.route.Page = pageOverview
				}
				d.workProjects, d.skills, d.artifacts = workProjects{}, skillsState{}, artifactsState{}
				d.runs, d.uploads, d.storePage, d.retention = runsState{}, uploadsState{}, storeState{}, retentionState{}
				d.device, d.evidence = devicePage{}, deviceEvidence{}
				d.origins = nil
				d.route = desktopRoute{Page: d.route.Page}
				d.managementGeneration++
				d.projects = desktopProjects{}
				d.secrets = secretsView{}
				d.fleet = fleetView{}
			}
			d.data = snapshot
		}
		d.err, d.loading = err, false
		if err == nil {
			d.loadEvidence()
			d.enterWorkPage(true)
		}
		if d.reload {
			d.reload = false
			d.refresh()
		}
	})
}
