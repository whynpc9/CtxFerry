package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
)

func TestDeviceSectionBounds(t *testing.T) {
	for _, size := range []int{1024, 1099, 1100, 1160, 1200, 1280} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			d := setupDesktop(oneBinding, instructionsDelivery())
			d.route = desktopRoute{Page: pageDevice, Section: deviceApprovals}
			w := newTester(t, d.view, float32(size), 680)
			for _, name := range deviceSections {
				tab, ok := w.AccessNamed(name)
				if !ok || tab.Bounds.X+tab.Bounds.W > float32(size)-16 || tab.Bounds.H < 1 {
					t.Errorf("%s tab at width %d: found=%v, bounds=%+v", name, size, ok, tab.Bounds)
				}
			}
			assertCleanReactivity(t, w)
		})
	}
}

func TestAutoSyncAndServiceAreIndependent(t *testing.T) {
	d := setupDesktop(oneBinding, instructionsDelivery())
	d.route = desktopRoute{Page: pageSync}
	d.data.Sync = app.SyncResult{Config: &app.SyncConfig{Remote: "https://github.com/example/demo.git", Branch: "ctxferry-v1"}, Auto: "off", State: "synced", Head: "confirmed-head", LastSuccessAt: "2026-11-01T00:00:00Z"}
	d.data.BackgroundSync.Status = "running"
	w := newTester(t, d.view, 1280, 900)
	on := "Copy command: " + desktopCommand("/data", "sync", "auto", "on")
	off := "Copy command: " + desktopCommand("/data", "sync", "auto", "off")
	status := "Copy command: " + desktopCommand("/data", "sync", "status")
	service := "Copy command: " + desktopCommand("/data", "sync", "uninstall-service")
	requireLabels(t, w, "Off", on, service, "running", timeLabel(d.data.Sync.LastSuccessAt))
	forbidLabels(t, w, off)
	d.data.Sync.Auto, d.data.BackgroundSync.Status = "on", "foreground-only"
	redraw(w)
	requireLabels(t, w, "On", off, "not installed")
	forbidLabels(t, w, on, service)
	d.data.Sync.Paused = true
	redraw(w)
	requireLabels(t, w, "On · paused", status, off)
	forbidLabels(t, w, on)
	d.data.Sync.Auto = "off"
	redraw(w)
	requireLabels(t, w, status)
	forbidLabels(t, w, on, off)
	d.data.Sync.Paused, d.data.Sync.Auto = false, "on"
	d.err = errors.New("private error")
	redraw(w)
	forbidLabels(t, w, on, off, service, "private error")
	d.err, d.data.PublicationPending = nil, true
	redraw(w)
	requireLabels(t, w, "On · check push")
	forbidLabels(t, w, on, off, service)
	d.data.PublicationPending, d.data.Sync.Head = false, ""
	redraw(w)
	requireLabels(t, w, "Awaiting publication")
	forbidLabels(t, w, on, off, service)
	d.data.Sync.Config = nil
	redraw(w)
	requireLabels(t, w, "No private repository configured")
	forbidLabels(t, w, on, off, service)
	assertCleanReactivity(t, w)
}

func TestClassifiedProviderRetryDoesNotImplyMissingEntry(t *testing.T) {
	readable := false
	details := map[string]any{"cause": "connection-reset", "attempts": 3, "retryable": true}
	status := &app.SecretStatus{EntryRetrievable: &readable, Error: &app.Error{Code: "secret-unavailable", Details: details}}
	for cause, want := range map[string]string{
		"connection-reset": "Connection reset", "connect-refused": "Connection refused",
		"http-503": "Provider error 503", "private.invalid/token": "Network request failed",
	} {
		details["cause"] = cause
		hint := providerRetryHint(status)
		if entryLabel(status) != "Unknown" || !strings.HasPrefix(hint, want+" · 3 attempts.") || strings.Contains(hint, "private") {
			t.Errorf("cause=%s: %q / %q", cause, entryLabel(status), hint)
		}
	}
	details["retryable"] = false
	if entryLabel(status) != "Not readable" || providerRetryHint(status) != "" {
		t.Fatal("a non-retryable error was reported as a temporary transport failure")
	}
}

func TestDesktopCommandQuotesShellData(t *testing.T) {
	const root = "/tmp/it's a $workspace"
	for _, value := range []string{"", "one two", "'; echo bad", "$(echo bad)", "a|b", "x\ny", "`command`", "<name>"} {
		cmd := desktopCommand(root, "hook", "install", value, "--dry-run")
		if cmd != "ctxferry hook install "+shellArgument(value)+" --dry-run --data-dir "+shellArgument(root) {
			t.Errorf("unsafe or ambiguous handoff %q", cmd)
		}
	}
}

func TestDeliveryUpdatesTargetOnlyStaleAndManualHooks(t *testing.T) {
	del := instructionsDelivery()
	del.Harnesses[1].Hook = &app.DeliveryEntry{Path: "/home/u/.codex/hooks.json", State: "stale"}
	del.Harnesses[2].Hook.State = "present"
	del.Harnesses[2].Instructions.State = "stale"
	del.Harnesses = append(del.Harnesses, app.HarnessDelivery{Name: "cursor", Label: "Cursor", Detected: true,
		Hook: &app.DeliveryEntry{Path: "/home/u/.cursor/hooks.json", State: "missing"}})
	d := setupDesktop(oneBinding, del)
	d.route = desktopRoute{Page: pageDevice, Section: deviceDelivery}
	add, _ := deviceDeliveryPlan(del)
	cmds, _ := d.deliveryCommands(add)
	want := []string{
		desktopCommand("/data", "hook", "install", "codex", "--dry-run"),
		desktopCommand("/data", "hook", "install", "codex"),
		desktopCommand("/data", "skill", "bootstrap", "install", "--instructions", "--agent", "pi", "--dry-run"),
		desktopCommand("/data", "skill", "bootstrap", "install", "--instructions", "--agent", "pi"),
		desktopCommand("/data", "hook", "install", "cursor", "--dry-run"),
		desktopCommand("/data", "hook", "install", "cursor"),
	}
	if !slices.Equal(cmds, want) {
		t.Fatalf("delivery plan %q, want %q", cmds, want)
	}
	w := newTester(t, d.view, 1024, 900)
	requireLabels(t, w, "Preview the Codex hook update", "Install the Cursor hook", "Sync settings")
	clickDesktopControl(t, w, "Set up a watcher or agent dialog")
	requireLabels(t, w, "Extension installed", "Claude Code · once, 15 min or 1 hour", "Codex · once")
	forbidLabels(t, w, "Copy command: "+desktopCommand("/data", "hook", "install", "pi"))
	clickDesktopControl(t, w, "Back to This device · Agent delivery")
	clickDesktopControl(t, w, "Sync settings")
	if d.route.Page != pageSync || d.syncState.tab != syncRepositoryTab || d.backLabel() != "This device · Agent delivery" {
		t.Fatalf("sync route: %+v, %s", d.route, d.backLabel())
	}
	assertCleanReactivity(t, w)
}
