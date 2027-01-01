package tests

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

func pluginData[T any](t *testing.T, r testcli.Result) T {
	t.Helper()
	r.Success(t)
	var envelope struct{ Data T }
	if err := json.Unmarshal([]byte(r.Stdout), &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.Data
}

// writePlugin writes a plugin with one fragment for every device, one that
// needs a setting, one for a device tag, a guide and files CtxFerry ignores.
func writePlugin(t *testing.T, dir, name, text string) {
	t.Helper()
	write := func(file, body string) { writeSkillFixture(t, filepath.Join(dir, file), body, 0600) }
	write("plugin.json", `{"$schema":"https://agent-plugins.org/schemas/1.0.0/plugin.schema.json","name":"`+name+`","version":"1.0.0","description":"A test plugin",
		"extensions":{"com.openai":{"hooks":"./hooks/hooks.json"},"io.github.whynpc9.ctxferry":{"settings":{"host":{"description":"A host"}},
		"context":[{"file":"context/all.md"},{"file":"context/host.md","when":{"settings":["host"]}},{"file":"context/tagged.md","when":{"deviceTags":["lab"]}}]}}}`)
	write("context/all.md", text+"\n")
	write("context/host.md", "Connect to {{host}}.\n")
	write("context/tagged.md", "LAB-ONLY\n")
	write("skills/howto/SKILL.md", "---\nname: howto\ndescription: How to do it\n---\nGUIDE-BODY\n")
	write("hooks/hooks.json", "{}")
	write("skills/howto/scripts/run.sh", "exit 1")
}

func addPlugin(t *testing.T, h *testcli.Harness, args ...string) app.PluginPlan {
	t.Helper()
	args = append([]string{"plugin", "add"}, args...)
	plan := pluginData[app.PluginPlan](t, h.Run(t, append(args, "--json")...))
	if plan.Status != "preview" || plan.Confirm == "" {
		t.Fatalf("%+v", plan)
	}
	return pluginData[app.PluginPlan](t, h.Run(t, append(args, "--confirm", plan.Confirm, "--json")...))
}

func injected(t *testing.T, h *testcli.Harness) string {
	t.Helper()
	return pluginData[app.ContextInjection](t, h.Run(t, "context", "inject", "--json")).Markdown
}

func TestPluginReachesAgentsOnlyWhileActive(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	h.Run(t, "project", "bind", "--json").Success(t)
	h.Run(t, "context", "put", "mine", "--overlay", "--body", "USER-RULE", "--json").Success(t)
	before := injected(t, h)
	off := func(why string) {
		t.Helper()
		if got := injected(t, h); got != before {
			t.Fatalf("%s: the context changed:\n%s", why, got)
		}
	}
	source := filepath.Join(t.TempDir(), "demo")
	writePlugin(t, source, "demo", "ALWAYS-TEXT")

	plan := pluginData[app.PluginPlan](t, h.Run(t, "plugin", "add", source, "--json"))
	if got := pluginData[app.PluginList](t, h.Run(t, "plugin", "list", "--json")); len(got.Plugins) != 0 {
		t.Fatal("a preview stored the plugin")
	}
	// The preview shows text that does not apply to this device, too.
	all := ""
	for _, f := range plan.Files {
		all += f.Body
	}
	for _, want := range []string{"ALWAYS-TEXT", "{{host}}", "LAB-ONLY", "GUIDE-BODY"} {
		if !strings.Contains(all, want) {
			t.Errorf("the preview lacks %s", want)
		}
	}
	if got := strings.Join(plan.Unused, " "); got != "hooks/hooks.json skills/howto/scripts/run.sh" {
		t.Errorf("unused: %s", got)
	}
	failure(t, h.Run(t, "plugin", "add", source, "--confirm", strings.Repeat("0", 64), "--json"), "plugin-changed")
	addPlugin(t, h, source)
	failure(t, h.Run(t, "plugin", "add", source, "--json"), "plugin-exists")
	off("added")

	h.Run(t, "plugin", "enable", "demo", "--json").Success(t)
	got := injected(t, h)
	for _, want := range []string{"ALWAYS-TEXT", "ctxferry plugin read demo/howto"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	for _, not := range []string{"Connect to", "LAB-ONLY", "GUIDE-BODY"} {
		if strings.Contains(got, not) {
			t.Errorf("unexpected %s", not)
		}
	}
	if strings.Index(got, "USER-RULE") > strings.Index(got, "ALWAYS-TEXT") || strings.Index(got, "ALWAYS-TEXT") > strings.Index(got, "## CtxFerry") {
		t.Errorf("wrong order: %s", got)
	}
	h.Run(t, "plugin", "set", "demo", "host=box-1", "--json").Success(t)
	h.Run(t, "device", "tag", "add", "lab", "--json").Success(t)
	if got := injected(t, h); !strings.Contains(got, "Connect to box-1.") || !strings.Contains(got, "LAB-ONLY") {
		t.Errorf("conditions that hold: %s", got)
	}
	h.Run(t, "device", "tag", "remove", "lab", "--json").Success(t)

	// Guides work from any directory, like the injection itself.
	checkout := h.Dir
	h.Dir = t.TempDir()
	if r := h.Run(t, "plugin", "read", "demo/howto"); !strings.Contains(r.Stdout, "GUIDE-BODY") {
		t.Errorf("read: %+v", r)
	}
	if !strings.Contains(injected(t, h), "ALWAYS-TEXT") {
		t.Error("nothing outside a Project")
	}
	h.Dir = checkout
	failure(t, h.Run(t, "plugin", "read", "demo/other", "--json"), "guide-not-found")

	h.Run(t, "plugin", "mute", "demo", "--json").Success(t)
	off("muted")
	h.Run(t, "plugin", "unmute", "demo", "--json").Success(t)
	if !strings.Contains(injected(t, h), "ALWAYS-TEXT") {
		t.Error("unmute did not restore it")
	}
	h.Run(t, "plugin", "disable", "demo", "--json").Success(t)
	off("disabled")
	h.Run(t, "plugin", "enable", "demo", "--json").Success(t)
	h.Run(t, "plugin", "remove", "demo", "--json").Success(t)
	off("removed")
	failure(t, h.Run(t, "plugin", "show", "demo", "--json"), "plugin-not-found")
}

func TestPluginScopesOnlyAdd(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	h.Run(t, "project", "bind", "--slug", "one", "--json").Success(t)
	one, two := h.Dir, t.TempDir()
	h.Dir = two
	h.Run(t, "project", "bind", "--slug", "two", "--json").Success(t)
	source := filepath.Join(t.TempDir(), "demo")
	writePlugin(t, source, "demo", "ALWAYS-TEXT")
	addPlugin(t, h, source)
	in := func(dir string) bool {
		t.Helper()
		h.Dir = dir
		return strings.Contains(injected(t, h), "ALWAYS-TEXT")
	}
	h.Run(t, "plugin", "enable", "demo", "--project", "one", "--json").Success(t)
	if !in(one) || in(two) || in(t.TempDir()) {
		t.Fatal("a Project scope reaches the wrong directories")
	}
	h.Run(t, "plugin", "enable", "demo", "--json").Success(t)
	if !in(two) {
		t.Fatal("enabled everywhere, yet not here")
	}
	// It would stay on, so saying it is off would be wrong.
	failure(t, h.Run(t, "plugin", "disable", "demo", "--project", "one", "--json"), "plugin-still-enabled")
	failure(t, h.Run(t, "plugin", "enable", "demo", "--project", "one", "--tag", "x", "--json"), "usage")
	h.Run(t, "plugin", "disable", "demo", "--json").Success(t)
	if in(one) || in(two) {
		t.Fatal("disable left a scope")
	}
	h.Run(t, "plugin", "enable", "demo", "--tag", "web", "--json").Success(t)
	if in(one) {
		t.Fatal("enabled for a tag the Project lacks")
	}
	h.Run(t, "project", "tag", "add", "web", "--project", "one", "--json").Success(t)
	if !in(one) || in(two) {
		t.Fatal("a tag scope reaches the wrong Projects")
	}
	failure(t, h.Run(t, "plugin", "disable", "demo", "--project", "one", "--json"), "plugin-still-enabled")
}

func TestPluginUpdateFromGit(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	h := testcli.New(t, binary)
	h.GitPath = filepath.Dir(git)
	h.Run(t, "init", "--json").Success(t)
	repo := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(git, append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@localhost", "-c", "commit.gpgSign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	writePlugin(t, filepath.Join(repo, "plugins", "demo"), "demo", "VERSION-ONE")
	// A link elsewhere in the package does not matter; only text is kept.
	if runtime.GOOS != "windows" {
		if err := os.Symlink("plugin.json", filepath.Join(repo, "plugins", "demo", "link")); err != nil {
			t.Fatal(err)
		}
	}
	run("add", "-A")
	run("commit", "-qm", "one")
	first := run("rev-parse", "HEAD")
	plan := addPlugin(t, h, repo, "--subdir", "plugins/demo", "--ref", first)
	if plan.Plugin.Commit != first {
		t.Fatalf("pinned %s, want %s", plan.Plugin.Commit, first)
	}
	h.Run(t, "plugin", "enable", "demo", "--json").Success(t)
	h.Run(t, "plugin", "set", "demo", "host=box-1", "--json").Success(t)

	writePlugin(t, filepath.Join(repo, "plugins", "demo"), "demo", "VERSION-TWO")
	run("commit", "-qam", "two")
	run("tag", "v2")
	failure(t, h.Run(t, "plugin", "update", "demo", "--json"), "usage") // It is pinned.
	failure(t, h.Run(t, "plugin", "update", "demo", "--ref", "refs/heads/main", "--json"), "usage")
	update := pluginData[app.PluginPlan](t, h.Run(t, "plugin", "update", "demo", "--ref", "v2", "--json"))
	if !strings.Contains(update.Files[0].Diff, "- VERSION-ONE\n+ VERSION-TWO\n") || update.Files[1].Change != "unchanged" {
		t.Fatalf("%+v", update.Files)
	}
	if !strings.Contains(injected(t, h), "VERSION-ONE") {
		t.Fatal("a preview changed the active version")
	}
	// The tag moves after the review, so the token no longer fits.
	writePlugin(t, filepath.Join(repo, "plugins", "demo"), "demo", "VERSION-THREE")
	run("commit", "-qam", "three")
	run("tag", "-f", "v2")
	failure(t, h.Run(t, "plugin", "update", "demo", "--ref", "v2", "--confirm", update.Confirm, "--json"), "plugin-changed")
	update = pluginData[app.PluginPlan](t, h.Run(t, "plugin", "update", "demo", "--ref", "v2", "--json"))
	h.Run(t, "plugin", "update", "demo", "--ref", "v2", "--confirm", update.Confirm, "--json").Success(t)
	if got := injected(t, h); !strings.Contains(got, "VERSION-THREE") || !strings.Contains(got, "box-1") {
		t.Fatalf("the update lost its scope, setting or text: %s", got)
	}
}

func TestPluginsShareOneBudget(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	for _, name := range []string{"aa", "bb", "cc", "dd"} {
		source := filepath.Join(t.TempDir(), name)
		writePlugin(t, source, name, strings.Repeat("x", 1200)+name)
		addPlugin(t, h, source)
		h.Run(t, "plugin", "enable", name, "--json").Success(t)
	}
	got := injected(t, h)
	if !strings.Contains(got, "xcc") || strings.Contains(got, "xdd") || strings.Contains(got, "plugin read dd/") ||
		!strings.Contains(got, "1 more enabled plugins did not fit") {
		t.Fatalf("%s", got)
	}
	list := pluginData[app.PluginList](t, h.Run(t, "plugin", "list", "--json"))
	if list.Characters > list.Limit || list.Plugins[3].Active || !strings.HasPrefix(list.Plugins[3].State, "left out") {
		t.Fatalf("%+v", list)
	}
	if r := h.Run(t, "doctor"); !strings.Contains(r.Stdout, "Plugins: unavailable (No room here for dd") {
		t.Fatal(r.Stdout)
	}
}

func TestPluginRefusals(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	for name, change := range map[string]func(dir string) (file, body string){
		"no manifest":       func(dir string) (string, string) { return "plugin.json", "" },
		"unknown member":    func(string) (string, string) { return "plugin.json", manifest(`{"run":"x"}`) },
		"undeclared":        func(string) (string, string) { return "context/all.md", "Use {{other}}." },
		"unguarded setting": func(string) (string, string) { return "context/all.md", "Use {{host}}." },
		"hidden text":       func(string) (string, string) { return "context/all.md", "a\u202eb" },
		"fake marker":       func(string) (string, string) { return "context/all.md", "<!-- ctxferry overlay: global/x -->" },
		"guide name":        func(string) (string, string) { return "skills/howto/SKILL.md", "---\nname: x\ndescription: y\n---\n" },
		"outside context": func(string) (string, string) {
			return "plugin.json", manifest(`{"context":[{"file":"../secret.md"}]}`)
		},
	} {
		dir := filepath.Join(t.TempDir(), "demo")
		writePlugin(t, dir, "demo", "ALWAYS-TEXT")
		file, body := change(dir)
		path := filepath.Join(dir, filepath.FromSlash(file))
		if body == "" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		t.Run(name, func(t *testing.T) { failure(t, h.Run(t, "plugin", "add", dir, "--json"), "invalid-plugin") })
	}
	dir := filepath.Join(t.TempDir(), "demo")
	writePlugin(t, dir, "demo", strings.Repeat("x", 1500))
	failure(t, h.Run(t, "plugin", "add", dir, "--json"), "size-limit")

	// A setting counts at its longest, so no allowed value can drop the plugin.
	writePlugin(t, dir, "demo", "ALWAYS-TEXT")
	for file, body := range map[string]string{
		"plugin.json": manifest(`{"settings":{"host":{"description":"Host"}},
			"context":[{"file":"context/all.md","when":{"settings":["host"]}}]}`),
		"context/all.md": strings.Repeat("{{host}} ", 8),
	} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(file)), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	failure(t, h.Run(t, "plugin", "add", dir, "--json"), "size-limit")
	writePlugin(t, dir, "demo", "ALWAYS-TEXT")
	addPlugin(t, h, dir)
	failure(t, h.Run(t, "plugin", "set", "demo", "other=x", "--json"), "usage")
	failure(t, h.Run(t, "plugin", "set", "demo", "host=https://u:p4ssw0rd@box/", "--json"), "secret-detected")
}

func manifest(extension string) string {
	return `{"name":"demo","extensions":{"io.github.whynpc9.ctxferry":` + extension + `}}`
}

// The plugins this repository ships must install, and stay short.
func TestShippedPlugins(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	root, err := filepath.Abs(filepath.Join("..", "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		plan := addPlugin(t, h, filepath.Join(root, d.Name()))
		if plan.Plugin.Name != d.Name() || len(plan.Unused) != 0 {
			t.Errorf("%s: %+v", d.Name(), plan)
		}
	}
	h.Run(t, "plugin", "enable", "t3os", "--json").Success(t)
	if got := injected(t, h); !strings.Contains(got, "t3os/setup") || strings.Contains(got, "shared printer") {
		t.Fatalf("without a machine: %s", got)
	}
	h.Run(t, "plugin", "set", "t3os", "hosts=box-1, box-2", "--json").Success(t)
	if got := injected(t, h); !strings.Contains(got, "SSH names: box-1, box-2.") {
		t.Fatal(got)
	}
}

func TestPluginUpdateShowsConditionsAndLostSettings(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	failure(t, h.Run(t, "plugin", "add", filepath.Join(t.TempDir(), "missing"), "--json"), "invalid-path")
	dir := filepath.Join(t.TempDir(), "demo")
	writePlugin(t, dir, "demo", "ALWAYS-TEXT")
	addPlugin(t, h, dir)
	h.Run(t, "plugin", "set", "demo", "host=box-1", "--json").Success(t)

	// The text stays, but now it reaches only devices with a tag.
	writeSkillFixture(t, filepath.Join(dir, "plugin.json"), manifest(`{"context":[{"file":"context/all.md","when":{"deviceTags":["lab"]}}]}`), 0o600)
	plan := pluginData[app.PluginPlan](t, h.Run(t, "plugin", "update", "demo", "--json"))
	all := plan.Files[0]
	if len(plan.Unset) != 0 {
		t.Fatalf("no setting is left, but %v have no value", plan.Unset)
	}
	if all.File != "context/all.md" || all.Change != "modified" || all.Diff != "" || all.Was == nil || len(all.Was.DeviceTags) != 0 || !slices.Equal(plan.Discarded, []string{"host"}) || plan.Shared {
		t.Fatalf("%+v", plan)
	}
	if out := h.Run(t, "plugin", "update", "demo").Stdout; !strings.Contains(out, "Was: every session") || !strings.Contains(out, "host") {
		t.Fatal(out)
	}
	// Sharing it in between changes whom the update reaches.
	sharePlugin(t, h, "demo")
	failure(t, h.Run(t, "plugin", "update", "demo", "--confirm", plan.Confirm, "--json"), "plugin-changed")
	plan = pluginData[app.PluginPlan](t, h.Run(t, "plugin", "update", "demo", "--json"))
	if !plan.Shared {
		t.Fatal("the preview does not say that the update reaches other devices")
	}
	h.Run(t, "plugin", "update", "demo", "--confirm", plan.Confirm, "--json").Success(t)
}

func TestDesktopPluginWritesMatchTheReview(t *testing.T) {
	ctx := t.Context()
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	h.Run(t, "project", "bind", "--json").Success(t)
	dir := filepath.Join(t.TempDir(), "demo")
	writePlugin(t, dir, "demo", "ALWAYS-TEXT")
	addPlugin(t, h, dir)
	h.Run(t, "project", "tag", "add", "web", "--json").Success(t)
	h.Run(t, "plugin", "enable", "demo", "--tag", "web", "--json").Success(t)

	core := app.App{DataDir: h.DataDir}
	read := func() app.DesktopPlugin {
		t.Helper()
		snap, err := core.ReadDesktopSnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		data, err := core.ReadDesktopPlugins(ctx, snap.Bindings[0].ProjectID)
		if err != nil || len(data.Plugins) != 1 {
			t.Fatalf("%+v, %v", data, err)
		}
		if data.Context < data.Characters || data.Characters < data.Plugins[0].Characters && data.Plugins[0].Active {
			t.Fatalf("the counts do not add up: %+v", data)
		}
		return data.Plugins[0]
	}
	v := read()
	if v.Reason != app.PluginActive || len(v.Scopes) != 1 || !v.Scopes[0].Here || v.Scopes[0].Name != "tag:web" ||
		!slices.Equal(v.Unset, []string{"host"}) || !slices.Equal(v.Applies, []bool{true, false, false}) {
		t.Fatalf("%+v", v)
	}
	code := func(err error) string {
		if err == nil {
			return ""
		}
		return app.Classify(err).Code
	}
	h.Run(t, "plugin", "mute", "demo", "--json").Success(t)
	if got := read().Reason; got != app.PluginMuted {
		t.Fatal(got)
	}
	if changed, err := core.SetPluginScope(ctx, "demo", v.Scopes[0].Scope, false, false); err != nil || !changed || len(read().Scopes) != 0 {
		t.Fatalf("%v, %v", changed, err)
	}
	// The plugin is shared after the page was read, so the write would reach
	// more devices than the person saw.
	sharePlugin(t, h, "demo")
	if _, err := core.SetPluginScope(ctx, "demo", v.Scopes[0].Scope, true, false); code(err) != "plugin-changed" {
		t.Fatal(err)
	}
	if _, err := core.RemoveReviewedPlugin(ctx, "demo", v.Digest, false); code(err) != "plugin-changed" {
		t.Fatal(err)
	}
	if _, err := core.RemoveReviewedPlugin(ctx, "demo", "other", true); code(err) != "plugin-changed" {
		t.Fatal(err)
	}
	if out, err := core.RemoveReviewedPlugin(ctx, "demo", v.Digest, true); err != nil || !out.Shared {
		t.Fatalf("%+v, %v", out, err)
	}
}
