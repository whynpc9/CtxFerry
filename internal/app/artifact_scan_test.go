package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var fakeToken = "ghp_" + strings.Repeat("a1B2", 9)

func scanWrites(path string, chunks ...string) []ArtifactFinding {
	s := &credentialScanner{path: path}
	for _, c := range chunks {
		_, _ = s.Write([]byte(c))
	}
	return s.findings()
}

func TestCredentialScanner(t *testing.T) {
	pad := strings.Repeat("line of output\n", 4000)
	for name, c := range map[string]struct {
		chunks []string
		want   string
	}{
		"token":                  {[]string{"x " + fakeToken + "\n"}, "credential-like-token"},
		"token across writes":    {[]string{pad + fakeToken[:9], fakeToken[9:] + "\n" + pad}, "credential-like-token"},
		"key across writes":      {[]string{pad + "-----BEGIN OPENSSH PRI", "VATE KEY-----\n"}, "private-key"},
		"field":                  {[]string{"DB_PASSWORD=hunter2\n"}, "credential-like-field"},
		"field after a BOM":      {[]string{"\ufeffDB_PASSWORD=hunter2\n"}, "credential-like-field"},
		"binary is not read":     {[]string{"\x00\x01" + fakeToken}, ""},
		"plain text":             {[]string{pad, pad}, ""},
		"word ending like a key": {[]string{"the task-runner-configuration-file\n"}, ""},
	} {
		got := scanWrites("f.log", c.chunks...)
		if c.want == "" && len(got) > 0 || c.want != "" && (len(got) != 1 || got[0].Type != c.want) {
			t.Errorf("%s: %+v, want %q", name, got, c.want)
		}
	}
	// A cut inside a word must not create a word boundary.
	word := "task-runner-configuration-file"
	s := &credentialScanner{}
	_, _ = s.Write([]byte(strings.Repeat("x", 100) + "ta" + word[2:] + strings.Repeat("y", scanOverlap-len(word)+2)))
	_, _ = s.Write([]byte("tail"))
	if got := s.findings(); len(got) != 0 {
		t.Errorf("false boundary: %+v", got)
	}
}

func TestCredentialScannerReadsLargeEnvFiles(t *testing.T) {
	chunk := strings.Repeat("# a comment line\n", 2000)
	pad := slices.Repeat([]string{chunk}, 2*scanFieldLimit/len(chunk))
	long := strings.Repeat("x", scanFieldLimit)
	for name, c := range map[string]struct {
		chunks []string
		want   []string
	}{
		"start":           {append([]string{"DB_PASSWORD=a\n"}, pad...), []string{"DB_PASSWORD"}},
		"end":             {append(slices.Clone(pad), "DB_PASSWORD=a\n"), []string{"DB_PASSWORD"}},
		"across writes":   {slices.Concat([]string{"DB_PASS"}, []string{"WORD=a\n"}, pad, []string{"API_"}, []string{"TOKEN=b"}), []string{"DB_PASSWORD", "API_TOKEN"}},
		"huge line":       {[]string{"DB_PASSWORD=" + long, long, "\nAPI_TOKEN=b\n"}, []string{"DB_PASSWORD", "API_TOKEN"}},
		"inside one line": {[]string{"NOTE=" + long, "API_TOKEN=b\n"}, nil},
	} {
		var got []string
		for _, f := range scanWrites(".env", c.chunks...) {
			got = append(got, f.Fields...)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestFieldFindingsBlockOnlyEnvFiles(t *testing.T) {
	for p, want := range map[string]bool{"report.md": false, "config.yaml": false, ".env": true, "a/.env.local": true, "prod.env": true} {
		if got := (ArtifactFinding{Path: p, Type: "credential-like-field"}).blocks(); got != want {
			t.Errorf("%s blocks = %v", p, got)
		}
	}
	if !(ArtifactFinding{Path: "report.md", Type: "private-key"}).blocks() {
		t.Error("a private key does not block")
	}
}

func TestHiddenFilesNeedAnExplicitName(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"out/a.txt", "out/.env", "out/.cache/b.txt", "out/.git/config", ".traces/c.txt"} {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	names := func(files []bundleFile) string {
		var b bytes.Buffer
		for _, f := range files {
			b.WriteString(f.rel + " ")
		}
		return strings.TrimSpace(b.String())
	}
	files, omitted, err := collectBundle(dir, []string{"out"}, false)
	if err != nil || names(files) != "a.txt" || !slices.Equal(omitted, []string{".cache/", ".env"}) {
		t.Fatalf("default: %s omitted %v %v", names(files), omitted, err)
	}
	if files, omitted, err = collectBundle(dir, []string{"out"}, true); err != nil || names(files) != ".cache/b.txt .env a.txt" || len(omitted) != 0 {
		t.Fatalf("hidden: %s omitted %v %v", names(files), omitted, err)
	}
	for _, input := range []string{".traces", "out/.env"} {
		if files, _, err = collectBundle(dir, []string{input}, false); err != nil || len(files) != 1 {
			t.Fatalf("%s given by name: %s %v", input, names(files), err)
		}
	}
	for glob, want := range map[string]string{"out/**": "out/a.txt", "**/*.txt": "out/a.txt", ".traces/*": ".traces/c.txt", "out/.cache/**": "out/.cache/b.txt", "**/.cache/*.txt": "out/.cache/b.txt", "**/*.none": "", "out/.env": "out/.env", "**/.env": "out/.env"} {
		files, omitted, err := collectFiles(dir, []string{glob})
		if err != nil || names(files) != want {
			t.Errorf("collect %s: %s omitted %v %v", glob, names(files), omitted, err)
		}
		if glob == "out/**" && !slices.Equal(omitted, []string{"out/.cache/", "out/.env"}) {
			t.Errorf("collect %s omitted %v", glob, omitted)
		}
		if glob == "**/*.none" && len(omitted) != 0 {
			t.Errorf("collect %s omitted %v", glob, omitted)
		}
	}
}

func TestCollectBoundsOmittedFiles(t *testing.T) {
	dir := t.TempDir()
	for i := range 20 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf(".f%02d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files, omitted, err := collectFiles(dir, []string{"**/*"})
	if err != nil || len(files) != 0 || len(omitted) != maxOmitted {
		t.Fatalf("collected %v omitted %v %v", files, omitted, err)
	}
	if got := someOf(omitted); got != ".f00, .f01, .f02 and more" {
		t.Fatal(got)
	}
}

func TestDeliveryCheck(t *testing.T) {
	entry := func(s string) DeliveryEntry { return DeliveryEntry{State: s} }
	make := func(skill, codexMD, claudeMD, hook, codexHook string) AgentDelivery {
		harness := func(name, md, hook string) HarnessDelivery {
			instructions, registered := entry(md), entry(hook)
			return HarnessDelivery{Name: name, Label: HarnessLabel(name), Detected: true, Instructions: &instructions, Hook: &registered}
		}
		return AgentDelivery{Skill: []DeliveryEntry{entry(skill)}, Harnesses: []HarnessDelivery{harness("claude-code", claudeMD, hook), harness("codex", codexMD, codexHook)}}
	}
	for _, c := range []struct {
		d        AgentDelivery
		onPath   bool
		status   string
		evidence string
	}{
		{make("installed", "present", "present", "missing", "missing"), true, "available", "Claude Code and Codex"},
		{make("installed", "missing", "missing", "present", "missing"), true, "available", "not Codex"},
		{make("installed", "missing", "missing", "missing", "present"), true, "available", "trusted in /hooks"},
		{make("installed", "missing", "missing", "missing", "missing"), true, "unavailable", "No instructions or hook"},
		{make("stale", "present", "missing", "missing", "missing"), true, "stale", "another CtxFerry version"},
		{make("missing", "present", "missing", "missing", "missing"), true, "unavailable", "Skill is missing"},
		{make("foreign", "present", "missing", "missing", "missing"), true, "unavailable", "Another ctxferry Skill"},
		{make("installed", "present", "missing", "unreadable", "missing"), true, "unknown", "could not be read"},
		{make("installed", "present", "missing", "missing", "missing"), false, "unavailable", "PATH"},
	} {
		if got := deliveryCheck(c.d, c.onPath); got.Status != c.status || !strings.Contains(got.Evidence, c.evidence) {
			t.Errorf("%+v: %+v, want %s %q", c.d, got, c.status, c.evidence)
		}
	}
}
