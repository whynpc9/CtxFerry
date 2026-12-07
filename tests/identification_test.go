package tests

import (
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/testcli"
)

func git(t *testing.T, h *testcli.Harness, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = h.Dir
	cmd.Env = append(os.Environ(), "HOME="+h.Home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid")
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("git %v: %v %s", args, e, out)
	}
	return strings.TrimSpace(string(out))
}
func gitHarness(t *testing.T) *testcli.Harness {
	t.Helper()
	path, e := exec.LookPath("git")
	if e != nil {
		t.Fatal(e)
	}
	h := testcli.New(t, binary)
	h.GitPath = filepath.Dir(path)
	h.Run(t, "init", "--json").Success(t)
	git(t, h, "init")
	git(t, h, "commit", "--allow-empty", "-m", "initial")
	return h
}
func bind(t *testing.T, h *testcli.Harness, args ...string) testcli.Response {
	t.Helper()
	return h.Run(t, append([]string{"project", "bind", ".", "--json"}, args...)...).Success(t)
}
func inspect(t *testing.T, h *testcli.Harness) testcli.Response {
	t.Helper()
	return h.Run(t, "project", "inspect", "--json").Success(t)
}
func unbound(t *testing.T, h *testcli.Harness) map[string]any {
	t.Helper()
	r := h.Run(t, "project", "inspect", "--json")
	failure(t, r, "project-unbound")
	var v struct {
		Error struct{ Details map[string]any }
	}
	if e := json.Unmarshal([]byte(r.Stdout), &v); e != nil {
		t.Fatal(e)
	}
	return v.Error.Details
}
func TestWorktreesAndMemberships(t *testing.T) {
	h := gitHarness(t)
	root := h.Dir
	for _, p := range []string{"services/api/admin", "web", "other"} {
		if e := os.MkdirAll(filepath.Join(root, p), 0700); e != nil {
			t.Fatal(e)
		}
	}
	h.Dir = filepath.Join(root, "services/api")
	api := bind(t, h, "--slug=api")
	h.Dir = filepath.Join(root, "services/api/admin")
	admin := bind(t, h, "--slug=admin")
	h.Dir = filepath.Join(root, "web")
	web := bind(t, h, "--slug=web")
	repo := obj(t, api, "binding")["gitCommonDir"].(string)
	if obj(t, web, "binding")["gitCommonDir"] != repo || obj(t, api, "project")["subdir"] != "services/api" {
		t.Fatal("bindings do not share the clone's common directory", api, web)
	}
	h.Dir = root
	wt := filepath.Join(filepath.Dir(root), "worktree")
	git(t, h, "worktree", "add", "-b", "second", wt)
	for _, p := range []string{"services/api/admin", "web", "other"} {
		os.MkdirAll(filepath.Join(wt, p), 0700)
	}
	for p, want := range map[string]string{"services/api": field(t, api, "project"), "services/api/admin": field(t, admin, "project"), "web": field(t, web, "project")} {
		h.Dir = filepath.Join(wt, p)
		r := inspect(t, h)
		if field(t, r, "project") != want {
			t.Fatal("scope", p)
		}
		res := obj(t, r, "resolution")
		// The resolver returns canonical paths: macOS /var and /private/var,
		// and Windows drive casing, can name the same directory differently.
		current, err := os.Stat(res["git"].(map[string]any)["checkoutRoot"].(string))
		if err != nil {
			t.Fatal(err)
		}
		expected, err := os.Stat(wt)
		if err != nil {
			t.Fatal(err)
		}
		if res["source"] != "git-common-dir" || !os.SameFile(current, expected) {
			t.Fatal(res)
		}
	}
	h.Dir = wt
	r := unbound(t, h)
	if len(r["candidates"].([]any)) != 3 {
		t.Fatal(r)
	}
	h.Dir = filepath.Join(wt, "other")
	unbound(t, h)
	// Explicit Project overrides every detection stage, even another path binding.
	h.Dir = filepath.Join(wt, "web")
	r2 := h.Run(t, "project", "inspect", "--project=api", "--json").Success(t)
	if field(t, r2, "project") != field(t, api, "project") || obj(t, r2, "resolution")["source"] != "explicit" {
		t.Fatal(r2)
	}
	failure(t, h.Run(t, "project", "inspect", "--project=missing", "--json"), "project-not-found")
	// A Project lives at one subdirectory of its repository.
	h.Dir = wt
	failure(t, h.Run(t, "project", "bind", ".", "--project=api", "--json"), "invalid-path")
	// Another clone can be bound explicitly to the same Project.
	second := filepath.Join(filepath.Dir(root), "second-repo")
	os.MkdirAll(filepath.Join(second, "services", "api"), 0700)
	h.Dir = second
	git(t, h, "init")
	h.Dir = filepath.Join(second, "services", "api")
	b := bind(t, h, "--project=api")
	if field(t, b, "project") != field(t, api, "project") || obj(t, b, "binding")["gitCommonDir"] == repo {
		t.Fatal("second clone binding")
	}
}
func TestRemoteCandidatesAndAliases(t *testing.T) {
	h := gitHarness(t)
	bound := bind(t, h, "--slug=api")
	h.Run(t, "project", "remote", "add", "git@github.com:Owner/Repo.git", "--json").Success(t)
	var checkouts []map[string]any
	if e := json.Unmarshal(inspect(t, h).Data["checkouts"], &checkouts); e != nil {
		t.Fatal(e)
	}
	if len(checkouts) != 1 || checkouts[0]["id"] != obj(t, bound, "binding")["id"] {
		t.Fatal("inspection lost persisted identity", checkouts)
	}
	textBound := h.Run(t, "project", "bind", ".")
	if !strings.Contains(textBound.Stdout, "api") {
		t.Fatal(textBound)
	}
	textInspect := h.Run(t, "project", "inspect")
	if !strings.Contains(textInspect.Stdout, "Remotes: ") {
		t.Fatal(textInspect)
	}
	root := h.Dir
	clone := filepath.Join(filepath.Dir(root), "clone")
	os.Mkdir(clone, 0700)
	h.Dir = clone
	git(t, h, "init")
	for _, remote := range []string{"https://github.com/owner/repo", "https://github.com/owner/repo.git", "ssh://git@github.com/Owner/Repo.git", "git@github.com:owner/repo.git"} {
		git(t, h, "config", "remote.origin.url", remote)
		r := unbound(t, h)
		c := r["candidates"].([]any)
		if len(c) != 1 || c[0].(map[string]any)["project"].(map[string]any)["id"] != field(t, bound, "project") {
			t.Fatal(r)
		}
	}
	// An SSH remote on port 443 keeps its port and still identifies the Project.
	h.Run(t, "project", "remote", "add", "ssh://git@ssh.example.com:443/team/tool.git", "--project=api", "--json").Success(t)
	git(t, h, "config", "remote.origin.url", "ssh://git@ssh.example.com:443/team/tool.git")
	if len(unbound(t, h)["candidates"].([]any)) != 1 {
		t.Fatal("port-443 SSH remote lost its identity")
	}
	git(t, h, "config", "remote.origin.url", "https://github.com/fork/repo.git")
	if len(unbound(t, h)["candidates"].([]any)) != 0 {
		t.Fatal("fork inherited identity")
	}
	git(t, h, "remote", "add", "upstream", "https://github.com/owner/repo.git")
	if len(unbound(t, h)["candidates"].([]any)) != 1 {
		t.Fatal("upstream candidate")
	}
	text := h.Run(t, "project", "inspect")
	if text.ExitCode != 1 || !strings.Contains(text.Stderr, "Candidate: api") {
		t.Fatal(text)
	}
	h.Run(t, "project", "remote", "add", "https://github.com/owner/renamed.git", "--project=api", "--json").Success(t)
	git(t, h, "remote", "remove", "upstream")
	for _, name := range []string{"repo", "renamed"} {
		git(t, h, "config", "remote.origin.url", "https://github.com/owner/"+name)
		if len(unbound(t, h)["candidates"].([]any)) != 1 {
			t.Fatal("alias lost")
		}
	}
	failure(t, h.Run(t, "project", "remote", "add", "https://token@github.com/owner/private.git", "--project=api", "--json"), "invalid-remote")
	// A remote identifies at most one Project at a subdirectory, so a clone
	// of api cannot become a second Project.
	failure(t, h.Run(t, "project", "bind", ".", "--slug=other", "--json"), "remote-conflict")
	third := filepath.Join(filepath.Dir(root), "third")
	os.Mkdir(third, 0700)
	h.Dir = third
	git(t, h, "init")
	git(t, h, "remote", "add", "origin", "https://github.com/owner/repo.git")
	// Pure reads do not register the new common directory or a path binding.
	for range 2 {
		if len(unbound(t, h)["candidates"].([]any)) != 1 {
			t.Fatal("inspect mutated state")
		}
	}
	h.Dir = root
	git(t, h, "remote", "add", "origin", "https://github.com/owner/repo.git")
	if field(t, inspect(t, h), "project") != field(t, bound, "project") {
		t.Fatal("path precedence")
	}
}
func TestUnavailableGitAndNonGit(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	b := bind(t, h)
	r := inspect(t, h)
	res := obj(t, r, "resolution")
	if res["git"].(map[string]any)["status"] != "unavailable" || res["device"].(map[string]any)["id"] == "" {
		t.Fatal(res)
	}
	if field(t, r, "project") != field(t, b, "project") {
		t.Fatal(r)
	}
	path, e := exec.LookPath("git")
	if e != nil {
		t.Fatal(e)
	}
	h.GitPath = filepath.Dir(path)
	if obj(t, inspect(t, h), "resolution")["git"].(map[string]any)["status"] != "not-git" {
		t.Fatal("non-git")
	}
}
func TestGitEnvironmentCannotRedirectDiscovery(t *testing.T) {
	h := gitHarness(t)
	b := bind(t, h)
	root := h.Dir
	other := filepath.Join(filepath.Dir(root), "unrelated")
	os.Mkdir(other, 0700)
	h.Dir = other
	h.ExtraEnv = []string{"GIT_DIR=" + filepath.Join(root, ".git"), "GIT_WORK_TREE=" + root}
	r := unbound(t, h)
	if r["git"].(map[string]any)["status"] != "not-git" {
		t.Fatal(r)
	}
	h.Run(t, "project", "inspect", "--project="+field(t, b, "project"), "--json").Success(t)
}

func TestEqualScopeCommonDirAmbiguity(t *testing.T) {
	h := gitHarness(t)
	root := h.Dir
	bind(t, h, "--slug=first")
	wt := filepath.Join(filepath.Dir(root), "wt")
	git(t, h, "worktree", "add", "-b", "second", wt)
	h.Dir = wt
	bind(t, h, "--slug=second")
	h.Dir = root
	third := filepath.Join(filepath.Dir(root), "third")
	git(t, h, "worktree", "add", "-b", "third", third)
	h.Dir = third
	if len(unbound(t, h)["candidates"].([]any)) != 2 {
		t.Fatal("equal scopes must be ambiguous")
	}
	failure(t, h.Run(t, "config", "show", "--json"), "project-unbound")
}

func TestRootAndSingleCharacterScope(t *testing.T) {
	h := gitHarness(t)
	root := h.Dir
	bind(t, h, "--slug=root")
	os.Mkdir(filepath.Join(root, "a"), 0700)
	h.Dir = filepath.Join(root, "a")
	b := bind(t, h, "--slug=nested")
	h.Dir = root
	wt := filepath.Join(filepath.Dir(root), "wt")
	git(t, h, "worktree", "add", "-b", "wt", wt)
	os.Mkdir(filepath.Join(wt, "a"), 0700)
	h.Dir = filepath.Join(wt, "a")
	if field(t, inspect(t, h), "project") != field(t, b, "project") {
		t.Fatal("root shadowed one-character scope")
	}
}

func TestGitRegistrationRollsBack(t *testing.T) {
	h := gitHarness(t)
	db, e := sql.Open("sqlite", filepath.Join(h.DataDir, "workspaces", "default", "catalog.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec(`CREATE TRIGGER fail_binding BEFORE INSERT ON checkout_bindings BEGIN SELECT RAISE(ABORT,'injected binding failure'); END`); e != nil {
		t.Fatal(e)
	}
	failure(t, h.Run(t, "project", "bind", ".", "--json"), "store-error")
	for _, table := range []string{"projects", "checkout_bindings"} {
		var n int
		if e = db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); e != nil || n != 0 {
			t.Fatal(table, n, e)
		}
	}
}
func TestForeignDeviceBindingsAreIgnored(t *testing.T) {
	h := gitHarness(t)
	b := bind(t, h)
	root := h.Dir
	wt := filepath.Join(filepath.Dir(root), "wt")
	git(t, h, "worktree", "add", "-b", "wt", wt)
	db, e := sql.Open("sqlite", filepath.Join(h.DataDir, "workspaces", "default", "catalog.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec("UPDATE checkout_bindings SET device_id='foreign'"); e != nil {
		t.Fatal(e)
	}
	h.Dir = wt
	unbound(t, h)
	h.Dir = root
	unbound(t, h)
	if field(t, h.Run(t, "project", "inspect", "--project="+field(t, b, "project"), "--json").Success(t), "project") != field(t, b, "project") {
		t.Fatal("explicit selector failed")
	}
}
