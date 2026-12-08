package tests

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/objectstore"
	"github.com/whynpc9/CtxFerry/internal/objectstore/objecttest"
	"github.com/whynpc9/CtxFerry/internal/provider/providertest"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

const bitwardenItem = "32f7cf3b-cb32-4944-8eeb-17d088b5a588"

func buildBitwarden(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	name := "bw"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(dir, name), "./testdata/bw").CombinedOutput(); err != nil {
		t.Fatalf("build bw fixture: %v\n%s", err, out)
	}
	return dir
}

// unlockBitwarden gives a harness a Bitwarden session scoped to its device.
func unlockBitwarden(t *testing.T, h *testcli.Harness, bwDir string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(h.DataDir, "workspaces", "default", "catalog.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	var workspace, device string
	err = db.QueryRow("SELECT (SELECT id FROM workspace), (SELECT id FROM device)").Scan(&workspace, &device)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	h.ExtraEnv = append(h.ExtraEnv,
		"PATH="+strings.Join([]string{bwDir, filepath.Dir(binary), h.GitPath}, string(os.PathListSeparator)),
		"BITWARDENCLI_APPDATA_DIR="+t.TempDir(), "BW_CLEANEXIT=1", "CTXFERRY_BITWARDEN_PROFILE=team", "BW_SESSION="+providertest.SyntheticSession,
		"CTXFERRY_BITWARDEN_WORKSPACE_ID="+workspace, "CTXFERRY_BITWARDEN_DEVICE_ID="+device)
}

// TestArtifactsFollowTheWorkspaceToAnotherDevice syncs artifact records
// through Git and their bytes through R2, in both directions.
func TestArtifactsFollowTheWorkspaceToAnotherDevice(t *testing.T) {
	srv := objecttest.New(blobBucket, siteBucket)
	defer srv.Close()
	// The fake bw serves one entry; it is both halves of the R2 key here.
	srv.Credentials = objectstore.Credentials{AccessKeyID: bitwardenValue, SecretAccessKey: bitwardenValue}
	srv.EdgeBucket, srv.EdgeProtected = siteBucket, true
	bwDir := buildBitwarden(t)

	var metadata atomic.Value
	metadata.Store(privateMetadata)
	a, remote := syncHarness(t, &metadata)
	unlockBitwarden(t, a, bwDir)
	a.Run(t, "provider", "add", "team", "--provider", "bitwarden", "--method", "personal", "--json").Success(t)
	a.Run(t, "artifact", "store", "set", "--endpoint", srv.API.URL, "--bucket", blobBucket,
		"--access-key-id-from", "bitwarden://team/"+bitwardenItem, "--secret-access-key-from", "bitwarden://team/"+bitwardenItem,
		"--site-bucket", siteBucket, "--site-url", srv.Edge.URL+"/", "--json").Success(t)
	enableSync(t, a)
	a.Run(t, "sync", "init", "--preview", previewSync(t, a), "--json").Success(t)
	b := joinDevice(t, a, true)
	unlockBitwarden(t, b, bwDir)
	b.Run(t, "sync", "--json").Success(t)

	writeFiles(t, a.Dir, map[string]string{"review/index.md": "# Review\n", "review/data.csv": "a,b\n1,2\n", "scratch.txt": "device only\n"})
	report := decode[app.Artifact](t, a.Run(t, "artifact", "add", "review", "--kind", "report", "--json").Success(t), "artifact")
	if report.State != "stored" || report.URL == "" {
		t.Fatalf("report: %+v", report)
	}
	a.Run(t, "artifact", "add", "scratch.txt", "--local", "--json").Success(t)
	a.Run(t, "sync", "--json").Success(t)
	b.Run(t, "sync", "--json").Success(t)

	// Git carries the record, never the bytes or the R2 key.
	tree := git(t, a, "--git-dir", remote, "ls-tree", "-r", "--name-only", "ctxferry-v1")
	for path := range strings.SplitSeq(strings.TrimSpace(tree), "\n") {
		data := git(t, a, "--git-dir", remote, "show", "ctxferry-v1:"+path)
		for _, forbidden := range []string{"a,b\n1,2", "device only", bitwardenValue} {
			if strings.Contains(data, forbidden) {
				t.Fatalf("published %s includes %q", path, forbidden)
			}
		}
	}

	list := decode[[]app.Artifact](t, b.Run(t, "artifact", "list", "--project", "checkout", "--json").Success(t), "artifacts")
	if len(list) != 1 || list[0].ID != report.ID || list[0].State != "stored" || list[0].URL != report.URL {
		t.Fatalf("B's artifacts: %+v", list)
	}
	pulled := filepath.Join(t.TempDir(), "review")
	b.Run(t, "artifact", "pull", "review", "--project", "checkout", "--to", pulled, "--json").Success(t)
	if got := readFile(t, filepath.Join(pulled, "data.csv")); got != "a,b\n1,2\n" {
		t.Fatalf("pulled on B: %q", got)
	}

	// B queues a result for the next sync, which uploads before it publishes.
	b.Run(t, "project", "bind", b.Dir, "--project", "checkout", "--json").Success(t)
	writeFiles(t, b.Dir, map[string]string{"bench.json": `{"p50":12}`})
	queued := decode[app.Artifact](t, b.Run(t, "artifact", "add", "bench.json", "--no-wait", "--json").Success(t), "artifact")
	if queued.State != "queued" {
		t.Fatalf("no-wait: %+v", queued)
	}
	b.Run(t, "sync", "--json").Success(t)
	a.Run(t, "sync", "--json").Success(t)
	bench := filepath.Join(t.TempDir(), "bench")
	a.Run(t, "artifact", "pull", "bench", "--to", bench, "--json").Success(t)
	if got := readFile(t, filepath.Join(bench, "bench.json")); got != `{"p50":12}` {
		t.Fatalf("pulled on A: %q", got)
	}

	// gc syncs before it builds the reference set.
	gc := b.Run(t, "artifact", "gc", "--dry-run", "--json").Success(t)
	if decode[int](t, gc, "blobs") != 0 {
		t.Fatalf("gc found garbage in live artifacts: %+v", gc.Data)
	}
}
