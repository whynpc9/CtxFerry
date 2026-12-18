package tests

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/objectstore/objecttest"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/provider/providertest"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

const (
	blobBucket = "ctx-blobs"
	siteBucket = "ctx-site"
)

// artifactWorld is an exec world whose fake provider also holds the R2 keys
// and an age identity, in front of an in-memory R2 with an Access-style edge.
type artifactWorld struct {
	*execWorld
	srv      *objecttest.Server
	identity *age.X25519Identity
}

func newArtifactWorld(t *testing.T) *artifactWorld {
	t.Helper()
	w := &artifactWorld{execWorld: newExecWorld(t), srv: objecttest.New(blobBucket, siteBucket)}
	t.Cleanup(w.srv.Close)
	w.srv.EdgeBucket, w.srv.EdgeProtected = siteBucket, true
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	w.identity = identity
	p := provider.Profile{Provider: "fake", Name: "team", Method: "machine"}
	for key, value := range map[string]string{"R2_ID": w.srv.Credentials.AccessKeyID, "R2_SECRET": w.srv.Credentials.SecretAccessKey, "AGE": identity.String()} {
		w.fake.Entries[providertest.Reference{Profile: p, Locator: provider.Locator{ProjectID: "backend", Environment: "sandbox", Path: "/apps", Key: key}}] = value
	}
	return w
}

func (w *artifactWorld) setStore(t *testing.T, extra ...string) {
	t.Helper()
	args := []string{"artifact", "store", "set", "--endpoint", w.srv.API.URL, "--bucket", blobBucket,
		"--access-key-id-from", "fake://team/apps#R2_ID", "--secret-access-key-from", "fake://team/apps#R2_SECRET",
		"--site-bucket", siteBucket, "--site-url", w.srv.Edge.URL + "/", "--json"}
	w.run(t, append(args, extra...)...).Success(t)
}

// do runs a command and checks that no store credential reached the output.
func (w *artifactWorld) do(t *testing.T, args ...string) testcli.Result {
	t.Helper()
	r := w.run(t, args...)
	for _, value := range []string{w.srv.Credentials.SecretAccessKey, w.identity.String()} {
		if strings.Contains(r.Stdout+r.Stderr, value) {
			t.Fatalf("a store credential escaped into output of %v", args)
		}
	}
	return r
}

func decode[T any](t *testing.T, r testcli.Response, key string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(r.Data[key], &v); err != nil {
		t.Fatalf("decode %s: %v in %s", key, err, r.Data[key])
	}
	return v
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// wipeCache removes this device's artifact cache, so reads must go to R2.
func (w *artifactWorld) wipeCache(t *testing.T) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(w.h.DataDir, "workspaces", "default", "artifacts")); err != nil {
		t.Fatal(err)
	}
}

func TestArtifactReportsPublishBehindAccess(t *testing.T) {
	w := newArtifactWorld(t)
	failure(t, w.do(t, "artifact", "add", "missing.md", "--json"), "invalid-path")
	w.setStore(t)
	check := w.do(t, "artifact", "store", "check", "--json").Success(t)
	if decode[string](t, check, "site") != "protected" || !decode[bool](t, check, "ready") {
		t.Fatalf("store check: %+v", check.Data)
	}

	writeFiles(t, w.h.Dir, map[string]string{
		"review/index.md":   "# Findings\n\nSee [the details](details.md#top).\n",
		"review/details.md": "## Details\n\n| a | b |\n|---|---|\n| 1 | 2 |\n",
		"review/chart.svg":  "<svg xmlns=\"http://www.w3.org/2000/svg\"/>",
	})
	added := w.do(t, "artifact", "add", "review", "--kind", "report", "--summary", "Architecture review", "--json").Success(t)
	first := decode[app.Artifact](t, added, "artifact")
	if first.State != "stored" || first.Entry != "index.md" || first.Tree.Files != 3 || first.URL != w.srv.Edge.URL+"/r/"+first.ID+"/index.html" {
		t.Fatalf("added report: %+v", first)
	}
	page, ok := w.srv.Object(siteBucket, "r/"+first.ID+"/index.html")
	if !ok || !strings.Contains(string(page), "<h1") || !strings.Contains(string(page), `href="details.html#top"`) {
		t.Fatalf("rendered entry page: %s", page)
	}
	if details, ok := w.srv.Object(siteBucket, "r/"+first.ID+"/details.html"); !ok || !strings.Contains(string(details), "<table>") {
		t.Fatalf("rendered details page: %s", details)
	}
	if _, ok := w.srv.Object(siteBucket, "r/"+first.ID+"/chart.svg"); !ok {
		t.Fatal("the report's other files were not published")
	}
	for _, key := range w.srv.Keys(blobBucket) {
		if !strings.HasPrefix(key, "blobs/sha256/") && !strings.HasPrefix(key, ".ctxferry-probe/") {
			t.Fatalf("unexpected blob key %s", key)
		}
	}

	// A new version becomes the alias target; listings keep both versions.
	writeFiles(t, w.h.Dir, map[string]string{"review/index.md": "# Findings, revised\n"})
	second := decode[app.Artifact](t, w.do(t, "artifact", "add", "review", "--kind", "report", "--json").Success(t), "artifact")
	alias, ok := w.srv.Object(siteBucket, "p/app/latest/review.html")
	if !ok || !strings.Contains(string(alias), "r/"+second.ID+"/index.html") || strings.Contains(string(alias), first.ID) {
		t.Fatalf("alias: %s", alias)
	}
	index, ok := w.srv.Object(siteBucket, "p/app/index.html")
	if !ok || !strings.Contains(string(index), "Architecture review") {
		t.Fatalf("project index: %s", index)
	}
	if latest := decode[[]app.Artifact](t, w.do(t, "artifact", "list", "--latest", "--json").Success(t), "artifacts"); len(latest) != 1 || latest[0].ID != second.ID {
		t.Fatalf("latest: %+v", latest)
	}
	if all := decode[[]app.Artifact](t, w.do(t, "artifact", "list", "--name", "review", "--json").Success(t), "artifacts"); len(all) != 2 {
		t.Fatalf("versions: %+v", all)
	}
	if url := decode[string](t, w.do(t, "artifact", "open", "review", "--json").Success(t), "url"); url != second.URL {
		t.Fatalf("open: %s", url)
	}

	// The site becomes public: check says so and new reports stay off it.
	w.srv.EdgeProtected = false
	check = w.do(t, "artifact", "store", "check", "--json").Success(t)
	if decode[string](t, check, "site") != "public" || decode[bool](t, check, "ready") {
		t.Fatalf("public site passed: %+v", check.Data)
	}
	writeFiles(t, w.h.Dir, map[string]string{"notes.md": "# Notes\n"})
	unpublished := w.do(t, "artifact", "add", "notes.md", "--json").Success(t)
	if a := decode[app.Artifact](t, unpublished, "artifact"); a.State != "stored" || a.URL != "" || a.Site != "" ||
		decode[string](t, unpublished, "warning") == "" {
		t.Fatalf("report published to a public site: %+v", unpublished.Data)
	}
	if path := decode[string](t, w.do(t, "artifact", "open", "notes", "--json").Success(t), "path"); !strings.Contains(readFile(t, path), "<h1") {
		t.Fatal("open did not render a local copy of an unpublished report")
	}

	// Deleting the published first version removes its pages.
	w.do(t, "artifact", "delete", "review@"+first.ID[:8], "--json").Success(t)
	if _, ok := w.srv.Object(siteBucket, "r/"+first.ID+"/index.html"); ok {
		t.Fatal("the deleted version's pages remain on the site")
	}
	failure(t, w.do(t, "artifact", "pull", "review@"+first.ID[:8], "--json"), "artifact-not-found")

	// A report named index keeps its alias apart from the Project listing.
	w.srv.EdgeProtected = true
	w.do(t, "artifact", "store", "check", "--json").Success(t)
	writeFiles(t, w.h.Dir, map[string]string{"index.md": "# Landing\n"})
	landing := decode[app.Artifact](t, w.do(t, "artifact", "add", "index.md", "--json").Success(t), "artifact")
	if alias, ok := w.srv.Object(siteBucket, "p/app/latest/index.html"); !ok || !strings.Contains(string(alias), "r/"+landing.ID+"/") {
		t.Fatalf("index alias: %s", alias)
	}
	if listing, ok := w.srv.Object(siteBucket, "p/app/index.html"); !ok || !strings.Contains(string(listing), ">review</a>") {
		t.Fatalf("the index report replaced the Project listing: %s", listing)
	}
}

func TestEncryptedArtifactsNeverReachTheSite(t *testing.T) {
	w := newArtifactWorld(t)
	w.setStore(t, "--encryption-recipient", w.identity.Recipient().String(), "--encryption-identity-from", "fake://team/apps#AGE", "--encrypt-by-default")
	if check := w.do(t, "artifact", "store", "check", "--json").Success(t); !decode[bool](t, check, "ready") {
		t.Fatalf("store check: %+v", check.Data)
	}
	const marker = "plaintext-validation-marker"
	writeFiles(t, w.h.Dir, map[string]string{"validation/summary.md": "# " + marker + "\n", "validation/cases/one.json": `{"case":"` + marker + `"}`})
	added := decode[app.Artifact](t, w.do(t, "artifact", "add", "validation", "--json").Success(t), "artifact")
	if added.State != "stored" || !added.Encrypted || added.URL != "" || added.Site != "" {
		t.Fatalf("encrypted artifact: %+v", added)
	}
	for _, key := range w.srv.Keys(blobBucket) {
		if strings.HasPrefix(key, ".ctxferry-probe/") {
			continue
		}
		data, _ := w.srv.Object(blobBucket, key)
		if !strings.HasPrefix(key, "blobs/age/") || strings.Contains(string(data), marker) || strings.Contains(string(data), "one.json") {
			t.Fatalf("blob %s is not opaque", key)
		}
	}
	for _, key := range w.srv.Keys(siteBucket) {
		if strings.HasPrefix(key, "r/") {
			t.Fatalf("an encrypted artifact reached the site: %s", key)
		}
	}
	// Another device has only R2 and the identity: pull decrypts and verifies.
	w.wipeCache(t)
	out := filepath.Join(t.TempDir(), "pulled")
	w.do(t, "artifact", "pull", "validation", "--to", out, "--json").Success(t)
	if got := readFile(t, filepath.Join(out, "cases", "one.json")); !strings.Contains(got, marker) {
		t.Fatalf("decrypted file: %q", got)
	}
	// --no-encrypt overrides the default and publishes the report.
	plain := decode[app.Artifact](t, w.do(t, "artifact", "add", "validation/summary.md", "--no-encrypt", "--json").Success(t), "artifact")
	if plain.Encrypted || plain.URL == "" {
		t.Fatalf("plain report: %+v", plain)
	}
	// Without the identity an encrypted artifact cannot be read.
	w.wipeCache(t)
	p := provider.Profile{Provider: "fake", Name: "team", Method: "machine"}
	w.fake.Entries[providertest.Reference{Profile: p, Locator: provider.Locator{ProjectID: "backend", Environment: "sandbox", Path: "/apps", Key: "AGE"}}] = "not-an-identity"
	failure(t, w.do(t, "artifact", "pull", "validation", "--to", filepath.Join(t.TempDir(), "denied"), "--json"), "encryption-unavailable")
}

func TestExecRecordsRunsAndCapturesArtifacts(t *testing.T) {
	w := newArtifactWorld(t)
	w.setStore(t)
	// A failing run is still recorded, and its results are collected.
	r := w.do(t, "exec", "--json", "--run", "--label", "nightly", "--collect", "out/**/*.json", "--", w.program, "write", "out/sub/result.json", `{"passed":3}`, "3")
	events := execEvents(t, r)
	result := events[len(events)-1]
	if r.ExitCode != 3 || result.ExitCode == nil || *result.ExitCode != 3 || result.RunID == "" || len(result.Warnings) != 0 ||
		len(result.Artifacts) != 1 || result.Artifacts[0].Name != "nightly-results" || result.Artifacts[0].State != "stored" {
		t.Fatalf("exec result: %+v", result)
	}
	runs := decode[[]app.Run](t, w.do(t, "run", "list", "--json").Success(t), "runs")
	if len(runs) != 1 || runs[0].ID != result.RunID || runs[0].Label != "nightly" || runs[0].ExitCode == nil || *runs[0].ExitCode != 3 {
		t.Fatalf("runs: %+v", runs)
	}
	w.do(t, "run", "note", result.RunID, "--summary", "3 cases pass", "--json").Success(t)
	detail := decode[app.Artifact](t, w.do(t, "artifact", "inspect", "nightly-results", "--json").Success(t), "artifact")
	if detail.Run == nil || detail.Run.Summary != "3 cases pass" {
		t.Fatalf("artifact run: %+v", detail.Run)
	}

	// The captured trace holds the redacted output, never the secret.
	w.enableTrust(t, "--variant", "dev")
	r = w.do(t, "exec", "--variant", "dev", "--json", "--capture-output", "--label", "leaky", "--", w.program, "leak", "DATABASE_URL")
	events = execEvents(t, r)
	result = events[len(events)-1]
	if r.ExitCode != 5 || len(result.Artifacts) != 1 || result.Artifacts[0].Kind != "trace" {
		t.Fatalf("trace result: %+v", result)
	}
	w.wipeCache(t)
	trace := filepath.Join(t.TempDir(), "trace")
	w.do(t, "artifact", "pull", result.Artifacts[0].ID, "--to", trace, "--json").Success(t)
	if log := readFile(t, filepath.Join(trace, "output.log")); !strings.Contains(log, "[REDACTED]") || strings.Contains(log, dbPassword) {
		t.Fatalf("trace: %q", log)
	}

	// A fixture reaches the child as a temporary directory.
	r = w.do(t, "exec", "--json", "--artifact", "data=nightly-results", "--", w.program, "cat", "CTXFERRY_ARTIFACT_DATA", "out/sub/result.json")
	if got := execStdout(execEvents(t, r)); r.ExitCode != 0 || got != `{"passed":3}` {
		t.Fatalf("fixture: %d %q", r.ExitCode, got)
	}
	if runs := decode[[]app.Run](t, w.do(t, "run", "list", "--json").Success(t), "runs"); len(runs) != 2 {
		t.Fatalf("exec without --run recorded a run: %+v", runs)
	}
}

func TestArtifactUploadRetriesAndRetention(t *testing.T) {
	w := newArtifactWorld(t)
	writeFiles(t, w.h.Dir, map[string]string{"trace.log": "step 1\n", "notes.txt": "kept here\n", "result.json": "{}"})
	// Without a store, or with an unreachable one, the artifact waits in the
	// queue and add warns instead of failing.
	queued := w.do(t, "artifact", "add", "trace.log", "--kind", "trace", "--json").Success(t)
	if a := decode[app.Artifact](t, queued, "artifact"); a.State != "queued" || !strings.Contains(decode[string](t, queued, "warning"), "artifact-store-missing") {
		t.Fatalf("queued: %+v", queued.Data)
	}
	w.setStore(t)
	w.srv.FailPut = true
	local := decode[app.Artifact](t, w.do(t, "artifact", "add", "notes.txt", "--local", "--json").Success(t), "artifact")
	if local.State != "local" {
		t.Fatalf("local: %+v", local)
	}
	if failed := w.do(t, "artifact", "push", "--json").Success(t); len(decode[[]json.RawMessage](t, failed, "failed")) != 1 {
		t.Fatalf("push while failing: %+v", failed.Data)
	}
	w.srv.FailPut = false
	pushed := decode[[]app.Artifact](t, w.do(t, "artifact", "push", "--json").Success(t), "stored")
	if len(pushed) != 1 || pushed[0].Name != "trace" {
		t.Fatalf("push: %+v", pushed)
	}
	// Local artifacts upload only on request.
	if list := decode[[]app.Artifact](t, w.do(t, "artifact", "list", "--name", "notes", "--json").Success(t), "artifacts"); list[0].State != "local" {
		t.Fatalf("local artifact uploaded: %+v", list)
	}
	w.do(t, "artifact", "push", "notes", "--json").Success(t)

	// Prune previews, then deletes exactly the previewed traces.
	time.Sleep(10 * time.Millisecond)
	preview := w.do(t, "artifact", "prune", "--older-than", "1ms", "--json").Success(t)
	token := decode[string](t, preview, "preview")
	if got := decode[[]app.Artifact](t, preview, "artifacts"); len(got) != 1 || got[0].Name != "trace" {
		t.Fatalf("prune preview: %+v", got)
	}
	w.do(t, "artifact", "prune", "--older-than", "1ms", "--preview", token, "--json").Success(t)
	failure(t, w.do(t, "artifact", "inspect", "trace", "--json"), "artifact-not-found")

	// gc keeps unreferenced blobs through the grace period, then deletes them.
	before := len(w.srv.Keys(blobBucket))
	if gc := w.do(t, "artifact", "gc", "--json").Success(t); decode[int](t, gc, "blobs") != 0 || decode[int](t, gc, "kept") == 0 {
		t.Fatalf("gc within grace: %+v", gc.Data)
	}
	for _, key := range w.srv.Keys(blobBucket) {
		w.srv.Age(blobBucket, key, 8*24*time.Hour)
	}
	if gc := w.do(t, "artifact", "gc", "--dry-run", "--json").Success(t); decode[int](t, gc, "blobs") == 0 || len(w.srv.Keys(blobBucket)) != before {
		t.Fatalf("gc dry run: %+v", gc.Data)
	}
	w.do(t, "artifact", "gc", "--json").Success(t)
	w.wipeCache(t)
	out := filepath.Join(t.TempDir(), "notes")
	w.do(t, "artifact", "pull", "notes", "--to", out, "--json").Success(t)
	if got := readFile(t, filepath.Join(out, "notes.txt")); got != "kept here\n" {
		t.Fatalf("gc removed a live blob: %q", got)
	}
}

// TestArtifactCacheLimitsHoldForLargeBundles pulls a bundle larger than the
// cache and leaves no pins behind when a capture does not fit.
func TestArtifactCacheLimitsHoldForLargeBundles(t *testing.T) {
	w := newArtifactWorld(t)
	w.setStore(t)
	a, b := strings.Repeat("a", 4000), strings.Repeat("b", 4000)
	writeFiles(t, w.h.Dir, map[string]string{"big/a.bin": a, "big/b.bin": b})
	if added := decode[app.Artifact](t, w.do(t, "artifact", "add", "big", "--json").Success(t), "artifact"); added.State != "stored" {
		t.Fatalf("add: %+v", added)
	}
	w.wipeCache(t)
	t.Setenv("CTXFERRY_ARTIFACT_CACHE_BYTES", "6000")
	pulled := filepath.Join(t.TempDir(), "big")
	w.do(t, "artifact", "pull", "big", "--to", pulled, "--json").Success(t)
	if readFile(t, filepath.Join(pulled, "a.bin")) != a || readFile(t, filepath.Join(pulled, "b.bin")) != b {
		t.Fatal("pulled bundle differs")
	}

	writeFiles(t, w.h.Dir, map[string]string{"huge/a.bin": strings.Repeat("c", 3000), "huge/b.bin": strings.Repeat("d", 7000)})
	failure(t, w.do(t, "artifact", "add", "huge", "--json"), "artifact-cache-full")
	db, err := sql.Open("sqlite", filepath.Join(w.h.DataDir, "workspaces", "default", "catalog.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var pins int
	if err := db.QueryRow("SELECT count(*) FROM artifact_pins").Scan(&pins); err != nil || pins != 0 {
		t.Fatalf("pins left by a failed capture: %d %v", pins, err)
	}
}

// TestExecRunKeepsStartingSourceAndLongLabels records the checkout the run
// started from, and fits suffixed artifact names under 63 characters.
func TestExecRunKeepsStartingSourceAndLongLabels(t *testing.T) {
	w := newArtifactWorld(t)
	w.setStore(t)
	writeFiles(t, w.h.Dir, map[string]string{"tracked.txt": "before"})
	git(t, w.h, "add", "tracked.txt")
	git(t, w.h, "commit", "-m", "tracked")
	head := git(t, w.h, "rev-parse", "HEAD")
	label := strings.Repeat("l", 70)
	r := w.do(t, "exec", "--json", "--run", "--label", label, "--capture-output", "--collect", "tracked.txt", "--", w.program, "write", "tracked.txt", "after", "0")
	events := execEvents(t, r)
	result := events[len(events)-1]
	if r.ExitCode != 0 || len(result.Warnings) != 0 || len(result.Artifacts) != 2 ||
		result.Artifacts[0].Name != strings.Repeat("l", 56)+"-output" || result.Artifacts[1].Name != strings.Repeat("l", 55)+"-results" {
		t.Fatalf("exec result: %+v", result)
	}
	runs := decode[[]app.Run](t, w.do(t, "run", "list", "--json").Success(t), "runs")
	if len(runs) != 1 || runs[0].Revision != head || runs[0].Dirty {
		t.Fatalf("the run should describe the clean checkout it started from: %+v", runs)
	}
}

func TestArtifactsWithCredentialsAreNotUploaded(t *testing.T) {
	w := newArtifactWorld(t)
	w.setStore(t)
	token := "ghp_" + strings.Repeat("a1B2", 9)
	writeFiles(t, w.h.Dir, map[string]string{
		"report/index.md": "# Report\n\npassword: see the vault\n",
		"report/.env":     "DB_PASSWORD=hunter2\n",
		"big.env":         "DB_PASSWORD=hunter2\n" + strings.Repeat("# padding\n", 200000),
		"leak.md":         "# Leak\n\nused " + token + "\n",
	})
	// Dotfiles in a directory stay out; a field name in a report is listed.
	added := w.do(t, "artifact", "add", "report", "--json").Success(t)
	a := decode[app.Artifact](t, added, "artifact")
	omitted, findings := decode[[]string](t, added, "omitted"), decode[[]app.ArtifactFinding](t, added, "findings")
	if a.State != "stored" || a.Tree.Files != 1 || len(omitted) != 1 || omitted[0] != ".env" || len(findings) != 1 || findings[0].Path != "index.md" {
		t.Fatalf("report: %+v omitted %v findings %+v", a, omitted, findings)
	}
	blobs := len(w.srv.Keys(blobBucket))
	for _, args := range [][]string{{"leak.md"}, {"report", "--include-hidden"}, {"report/.env"}, {"big.env"}} {
		r := w.do(t, append([]string{"artifact", "add", "--json"}, args...)...)
		failure(t, r, "secret-detected")
		if strings.Contains(r.Stdout+r.Stderr, token) || strings.Contains(r.Stdout+r.Stderr, "hunter2") {
			t.Fatalf("the refusal shows the secret: %+v", r)
		}
	}
	if got := len(w.srv.Keys(blobBucket)); got != blobs {
		t.Fatalf("a refused capture uploaded %d objects", got-blobs)
	}
	err := filepath.WalkDir(w.h.DataDir, func(file string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		if body := readFile(t, file); strings.Contains(body, token) || strings.Contains(body, "hunter2") {
			t.Errorf("a refused capture left the secret in %s", file)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if list := decode[[]app.Artifact](t, w.do(t, "artifact", "list", "--json").Success(t), "artifacts"); len(list) != 1 {
		t.Fatalf("a refused capture was recorded: %+v", list)
	}
	accepted := w.do(t, "artifact", "add", "leak.md", "--accept-file", "leak.md", "--json").Success(t)
	if a := decode[app.Artifact](t, accepted, "artifact"); a.State != "stored" {
		t.Fatalf("accepted: %+v", a)
	}

	// exec keeps the evidence here instead of losing or uploading it.
	blobs = len(w.srv.Keys(blobBucket))
	r := w.do(t, "exec", "--json", "--label", "leaky", "--collect", "out/*", "--", w.program, "write", "out/log.txt", token, "0")
	events := execEvents(t, r)
	result := events[len(events)-1]
	if r.ExitCode != 0 || len(result.Artifacts) != 1 || result.Artifacts[0].State != "local" || len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "out/log.txt") {
		t.Fatalf("exec capture: %+v", result)
	}
	if got := len(w.srv.Keys(blobBucket)); got != blobs {
		t.Fatal("a flagged capture was uploaded")
	}
	_, push, _ := strings.Cut(result.Warnings[0], "run ctxferry ")
	w.do(t, append(strings.Fields(push), "--json")...).Success(t)
	if a := decode[app.Artifact](t, w.do(t, "artifact", "inspect", "leaky-results", "--json").Success(t), "artifact"); a.State != "stored" {
		t.Fatalf("pushed after review: %+v", a)
	}
}
