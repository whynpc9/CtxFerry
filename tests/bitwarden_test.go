package tests

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/cli"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/provider/bitwarden"
	"github.com/whynpc9/CtxFerry/internal/provider/providertest"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

func TestBitwardenScopedSession(t *testing.T) {
	var metadata atomic.Value
	metadata.Store(privateMetadata)
	h, remote := syncHarness(t, &metadata)
	git(t, h, "init")
	git(t, h, "commit", "--allow-empty", "-m", "Source checkout")
	bwDir := t.TempDir()
	name := "bw"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(bwDir, name), "./testdata/bw").CombinedOutput(); err != nil {
		t.Fatalf("build bw fixture: %v\n%s", err, out)
	}
	program := installChild(t, h.Dir, childFixture(t))

	init := h.Run(t, "init", "--json").Success(t)
	workspace, device := field(t, init, "workspace"), field(t, init, "device")
	h.ExtraEnv = append(h.ExtraEnv,
		"PATH="+strings.Join([]string{bwDir, filepath.Dir(binary), h.GitPath}, string(os.PathListSeparator)),
		"BITWARDENCLI_APPDATA_DIR="+t.TempDir(), "BW_PASSWORD="+providertest.SyntheticSession+"-master",
		"BW_CLEANEXIT=1", "CTXFERRY_BITWARDEN_PROFILE=team", "BW_SESSION="+providertest.SyntheticSession,
	)
	base := append([]string(nil), h.ExtraEnv...)
	bind(t, h, "--slug", "checkout")
	h.Run(t, "provider", "add", "team", "--provider", bitwarden.Name, "--method", bitwarden.Method, "--json").Success(t)
	h.Run(t, "profile", "create", "dev", "--json").Success(t)
	bindItem := func(alias, id string) testcli.Result {
		return h.Run(t, "secret", "bind", alias, "--from", "bitwarden://team/"+id, "--json")
	}
	failure(t, bindItem("fuzzy", "similar-item"), "invalid-secret-source")
	const itemID = "32f7cf3b-cb32-4944-8eeb-17d088b5a588"
	binding := field(t, bindItem("primary-db", itemID).Success(t), "binding")
	h.Run(t, "profile", "env", "set", "DATABASE_URL", "{{secret.primary-db}}", "--profile", "dev", "--json").Success(t)

	status := func(wantCode string, unlocked bool, validity string) map[string]any {
		t.Helper()
		r := h.Run(t, "secret", "status", "primary-db", "--profile=dev", "--json")
		assertNoBitwardenValues(t, r.Stdout+r.Stderr)
		if strings.Contains(r.Stdout+r.Stderr, "fixture@example.invalid") {
			t.Fatal("raw bw metadata escaped into status")
		}
		facts := secretStatusFacts(t, r, wantCode)
		evidence, ok := facts["authentication"].(map[string]any)
		if !ok || evidence["loggedIn"] != true || evidence["unlocked"] != unlocked || evidence["sessionValidity"] != validity ||
			evidence["expiresAt"] != nil || facts["authenticated"] != unlocked {
			t.Fatalf("unexpected Bitwarden login, unlock or session evidence: %+v", facts)
		}
		return facts
	}

	// An ambient BW_SESSION or a launcher scoped to a different device does
	// not unlock this binding, even though bw has a logged-in local account.
	status("authentication-required", false, "absent")
	h.ExtraEnv = append(append([]string(nil), base...), "CTXFERRY_BITWARDEN_WORKSPACE_ID="+workspace, "CTXFERRY_BITWARDEN_DEVICE_ID=another-device")
	status("authentication-required", false, "absent")

	h.ExtraEnv = append(append([]string(nil), base...), "CTXFERRY_BITWARDEN_WORKSPACE_ID="+workspace, "CTXFERRY_BITWARDEN_DEVICE_ID="+device,
		"BW_SESSION=stale-"+providertest.SyntheticSession)
	status("authentication-required", false, "invalid")
	h.ExtraEnv = h.ExtraEnv[:len(h.ExtraEnv)-1]
	if facts := status("", true, "valid"); facts["entryRetrievable"] != true {
		t.Fatal("the exact cached item was not available")
	}

	// Exercise explicit adoption with a synthetic OS credential store.
	t.Setenv("PATH", bwDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BITWARDENCLI_APPDATA_DIR", t.TempDir())
	t.Setenv("CTXFERRY_BITWARDEN_PROFILE", "team")
	t.Setenv("BW_SESSION", providertest.SyntheticSession)
	w := &execWorld{h: h, services: cli.Services{Providers: provider.Services{
		Credentials: &providertest.MemoryStore{}, Adapters: map[string]provider.Adapter{bitwarden.Name: bitwarden.New()},
	}}}
	w.run(t, "provider", "login", "team", "--json").Success(t)
	t.Setenv("BW_SESSION", "")
	adopted := w.run(t, "secret", "status", "primary-db", "--profile=dev", "--json")
	if facts := secretStatusFacts(t, adopted, ""); facts["entryRetrievable"] != true {
		t.Fatal("the adopted key was not usable from the device credential store")
	}

	preview := h.Run(t, "trust", "preview", "--profile=dev", "--json").Success(t)
	var token string
	if err := json.Unmarshal(preview.Data["preview"], &token); err != nil || token == "" {
		t.Fatal("execution trust preview did not return a token")
	}
	h.Run(t, "trust", "enable", "--profile=dev", "--preview", token, "--json").Success(t)
	run := h.Run(t, "exec", "--profile=dev", "--json", "--", program, "credentials", "DATABASE_URL")
	assertNoBitwardenValues(t, run.Stdout+run.Stderr)
	if got := execReport(t, run); got.Digests["DATABASE_URL"] != sha(bitwardenValue) {
		t.Fatalf("child environment: %+v", got)
	}

	bindItem("missing-db", "32f7cf3b-cb32-4944-8eeb-17d088b5a589").Success(t)
	missing := h.Run(t, "secret", "status", "missing-db", "--profile=dev", "--json")
	if facts := secretStatusFacts(t, missing, "secret-unavailable"); facts["entryRetrievable"] != false {
		t.Fatal("a missing cached item must be unavailable while session remains valid")
	}

	enableSync(t, h)
	h.Run(t, "sync", "init", "--preview", previewSync(t, h), "--json").Success(t)
	published := git(t, h, "--git-dir", remote, "show", "ctxferry-v1:records/"+binding[:2]+"/"+binding+".json")
	if !strings.Contains(published, itemID) {
		t.Fatal("published binding lost its item reference")
	}
	assertNoBitwardenValues(t, published)
}

const bitwardenValue = "ctxferry-synthetic-entry-value"

func assertNoBitwardenValues(t *testing.T, output string) {
	t.Helper()
	if strings.Contains(output, bitwardenValue) || strings.Contains(output, providertest.SyntheticSession) {
		t.Fatal("a provider value or session escaped into output")
	}
}

// secretStatusFacts returns the single secret's status from secret status.
func secretStatusFacts(t *testing.T, r testcli.Result, code string) map[string]any {
	t.Helper()
	var wire struct {
		Data  struct{ Secrets []map[string]any }
		Error struct {
			Details struct{ Secrets []map[string]any }
		}
	}
	if code == "" {
		r.Success(t)
	} else {
		failure(t, r, code)
	}
	if err := json.Unmarshal([]byte(r.Stdout), &wire); err != nil {
		t.Fatal(err)
	}
	secrets := wire.Data.Secrets
	if code != "" {
		secrets = wire.Error.Details.Secrets
	}
	if len(secrets) != 1 {
		t.Fatalf("expected one secret: %s", r.Stdout)
	}
	return secrets[0]
}
