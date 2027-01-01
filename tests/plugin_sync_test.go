package tests

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/store"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

// syncedPair returns two devices of one published workspace, and its remote.
func syncedPair(t *testing.T) (a, b *testcli.Harness, remote string) {
	t.Helper()
	var metadata atomic.Value
	metadata.Store(privateMetadata)
	a, remote = syncHarness(t, &metadata)
	enableSync(t, a)
	a.Run(t, "sync", "init", "--preview", previewSync(t, a), "--json").Success(t)
	b = joinDevice(t, a, true)
	syncAll(t, b, a)
	return a, b, remote
}

func syncAll(t *testing.T, devices ...*testcli.Harness) {
	t.Helper()
	for _, h := range devices {
		h.Run(t, "sync", "--json").Success(t)
	}
}

func sharePlugin(t *testing.T, h *testcli.Harness, name string) app.PluginShare {
	t.Helper()
	plan := pluginData[app.PluginShare](t, h.Run(t, "plugin", "share", name, "--json"))
	if plan.Status != "preview" || plan.Confirm == "" {
		t.Fatalf("%+v", plan)
	}
	return pluginData[app.PluginShare](t, h.Run(t, "plugin", "share", name, "--confirm", plan.Confirm, "--json"))
}

func plugins(t *testing.T, h *testcli.Harness) map[string]app.PluginView {
	t.Helper()
	out := map[string]app.PluginView{}
	for _, v := range pluginData[app.PluginList](t, h.Run(t, "plugin", "list", "--json")).Plugins {
		out[v.Name] = v
	}
	return out
}

// settled fails unless the device has nothing to publish and nothing held.
func settled(t *testing.T, devices ...*testcli.Harness) {
	t.Helper()
	for _, h := range devices {
		status := h.Run(t, "sync", "status", "--json").Success(t)
		if string(status.Data["state"]) != `"synced"` || len(status.Data["conflicts"])+len(status.Data["blocked"]) != 0 {
			t.Fatalf("not settled: %s %s %s", status.Data["state"], status.Data["conflicts"], status.Data["blocked"])
		}
	}
}

func TestSharedPluginReachesAnotherDevice(t *testing.T) {
	a, b, remote := syncedPair(t)
	before := injected(t, b)
	dir := filepath.Join(t.TempDir(), "demo")
	writePlugin(t, dir, "demo", "ALWAYS-V1")
	addPlugin(t, a, dir)
	a.Run(t, "plugin", "set", "demo", "host=box-of-a", "--json").Success(t)
	a.Run(t, "plugin", "enable", "demo", "--json").Success(t)

	// An unshared plugin stays out of the remote, and needs no new client.
	syncAll(t, a, b)
	if tree := publishedText(t, a, remote); strings.Contains(tree, "ALWAYS-V1") || strings.Contains(tree, `"kind":"plugin"`) {
		t.Fatal("published an unshared plugin")
	}

	// The first share cuts off older clients, so an agent cannot confirm it.
	plan := pluginData[app.PluginShare](t, a.Run(t, "plugin", "share", "demo", "--json"))
	if !plan.First || !plan.Syncing || plan.Plugin.Source != "" || !slices.Equal(plan.Enabled, []string{"everywhere"}) {
		t.Fatalf("%+v", plan)
	}
	env := a.ExtraEnv
	a.ExtraEnv = append(slices.Clone(env), "CLAUDECODE=1")
	failure(t, a.Run(t, "plugin", "share", "demo", "--confirm", plan.Confirm, "--json"), "human-required")
	a.ExtraEnv = env
	failure(t, a.Run(t, "plugin", "share", "demo", "--confirm", "other", "--json"), "plugin-changed")
	if got := sharePlugin(t, a, "demo"); got.Status != "shared" {
		t.Fatalf("%+v", got)
	}
	syncAll(t, a)
	tree := publishedText(t, a, remote)
	if !strings.Contains(tree, "ALWAYS-V1") || strings.Contains(tree, dir) || strings.Contains(tree, filepath.ToSlash(dir)) || strings.Contains(tree, "box-of-a") {
		t.Fatal("the published plugin is incomplete, or includes the local path or a setting")
	}

	// The other device injects it with its own settings.
	syncAll(t, b)
	got := injected(t, b)
	if !strings.Contains(got, "ALWAYS-V1") || strings.Contains(got, "Connect to") {
		t.Fatal(got)
	}
	if v := plugins(t, b)["demo"]; !v.Shared || !v.Active || v.Source != "" {
		t.Fatalf("%+v", v)
	}
	if guide := pluginData[app.PluginGuideText](t, b.Run(t, "plugin", "read", "demo/howto", "--json")); !strings.Contains(guide.Body, "GUIDE-BODY") {
		t.Fatal(guide)
	}
	failure(t, b.Run(t, "plugin", "update", "demo", "--json"), "plugin-source-unknown")
	b.Run(t, "plugin", "set", "demo", "host=box-of-b", "--json").Success(t)
	if !strings.Contains(injected(t, b), "Connect to box-of-b.") || !strings.Contains(injected(t, a), "Connect to box-of-a.") {
		t.Fatal("settings are not kept per device")
	}

	// Mute stays here; an update, a scope change and removal go everywhere.
	a.Run(t, "plugin", "mute", "demo", "--json").Success(t)
	writePlugin(t, dir, "demo", "ALWAYS-V2")
	update := pluginData[app.PluginPlan](t, a.Run(t, "plugin", "update", "demo", "--json"))
	a.Run(t, "plugin", "update", "demo", "--confirm", update.Confirm, "--json").Success(t)
	syncAll(t, a, b, a)
	if got := injected(t, b); !strings.Contains(got, "ALWAYS-V2") || strings.Contains(got, "ALWAYS-V1") || !strings.Contains(got, "box-of-b") {
		t.Fatal(got)
	}
	if v := plugins(t, a)["demo"]; v.Active || !v.Muted || v.Source == "" {
		t.Fatalf("%+v", v)
	}
	b.Run(t, "plugin", "disable", "demo", "--json").Success(t)
	b.Run(t, "plugin", "enable", "demo", "--tag", "web", "--json").Success(t)
	syncAll(t, b, a)
	if v := plugins(t, a)["demo"]; !slices.Equal(v.Enabled, []string{"tag:web"}) {
		t.Fatalf("%+v", v)
	}
	if removed := pluginData[app.PluginRemoval](t, b.Run(t, "plugin", "remove", "demo", "--json")); !removed.Shared {
		t.Fatalf("%+v", removed)
	}
	syncAll(t, b, a)
	if len(plugins(t, a))+len(plugins(t, b)) != 0 || injected(t, b) != before {
		t.Fatal("the plugin survived its removal")
	}
	settled(t, a, b)
	if strings.Contains(publishedText(t, a, remote), "ALWAYS-V2") {
		t.Fatal("the current tree keeps the text of a removed plugin")
	}

	// A plugin of the same name added later is the device's own, until shared.
	addPlugin(t, a, dir)
	syncAll(t, a, b, a)
	if v, ok := plugins(t, a)["demo"]; !ok || v.Shared || len(plugins(t, b)) != 0 {
		t.Fatalf("%+v", v)
	}
	if plan := pluginData[app.PluginShare](t, a.Run(t, "plugin", "share", "demo", "--json")); plan.First {
		t.Fatal("the workspace already had a shared plugin")
	}
	sharePlugin(t, a, "demo")
	syncAll(t, a, b)
	if v := plugins(t, b)["demo"]; !v.Shared || len(v.Enabled) != 0 {
		t.Fatalf("%+v", v)
	}
	settled(t, a, b)
}

// One device removes an enabled plugin while the other updates it and enables
// it somewhere new. Either side can be chosen.
func TestSharedPluginRemovalConflict(t *testing.T) {
	a, b, _ := syncedPair(t)
	dir := filepath.Join(t.TempDir(), "demo")
	resolveLocal := func(h *testcli.Harness) {
		t.Helper()
		var conflicts []app.ConflictInfo
		status := h.Run(t, "sync", "status", "--json").Success(t)
		if err := json.Unmarshal(status.Data["conflicts"], &conflicts); err != nil || len(conflicts) != 1 {
			t.Fatalf("%s %v", status.Data["conflicts"], err)
		}
		h.Run(t, "sync", "resolve", conflicts[0].ID, "--if-conflict", conflicts[0].ConflictID, "--take", "local", "--json").Success(t)
	}
	for _, removal := range []bool{true, false} {
		writePlugin(t, dir, "demo", "BEFORE")
		addPlugin(t, a, dir)
		a.Run(t, "plugin", "enable", "demo", "--tag", "go", "--json").Success(t)
		a.Run(t, "plugin", "enable", "demo", "--tag", "web", "--json").Success(t)
		sharePlugin(t, a, "demo")
		syncAll(t, a, b)

		b.Run(t, "plugin", "remove", "demo", "--json").Success(t)
		writePlugin(t, dir, "demo", "AFTER")
		plan := pluginData[app.PluginPlan](t, a.Run(t, "plugin", "update", "demo", "--json"))
		a.Run(t, "plugin", "update", "demo", "--confirm", plan.Confirm, "--json").Success(t)
		a.Run(t, "plugin", "enable", "demo", "--tag", "new", "--json").Success(t)
		if removal {
			syncAll(t, a, b)
			resolveLocal(b)
			syncAll(t, b, a)
			if len(plugins(t, a))+len(plugins(t, b)) != 0 {
				t.Fatal("the chosen removal did not apply")
			}
		} else {
			syncAll(t, b, a)
			resolveLocal(a)
			syncAll(t, a, b)
			for _, h := range []*testcli.Harness{a, b} {
				v := pluginData[app.PluginDetail](t, h.Run(t, "plugin", "show", "demo", "--json"))
				if !strings.Contains(v.Text, "AFTER") || !slices.Equal(v.Enabled, []string{"tag:new"}) {
					t.Fatalf("%+v", v)
				}
			}
		}
		settled(t, a, b)
	}
}

// Schema v21 stored another digest for a manifest with "settings": {}. Such a
// plugin can still be shared.
func TestSharePluginAddedByV21(t *testing.T) {
	a, b, _ := syncedPair(t)
	dir := filepath.Join(t.TempDir(), "demo")
	writePlugin(t, dir, "demo", "ALWAYS-TEXT")
	writeSkillFixture(t, filepath.Join(dir, "plugin.json"), manifest(`{"settings":{},"context":[{"file":"context/all.md"}]}`), 0600)
	git(t, a, "init", dir)
	git(t, a, "-C", dir, "add", ".")
	git(t, a, "-C", dir, "commit", "-m", "v1")
	commit := git(t, a, "-C", dir, "rev-parse", "HEAD")
	addPlugin(t, a, dir, "--ref", commit)
	db, err := store.Open(t.Context(), a.DataDir, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE plugins SET package=json_set(package,'$.digest',?)", strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	a.Run(t, "plugin", "enable", "demo", "--json").Success(t)
	sharePlugin(t, a, "demo")
	syncAll(t, a, b)
	settled(t, a, b)
	if v := plugins(t, a)["demo"]; v.Commit != commit || v.Ref != commit || v.Source == "" {
		t.Fatalf("sharing lost the pinned source: %+v", v)
	}
	if !strings.Contains(injected(t, b), "ALWAYS-TEXT") {
		t.Fatal("the plugin did not arrive")
	}
}

// publishedText is every file of the published snapshot.
func publishedText(t *testing.T, h *testcli.Harness, remote string) string {
	t.Helper()
	var out strings.Builder
	for path := range strings.SplitSeq(git(t, h, "--git-dir", remote, "ls-tree", "-r", "--name-only", "ctxferry-v1"), "\n") {
		out.WriteString(git(t, h, "--git-dir", remote, "show", "ctxferry-v1:"+path) + "\n")
	}
	return out.String()
}

// Devices that set up the same plugin by hand converge when it is shared.
func TestSharedPluginMeetsLocalCopies(t *testing.T) {
	a, b, _ := syncedPair(t)
	for i, h := range []*testcli.Harness{a, b} {
		dir := filepath.Join(t.TempDir(), "demo")
		writePlugin(t, dir, "demo", "SAME-TEXT")
		addPlugin(t, h, dir)
		h.Run(t, "plugin", "set", "demo", "host=box-"+string(rune('a'+i)), "--json").Success(t)
	}
	a.Run(t, "plugin", "enable", "demo", "--json").Success(t)
	b.Run(t, "plugin", "enable", "demo", "--json").Success(t)
	b.Run(t, "plugin", "enable", "demo", "--tag", "web", "--json").Success(t)

	// Both share before either syncs: equal records merge, scopes add up.
	sharePlugin(t, a, "demo")
	sharePlugin(t, b, "demo")
	syncAll(t, a, b, a)
	settled(t, a, b)
	for _, h := range []*testcli.Harness{a, b} {
		if v := plugins(t, h)["demo"]; !v.Shared || v.Source == "" || !slices.Equal(v.Enabled, []string{"everywhere", "tag:web"}) {
			t.Fatalf("%+v", v)
		}
	}
	if !strings.Contains(injected(t, a), "box-a") || !strings.Contains(injected(t, b), "box-b") {
		t.Fatal("a device lost its setting")
	}

	// A copy that was never shared gives way to the shared plugin.
	c := joinDevice(t, a, true)
	a.Run(t, "plugin", "remove", "demo", "--json").Success(t)
	syncAll(t, a, c, b)
	dir := filepath.Join(t.TempDir(), "demo")
	writePlugin(t, dir, "demo", "LOCAL-TEXT")
	addPlugin(t, c, dir)
	c.Run(t, "plugin", "enable", "demo", "--json").Success(t)
	c.Run(t, "plugin", "mute", "demo", "--json").Success(t)
	writePlugin(t, dir, "demo", "SHARED-TEXT")
	addPlugin(t, a, dir)
	a.Run(t, "plugin", "enable", "demo", "--tag", "web", "--json").Success(t)
	sharePlugin(t, a, "demo")
	syncAll(t, a, c)
	v := pluginData[app.PluginDetail](t, c.Run(t, "plugin", "show", "demo", "--json"))
	if !v.Shared || !v.Muted || !slices.Equal(v.Enabled, []string{"tag:web"}) || !strings.Contains(v.Text, "SHARED-TEXT") {
		t.Fatalf("%+v", v)
	}
	settled(t, c)
}

func TestSharedPluginConcurrentEdits(t *testing.T) {
	a, b, _ := syncedPair(t)
	dir := filepath.Join(t.TempDir(), "demo")
	writePlugin(t, dir, "demo", "BASE")
	addPlugin(t, a, dir)
	sharePlugin(t, a, "demo")
	syncAll(t, a, b)

	// Edits in different scopes, and the same edit twice, do not conflict.
	a.Run(t, "plugin", "enable", "demo", "--tag", "web", "--json").Success(t)
	a.Run(t, "plugin", "enable", "demo", "--tag", "go", "--json").Success(t)
	b.Run(t, "plugin", "enable", "demo", "--tag", "web", "--json").Success(t)
	b.Run(t, "plugin", "enable", "demo", "--tag", "ui", "--json").Success(t)
	syncAll(t, a, b, a)
	settled(t, a, b)
	if v := plugins(t, a)["demo"]; !slices.Equal(v.Enabled, []string{"tag:go", "tag:ui", "tag:web"}) {
		t.Fatalf("%+v", v)
	}
	// An edit taken back leaves nothing to publish.
	b.Run(t, "plugin", "disable", "demo", "--tag", "ui", "--json").Success(t)
	b.Run(t, "plugin", "enable", "demo", "--tag", "ui", "--json").Success(t)
	b.Run(t, "plugin", "enable", "demo", "--tag", "tmp", "--json").Success(t)
	b.Run(t, "plugin", "disable", "demo", "--tag", "tmp", "--json").Success(t)
	settled(t, b)

	// A removal beats enabling the plugin elsewhere, whoever syncs first.
	for _, removerFirst := range []bool{true, false} {
		a.Run(t, "plugin", "remove", "demo", "--json").Success(t)
		b.Run(t, "plugin", "enable", "demo", "--tag", "late", "--json").Success(t)
		if removerFirst {
			syncAll(t, a, b, b, a)
		} else {
			syncAll(t, b, a, a, b)
		}
		settled(t, a, b)
		if len(plugins(t, a))+len(plugins(t, b)) != 0 {
			t.Fatal("the plugin survived its removal")
		}
		addPlugin(t, a, dir)
		sharePlugin(t, a, "demo")
		syncAll(t, a, b)
		if v := plugins(t, b)["demo"]; len(v.Enabled) != 0 {
			t.Fatalf("sharing again brought back old scopes: %+v", v)
		}
	}

	// Two different versions are a conflict a person settles.
	update := func(h *testcli.Harness, text string) {
		t.Helper()
		writePlugin(t, dir, "demo", text)
		plan := pluginData[app.PluginPlan](t, h.Run(t, "plugin", "update", "demo", "--json"))
		h.Run(t, "plugin", "update", "demo", "--confirm", plan.Confirm, "--json").Success(t)
	}
	update(a, "FROM-A")
	syncAll(t, a)
	b.Run(t, "plugin", "remove", "demo", "--json").Success(t)
	b.Run(t, "sync", "--json").Success(t)
	var conflicts []app.ConflictInfo
	status := b.Run(t, "sync", "status", "--json").Success(t)
	if err := json.Unmarshal(status.Data["conflicts"], &conflicts); err != nil || len(conflicts) != 1 {
		t.Fatalf("%s %v", status.Data["conflicts"], err)
	}
	detail := b.Run(t, "sync", "conflicts", conflicts[0].ID, "--json").Success(t)
	if !strings.Contains(string(detail.Data["remote"]), "FROM-A") {
		t.Fatal("the conflict hides the text to choose from")
	}
	b.Run(t, "sync", "resolve", conflicts[0].ID, "--if-conflict", conflicts[0].ConflictID, "--take", "remote", "--json").Success(t)
	syncAll(t, b, a)
	settled(t, a, b)
	if v := pluginData[app.PluginDetail](t, b.Run(t, "plugin", "show", "demo", "--json")); !v.Shared || !strings.Contains(v.Text, "FROM-A") {
		t.Fatalf("%+v", v)
	}
}

func TestSharedPluginInBackup(t *testing.T) {
	a, _, _ := syncedPair(t)
	dir := filepath.Join(t.TempDir(), "demo")
	writePlugin(t, dir, "demo", "SHARED-TEXT")
	addPlugin(t, a, dir)
	a.Run(t, "plugin", "set", "demo", "host=box-a", "--json").Success(t)
	a.Run(t, "plugin", "enable", "demo", "--json").Success(t)
	sharePlugin(t, a, "demo")
	own := filepath.Join(t.TempDir(), "own")
	writePlugin(t, own, "own", "OWN-TEXT")
	addPlugin(t, a, own)
	syncAll(t, a)
	for _, local := range []bool{false, true} {
		backup := filepath.Join(t.TempDir(), "backup")
		args := []string{"workspace", "backup", "--to", backup, "--json"}
		if local {
			args = append(args, "--include-local-only")
		}
		a.Run(t, args...).Success(t)
		c := testcli.New(t, a.Binary)
		c.GitPath, c.ExtraEnv = a.GitPath, a.ExtraEnv
		c.DataDir = filepath.Join(t.TempDir(), "recovered")
		c.Run(t, "workspace", "recover-local", "--from", backup, "--json").Success(t)
		got := plugins(t, c)
		if _, ok := got["own"]; ok != local || !got["demo"].Shared || (got["demo"].Source != "") != local || (got["demo"].Values["host"] != "") != local {
			t.Fatalf("local %t: %+v", local, got)
		}
		if !strings.Contains(injected(t, c), "SHARED-TEXT") {
			t.Fatal("the recovered plugin is not active")
		}
		syncAll(t, c)
	}
}
