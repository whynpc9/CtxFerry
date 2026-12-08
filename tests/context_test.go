package tests

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/store"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

func contextHarness(t *testing.T) *testcli.Harness {
	t.Helper()
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	h.Run(t, "project", "bind", ".", "--json").Success(t)
	return h
}

// putDoc creates or replaces a named project document from a body file.
func putDoc(t *testing.T, h *testcli.Harness, name, body string, extra ...string) testcli.Result {
	t.Helper()
	path := filepath.Join(h.Home, "body.md")
	if e := os.WriteFile(path, []byte(body), 0600); e != nil {
		t.Fatal(e)
	}
	args := []string{"context", "put", name, "--title", name, "--summary", "approved overview", "--file", path, "--json"}
	return h.Run(t, append(args, extra...)...)
}

func documents(t *testing.T, r testcli.Response) []map[string]any {
	t.Helper()
	var d []map[string]any
	if e := json.Unmarshal(r.Data["documents"], &d); e != nil {
		t.Fatal(e)
	}
	return d
}

func documentNames(t *testing.T, r testcli.Response) []string {
	t.Helper()
	var names []string
	for _, d := range documents(t, r) {
		names = append(names, d["name"].(string))
	}
	return names
}

func TestContextDocumentsAndSearch(t *testing.T) {
	h := contextHarness(t)
	receipt := putDoc(t, h, "runbook", "bodysentinel first")
	d := obj(t, receipt.Success(t), "document")
	if strings.Contains(receipt.Stdout, "bodysentinel") {
		t.Fatal("receipt leaks the body")
	}
	got := obj(t, h.Run(t, "context", "get", "runbook", "--json").Success(t), "document")
	for _, key := range []string{"name", "title", "summary", "body", "updatedAt", "revision", "scope", "policy"} {
		if _, ok := got[key]; !ok {
			t.Fatal("missing field", key)
		}
	}
	if got["body"] != "bodysentinel first" || got["summary"] != "approved overview" {
		t.Fatal(got)
	}
	// The UUID addresses the document too.
	if byID := obj(t, h.Run(t, "context", "get", d["id"].(string), "--json").Success(t), "document"); byID["name"] != "runbook" {
		t.Fatal(byID)
	}
	if names := documentNames(t, h.Run(t, "context", "search", "bodysentinel", "--json").Success(t)); len(names) != 1 || names[0] != "runbook" {
		t.Fatal("search", names)
	}
	next := obj(t, putDoc(t, h, "runbook", "replacementword", "--if-revision", d["revision"].(string)).Success(t), "document")
	if next["revision"] == d["revision"] || next["previousRevision"] != d["revision"] {
		t.Fatal("revision chain", next)
	}
	if len(documents(t, h.Run(t, "context", "search", "bodysentinel", "--json").Success(t))) != 0 {
		t.Fatal("old index entry survives")
	}
	failure(t, putDoc(t, h, "runbook", "lostupdate", "--if-revision", d["revision"].(string)), "revision-conflict")
	for _, query := range []string{`" OR *`, `x'); DROP TABLE records;--`, "AND", "overview"} {
		h.Run(t, "context", "search", query, "--json").Success(t)
	}
	text := h.Run(t, "context", "get", "runbook")
	if text.ExitCode != 0 || !strings.Contains(text.Stdout, "replacementword") || !strings.Contains(text.Stdout, "runbook [project]") {
		t.Fatal(text)
	}
}

func TestContextUUIDShapedNames(t *testing.T) {
	h := contextHarness(t)
	const shaped = "123e4567-e89b-12d3-a456-426614174000"
	failure(t, putDoc(t, h, shaped, "body"), "invalid-document")
	// A title that snapshot validation would refuse is refused on write.
	failure(t, h.Run(t, "context", "put", "tabbed", "--title", "Setup\tguide", "--body", "x", "--json"), "invalid-document")
	// A legacy title can still slug to a UUID-shaped name. Lookup by that name
	// works when no document has the ID, and the document's own ID still works.
	d := obj(t, putDoc(t, h, "legacy", "legacybody").Success(t), "document")
	db, err := sql.Open("sqlite", store.Path(h.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE records SET metadata=json_set(metadata,'$.name',?) WHERE id=?`, shaped, d["id"]); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for _, ref := range []string{shaped, d["id"].(string)} {
		if got := obj(t, h.Run(t, "context", "get", ref, "--json").Success(t), "document"); got["body"] != "legacybody" {
			t.Fatalf("lookup by %s: %+v", ref, got)
		}
	}
}

func TestContextShowIsTheLandingPage(t *testing.T) {
	h := gitHarness(t)
	project := bind(t, h, "--slug=api", "--summary", "Billing API")
	h.Run(t, "project", "tag", "add", "backend", "--json").Success(t)
	h.Run(t, "resource", "add", "api", "--endpoint", "https://api.example.com/v1", "--purpose", "Upstream API", "--json").Success(t)
	h.Run(t, "env", "set", "LOG_LEVEL", "debug", "--json").Success(t)
	h.Run(t, "env", "set", "--variant", "dev", "--branch", "main", "--branch", "master", "API_URL", "{{res.api.url}}", "--json").Success(t)
	putDoc(t, h, "overview", "hiddenbody").Success(t)

	// A linked Project shows whether it is checked out here.
	other := t.TempDir()
	original := h.Dir
	h.Dir = other
	bind(t, h, "--slug=web")
	h.Dir = original
	h.Run(t, "project", "link", "add", "web", "--purpose", "Frontend that calls this API", "--json").Success(t)

	show := h.Run(t, "context", "show", "--json").Success(t)
	if p := obj(t, show, "project"); p["summary"] != "Billing API" || !strings.Contains(fmt.Sprint(p["tags"]), "backend") {
		t.Fatal("project", p)
	}
	env := obj(t, show, "environment")
	expectedDir, e := os.Stat(h.Dir)
	if e != nil {
		t.Fatal(e)
	}
	actualDir, e := os.Stat(env["cwd"].(string))
	if e != nil || !os.SameFile(expectedDir, actualDir) || env["variant"].(map[string]any)["name"] != "dev" {
		t.Fatal("environment", env)
	}
	topology := obj(t, show, "topology")
	links := topology["links"].([]any)
	if len(links) != 1 || links[0].(map[string]any)["targetSlug"] != "web" || links[0].(map[string]any)["status"] != "bound" {
		t.Fatal("topology", topology)
	}
	for _, want := range []string{"execution", "resources", "documents"} {
		if !strings.Contains(string(show.Data[want]), map[string]string{"execution": `"LOG_LEVEL"`, "resources": "Upstream API", "documents": "overview"}[want]) {
			t.Fatal(want, string(show.Data[want]))
		}
	}
	if strings.Contains(h.Run(t, "context", "show").Stdout, "hiddenbody") {
		t.Fatal("show leaks a body")
	}

	// Outside a bound directory the Project must be explicit.
	h.Dir = t.TempDir()
	for _, args := range [][]string{{"show"}, {"get", "overview"}, {"search", "overview"}} {
		failure(t, h.Run(t, append([]string{"context", "--json"}, args...)...), "project-unbound")
	}
	h.Run(t, "context", "get", "overview", "--project", field(t, project, "project"), "--json").Success(t)
	h.Dir = filepath.Join(original, "nested")
	if err := os.Mkdir(h.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	h.Run(t, "context", "get", "overview", "--json").Success(t)
}

func TestContextScopesAndTags(t *testing.T) {
	h := contextHarness(t)
	h.Run(t, "project", "tag", "add", "backend", "--json").Success(t)
	h.Run(t, "context", "put", "conventions", "--scope", "tag:backend", "--body", "backend conventions", "--json").Success(t)
	h.Run(t, "context", "put", "conventions", "--scope", "global", "--body", "global conventions", "--json").Success(t)
	if d := obj(t, h.Run(t, "context", "get", "conventions", "--json").Success(t), "document"); d["body"] != "backend conventions" {
		t.Fatal("a tag document wins over a global one", d)
	}
	h.Run(t, "project", "tag", "add", "payments", "--json").Success(t)
	h.Run(t, "context", "put", "conventions", "--scope", "tag:payments", "--body", "payments conventions", "--json").Success(t)
	failure(t, h.Run(t, "context", "get", "conventions", "--json"), "ambiguous-document")
	if d := obj(t, h.Run(t, "context", "get", "conventions", "--scope", "tag:payments", "--json").Success(t), "document"); d["body"] != "payments conventions" {
		t.Fatal(d)
	}
	h.Run(t, "project", "tag", "remove", "payments", "--json").Success(t)
	if d := obj(t, h.Run(t, "context", "get", "conventions", "--json").Success(t), "document"); d["body"] != "backend conventions" {
		t.Fatal(d)
	}
	// Another Project without the tag sees only the global document.
	other := testcli.New(t, binary)
	other.DataDir, other.Home = h.DataDir, h.Home
	other.Run(t, "project", "bind", ".", "--slug", "other", "--json").Success(t)
	if d := obj(t, other.Run(t, "context", "get", "conventions", "--json").Success(t), "document"); d["body"] != "global conventions" {
		t.Fatal(d)
	}
	failure(t, h.Run(t, "context", "put", "x", "--scope", "variant:dev", "--body", "a", "--json"), "usage")
}

func TestContextLimitsAndPagination(t *testing.T) {
	h := contextHarness(t)
	body := strings.Repeat("界", (1024*1024)/3) + "x" // exactly 1 MiB UTF-8
	putDoc(t, h, "large", body).Success(t)
	if got := obj(t, h.Run(t, "context", "get", "large", "--json").Success(t), "document"); got["body"] != body {
		t.Fatal("body altered")
	}
	failure(t, putDoc(t, h, "too-large", body+"x"), "size-limit")
	failure(t, putDoc(t, h, "invalid", string([]byte{255})), "invalid-document")
	for i := range 18 {
		title := fmt.Sprint(i) + strings.Repeat("\"<&界", 30)
		h.Run(t, "context", "put", fmt.Sprintf("doc-%02d", i), "--title", title, "--summary", strings.Repeat("<", 400), "--body", "notindexedbody", "--json").Success(t)
	}
	for _, asJSON := range []bool{true, false} {
		seen := map[string]bool{}
		cursor := ""
		for pages := 0; pages < 30; pages++ {
			args := []string{"context", "show", "--cursor", cursor}
			if asJSON {
				args = append(args, "--json")
			}
			r := h.Run(t, args...)
			if r.ExitCode != 0 || len(r.Stdout) > 8192 {
				t.Fatal("budget", len(r.Stdout), r.Stderr, r.Stdout[:200])
			}
			var data struct {
				Documents  []struct{ Name string }
				Truncated  bool
				NextCursor string
			}
			if asJSON {
				var env struct{ Data json.RawMessage }
				if err := json.Unmarshal([]byte(r.Stdout), &env); err != nil || json.Unmarshal(env.Data, &data) != nil {
					t.Fatal(r.Stdout)
				}
			} else {
				for _, line := range strings.Split(r.Stdout, "\n") {
					fields := strings.Fields(line)
					if len(fields) > 1 && strings.HasPrefix(line, "  ") && strings.HasPrefix(fields[1], "[") {
						data.Documents = append(data.Documents, struct{ Name string }{fields[0]})
					}
				}
				if c := textField(r.Stdout, "More entries: --cursor "); c != "" {
					data.Truncated, data.NextCursor = true, strings.TrimSpace(c)
				}
			}
			if len(data.Documents) == 0 {
				t.Fatal("empty page cannot progress", r.Stdout)
			}
			for _, d := range data.Documents {
				if seen[d.Name] {
					t.Fatal("duplicate continuation", d.Name)
				}
				seen[d.Name] = true
			}
			if !data.Truncated {
				break
			}
			cursor = data.NextCursor
		}
		if len(seen) != 19 {
			t.Fatal("pagination lost documents", asJSON, len(seen))
		}
	}
}

func TestContextConcurrentReplace(t *testing.T) {
	h := contextHarness(t)
	d := obj(t, putDoc(t, h, "concurrent", "oldword").Success(t), "document")
	var wg sync.WaitGroup
	results := make(chan testcli.Result, 2)
	for range 2 {
		wg.Go(func() {
			results <- h.Run(t, "context", "put", "concurrent", "--if-revision", d["revision"].(string), "--body", "newword", "--json")
		})
	}
	wg.Wait()
	close(results)
	successes := 0
	for r := range results {
		if r.ExitCode == 0 {
			r.Success(t)
			successes++
		} else {
			failure(t, r, "revision-conflict")
		}
	}
	if successes != 1 {
		t.Fatal("lost update", successes)
	}
	if len(documents(t, h.Run(t, "context", "search", "oldword", "--json").Success(t))) != 0 ||
		len(documents(t, h.Run(t, "context", "search", "newword", "--json").Success(t))) != 1 {
		t.Fatal("search index")
	}
}

func TestContextUsesSharedGitResolver(t *testing.T) {
	h := gitHarness(t)
	root := h.Dir
	project := bind(t, h, "--slug=context-project")
	h.Run(t, "project", "remote", "add", "https://github.com/example/context.git", "--json").Success(t)
	putDoc(t, h, "worktree-notes", "sharedresolverbody").Success(t)
	wt := filepath.Join(filepath.Dir(root), "context-worktree")
	git(t, h, "worktree", "add", "-b", "context-worktree", wt)
	h.Dir = wt
	h.Run(t, "context", "show", "--json").Success(t)
	h.Run(t, "context", "get", "worktree-notes", "--json").Success(t)
	if len(documents(t, h.Run(t, "context", "search", "sharedresolverbody", "--json").Success(t))) != 1 {
		t.Fatal("worktree context missing")
	}
	// A clone with the same remote is a candidate, never an identity.
	clone := filepath.Join(filepath.Dir(root), "context-clone")
	git(t, h, "clone", root, clone)
	h.Dir = clone
	git(t, h, "remote", "set-url", "origin", "git@github.com:example/context.git")
	r := h.Run(t, "context", "show", "--json")
	failure(t, r, "project-unbound")
	if !strings.Contains(r.Stdout, `"evidence":"remote"`) || !strings.Contains(r.Stdout, field(t, project, "project")) {
		t.Fatal("context lost resolver candidates", r)
	}
	// The global selector works before the command as well as after it.
	h.Run(t, "--project", field(t, project, "project"), "context", "get", "worktree-notes", "--json").Success(t)
}

func TestContextSearchAcceptsCursor(t *testing.T) {
	h := contextHarness(t)
	putDoc(t, h, "first", "needle one").Success(t)
	putDoc(t, h, "second", "needle two").Success(t)
	all := h.Run(t, "context", "search", "needle", "--json").Success(t)
	if names := documentNames(t, all); len(names) != 2 || names[0] != "first" {
		t.Fatal(names)
	}
	// The cursor is the page key of the last entry seen; project is rank 01
	// (after device rank 00), so a key past "first" sorts between the two.
	if names := documentNames(t, h.Run(t, "context", "search", "needle", "--cursor", "d/01/first/~", "--json").Success(t)); len(names) != 1 || names[0] != "second" {
		t.Fatal("search ignored its cursor", names)
	}
}

func TestContextImportScansNotes(t *testing.T) {
	h := contextHarness(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	clean := write("Deploy Notes.md", "# Deploying\n\nRun make deploy.\n")
	imported := h.Run(t, "context", "import", clean, "--json").Success(t)
	if doc := obj(t, h.Run(t, "context", "get", "deploy-notes", "--json").Success(t), "document"); doc["title"] != "Deploying" {
		t.Fatal(imported, doc)
	}
	token := write("token.md", "github token ghp_"+strings.Repeat("a", 36)+"\n")
	r := h.Run(t, "context", "import", token, "--json")
	failure(t, r, "secret-detected")
	if strings.Contains(r.Stdout+r.Stderr, "ghp_") {
		t.Fatal("finding echoed the token")
	}
	field := write("field.md", "API_TOKEN: supplied by the test harness\n")
	scan := h.Run(t, "context", "import", field, "--scan", "--json").Success(t)
	if !strings.Contains(string(scan.Data["findings"]), "API_TOKEN") {
		t.Fatal(scan)
	}
	failure(t, h.Run(t, "context", "import", field, "--json"), "secret-detected")
	h.Run(t, "context", "import", field, "--accept-field", "API_TOKEN", "--name", "harness", "--json").Success(t)
	failure(t, h.Run(t, "context", "import", write("notes.env", "A=b"), "--json"), "invalid-note")
}

func TestContextExplicitWorkspaceScopesNeedNoProject(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	for _, scope := range []string{"global", "tag:go"} {
		putDoc(t, h, "style", "scoped "+scope, "--scope", scope).Success(t)
		got := obj(t, h.Run(t, "context", "get", "style", "--scope", scope, "--json").Success(t), "document")
		if got["body"] != "scoped "+scope {
			t.Fatalf("%s read: %+v", scope, got)
		}
	}
	failure(t, h.Run(t, "context", "get", "style", "--json"), "project-unbound")
}

// Resource pages follow their cursor keys: a page that ends at "db" must not
// skip "db-admin", and one that ends at "db-admin" must not repeat "db".
func TestContextShowPagesEveryResource(t *testing.T) {
	h := contextHarness(t)
	want := map[string]bool{}
	for i := range 30 {
		for _, name := range []string{fmt.Sprintf("db%02d", i), fmt.Sprintf("db%02d-admin", i)} {
			h.Run(t, "resource", "add", name, "--endpoint", "tcp://db.internal:5432", "--purpose", strings.Repeat("p", 160), "--json").Success(t)
			want[name] = true
		}
	}
	seen := map[string]bool{}
	cursor, pages := "", 0
	for ; pages < 20; pages++ {
		r := h.Run(t, "context", "show", "--cursor", cursor, "--json").Success(t)
		var resources []struct{ Identity string }
		if err := json.Unmarshal(r.Data["resources"], &resources); err != nil {
			t.Fatal(err)
		}
		for _, res := range resources {
			if seen[res.Identity] {
				t.Fatalf("%s listed on two pages", res.Identity)
			}
			seen[res.Identity] = true
		}
		if err := json.Unmarshal(r.Data["nextCursor"], &cursor); err != nil || cursor == "" {
			break
		}
	}
	if pages == 0 || len(seen) != len(want) {
		var missing []string
		for name := range want {
			if !seen[name] {
				missing = append(missing, name)
			}
		}
		t.Fatalf("after %d pages, missing %v", pages+1, missing)
	}
}

// Without --scope, delete removes the document context get shows.
func TestContextDeleteResolvesScopeLikeGet(t *testing.T) {
	h := contextHarness(t)
	h.Run(t, "project", "tag", "add", "backend", "payments", "--json").Success(t)
	for _, scope := range []string{"tag:backend", "tag:payments", "global"} {
		h.Run(t, "context", "put", "conventions", "--scope", scope, "--body", scope, "--json").Success(t)
	}
	failure(t, h.Run(t, "context", "delete", "conventions", "--json"), "ambiguous-document")
	h.Run(t, "context", "delete", "conventions", "--scope", "tag:payments", "--json").Success(t)
	for _, next := range []string{"global", ""} {
		h.Run(t, "context", "delete", "conventions", "--json").Success(t)
		if next == "" {
			failure(t, h.Run(t, "context", "get", "conventions", "--json"), "document-not-found")
			continue
		}
		if d := obj(t, h.Run(t, "context", "get", "conventions", "--json").Success(t), "document"); d["body"] != next {
			t.Fatalf("after deleting the tag document: %v", d)
		}
	}
}
