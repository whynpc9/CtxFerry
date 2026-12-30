package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/provider/providertest"
)

// screen collects what the watcher prints.
type screen struct {
	mu   sync.Mutex
	text strings.Builder
	read int
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(p)
}

// expect waits for want in the output that followed the last match.
func (s *screen) expect(t *testing.T, want string) string {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		s.mu.Lock()
		rest := s.text.String()[s.read:]
		if i := strings.Index(rest, want); i >= 0 {
			s.read += i + len(want)
			s.mu.Unlock()
			return rest[:i+len(want)]
		}
		s.mu.Unlock()
		if time.Now().After(end) {
			t.Fatalf("no %q in %q", want, rest)
		}
	}
}

type watchWorld struct {
	t        *testing.T
	data     string
	services Services
	keys     chan keyPress
	screen   *screen
	ended    chan error
}

func (w *watchWorld) run(args ...string) (int, string) {
	var out, diagnostics strings.Builder
	code := RunWithServices(w.t.Context(), append([]string{"--data-dir", w.data}, args...), &out, &diagnostics, w.services)
	return code, out.String() + diagnostics.String()
}

func (w *watchWorld) must(args ...string) string {
	w.t.Helper()
	code, out := w.run(args...)
	if code != 0 {
		w.t.Fatalf("%v: %d %s", args, code, out)
	}
	return out
}

// press sends a key as if it was pressed well after the request appeared.
func (w *watchWorld) press(key byte) { w.keys <- keyPress{key, time.Now().Add(watchArm)} }

// exec starts a command that needs approval and returns its final output.
func (w *watchWorld) exec(extra ...string) <-chan string {
	done := make(chan string, 1)
	go func() {
		_, out := w.run(append([]string{"exec", "--json", "--", os.Args[0], "-test.run=^$"}, extra...)...)
		done <- out
	}()
	return done
}

// newWatchWorld has one Project whose env needs a confirm-each-run secret,
// and a running watcher.
func newWatchWorld(t *testing.T) *watchWorld {
	t.Helper()
	for _, name := range app.AgentVariables() {
		if value, ok := os.LookupEnv(name); ok {
			t.Setenv(name, value) // Restores it after the test.
			os.Unsetenv(name)
		}
	}
	profile := provider.Profile{Provider: "fake", Name: "team", Method: "machine"}
	fake := &providertest.Fake{
		Entries: map[providertest.Reference]string{{Profile: profile, Locator: provider.Locator{ProjectID: "backend", Environment: "dev", Path: "/", Key: "API_KEY"}}: "synthetic-value"},
		Methods: []provider.MethodCapabilities{{Method: "machine", MachineAuth: true}},
	}
	w := &watchWorld{t: t, data: t.TempDir(), keys: make(chan keyPress), screen: &screen{}, ended: make(chan error, 1),
		services: Services{ApprovalWait: 10 * time.Second, Providers: provider.Services{
			Adapters: map[string]provider.Adapter{"fake": fake}, Credentials: &providertest.MemoryStore{}}}}
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"init"},
		{"project", "bind", "--slug", "demo"},
		{"provider", "add", "team", "--provider", "fake", "--method", "machine", "--backend-project", "backend", "--environment", "dev"},
		{"provider", "login", "team"},
		{"secret", "bind", "api", "--from", "fake://team/#API_KEY", "--confirm-each-run"},
		{"env", "set", "API_KEY", "{{secret.api}}"},
	} {
		w.must(args...)
	}
	return w
}

func (w *watchWorld) watch() {
	ctx, cancel := context.WithCancel(w.t.Context())
	watcher := &trustWatcher{app: app.App{DataDir: w.data, Surface: "watch"}, out: w.screen, keys: w.keys,
		notify: func(app.TrustEvent) {}, problems: make(chan string)}
	stopped := make(chan struct{})
	go func() { defer close(stopped); w.ended <- watcher.run(ctx) }()
	w.t.Cleanup(func() { cancel(); <-stopped })
	w.screen.expect(w.t, "Watching approval requests")
}

func (w *watchWorld) decisions() []string {
	w.t.Helper()
	var out struct{ Data app.TrustLog }
	if err := json.Unmarshal([]byte(w.must("trust", "log", "--json")), &out); err != nil {
		w.t.Fatal(err)
	}
	got := []string{}
	for _, d := range out.Data.Decisions {
		got = append(got, d.Decision+" "+d.Via)
	}
	return got
}

func TestWatcherAnswersAWaitingCommand(t *testing.T) {
	w := newWatchWorld(t)
	w.watch()
	done := w.exec()
	shown := w.screen.expect(t, "[s] skip")
	for _, want := range []string{"\a", "demo: enable secret delivery on this device?", "Env API_KEY = {{secret.api}}", "Secret api (", "Via fake/team (machine), backend:dev/#API_KEY"} {
		if !strings.Contains(shown, want) {
			t.Fatalf("review lacks %q: %s", want, shown)
		}
	}
	// Enabling takes a second, different key.
	w.press('e')
	w.screen.expect(t, "go back")
	w.press('e')
	w.screen.expect(t, "Not enabled.")
	if got := w.decisions(); len(got) != 0 {
		t.Fatalf("one key enabled trust: %v", got)
	}
	w.press('1') // Means nothing here.
	w.press('e')
	w.screen.expect(t, "go back")
	w.press('y')
	w.screen.expect(t, "Enabled.")

	// The same command goes on to its next question, then runs.
	shown = w.screen.expect(t, "[s] skip")
	for _, want := range []string{"demo: run a command with confirm-each-run secrets?", "-test.run=^$", "Directory: ", "Secret api via fake/team (machine)"} {
		if !strings.Contains(shown, want) {
			t.Fatalf("request lacks %q: %s", want, shown)
		}
	}
	w.press('1')
	w.screen.expect(t, "Approved once.")
	if out := <-done; !strings.Contains(out, `"origin":"child","exitCode":0`) {
		t.Fatalf("approved command did not run: %s", out)
	}
	if got := w.decisions(); !slices.Equal(got, []string{"once watch", "enable watch"}) {
		t.Fatal(got)
	}
	w.keys <- keyPress{'q', time.Now()}
	if err := <-w.ended; err != nil {
		t.Fatal(err)
	}
	// Without a watcher the next run fails at once.
	started := time.Now()
	if out := <-w.exec(); !strings.Contains(out, "approval-required") || time.Since(started) > 5*time.Second {
		t.Fatalf("exec waited %s without a watcher: %s", time.Since(started), out)
	}
}

func TestWatcherKeys(t *testing.T) {
	w := newWatchWorld(t)
	_, out := w.run("trust", "preview", "--json")
	var preview struct{ Data struct{ Preview string } }
	if err := json.Unmarshal([]byte(out), &preview); err != nil {
		t.Fatal(err)
	}
	w.must("trust", "enable", "--preview", preview.Data.Preview)
	w.watch()

	// Typing that was under way when the request appeared answers nothing.
	denied := w.exec("denied")
	w.screen.expect(t, "[s] skip")
	w.keys <- keyPress{'1', time.Now()}
	w.press('x')
	w.press('n')
	w.screen.expect(t, "Denied.")
	if out := <-denied; !strings.Contains(out, "approval-denied") {
		t.Fatalf("denied command: %s", out)
	}
	if got := w.decisions(); !slices.Equal(got, []string{"deny watch", "enable cli"}) {
		t.Fatalf("an early key counted: %v", got)
	}

	// Another surface may answer first.
	other := w.exec("elsewhere")
	w.screen.expect(t, "elsewhere")
	w.screen.expect(t, "[s] skip")
	var pending struct{ Data app.PendingTrust }
	if err := json.Unmarshal([]byte(w.must("trust", "pending", "--json")), &pending); err != nil || len(pending.Data.Leases) != 1 {
		t.Fatal(pending, err)
	}
	w.must("trust", "grant", pending.Data.Leases[0].Token)
	w.screen.expect(t, "Already approved once via cli.")
	if out := <-other; !strings.Contains(out, `"exitCode":0`) {
		t.Fatalf("command approved elsewhere: %s", out)
	}

	// A skipped request returns only when its command asks again.
	w.services.ApprovalWait = 500 * time.Millisecond
	skipped := w.exec("skipped")
	w.screen.expect(t, "[s] skip")
	w.press('s')
	w.screen.expect(t, "Skipped.")
	if out := <-skipped; !strings.Contains(out, "nobody answered in ctxferry trust watch within 0.5 seconds") {
		t.Fatalf("skipped command: %s", out)
	}
	w.services.ApprovalWait = 10 * time.Second
	again, more := w.exec("skipped"), w.exec("more")
	w.screen.expect(t, "[s] skip")
	w.press('2')
	w.screen.expect(t, "for 15 minutes.")
	// The time-limited grant covers the other command too.
	for _, done := range []<-chan string{again, more} {
		if out := <-done; !strings.Contains(out, `"exitCode":0`) {
			t.Fatalf("command under a grant: %s", out)
		}
	}
}

func TestReadKeys(t *testing.T) {
	long := strings.Repeat("x", 256)
	const pause = "" // A second without input.
	for name, test := range map[string]struct {
		input []string
		want  string
	}{
		"single keys":                      {[]string{"1", pause, "n", pause, "\x1b", pause, "y", pause}, "1n\x1by"},
		"last key when the terminal goes":  {[]string{"1", pause, "n"}, "1"},
		"text in one read":                 {[]string{"12\n"}, ""},
		"tail of a long paste":             {[]string{long, "1"}, ""},
		"head of a paste":                  {[]string{"1", long}, ""},
		"special keys":                     {[]string{"\x1b[1;5C", pause, "\x1bOP", pause, "\x1b", "1"}, ""},
		"marked paste":                     {[]string{"\x1b[200~1\x1b[201~", pause, "n", pause}, "n"},
		"slow marked paste":                {[]string{"\x1b[200~" + long, pause, "1", pause, "\x1b[201~", pause, "n", pause}, "n"},
		"split markers":                    {[]string{"\x1b[20", "0~", pause, "1", pause, "\x1b[201", "~", pause, "n", pause}, "n"},
		"marker of one last byte":          {[]string{"\x1b[200~1\x1b[201", pause, "~", pause}, ""},
		"interrupt":                        {[]string{"\x03"}, "\x03"},
		"interrupt in text":                {[]string{"ls\x03"}, "\x03"},
		"interrupt in an unfinished paste": {[]string{"\x1b[200~x", pause, "\x03"}, "\x03"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				in, terminal := io.Pipe()
				keys := make(chan keyPress, 16)
				go readKeys(in, keys)
				for _, text := range test.input {
					if text == pause {
						time.Sleep(time.Second)
					} else if _, err := terminal.Write([]byte(text)); err != nil {
						t.Fatal(err)
					}
				}
				terminal.Close()
				got := ""
				for k := range keys {
					got += string(k.key)
				}
				if got != test.want {
					t.Fatalf("got %q, want %q", got, test.want)
				}
			})
		})
	}
}

func TestMisleadingTextIsQuoted(t *testing.T) {
	for text, quoted := range map[string]bool{
		"/srv/app": false, "日本語 👩\u200d💻": false,
		"a\nb": true, "safe\u202etxt.sh": true, "a\u2066b": true, "zero\u200bwidth": true, "a\u2028b": true,
	} {
		if got := oneLine(text); (got != text) != quoted {
			t.Errorf("oneLine(%q) = %q", text, got)
		}
	}
}
