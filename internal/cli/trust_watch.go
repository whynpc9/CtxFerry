package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/whynpc9/CtxFerry/internal/app"
	"golang.org/x/term"
)

const trustWatchHelp = `Show approval requests as they arrive and answer them with one key.

Leave it open in a second terminal, a tmux or Rex pane, or an SSH session to
the machine the agent runs on. While it runs, exec and the shims wait up to 60
seconds for an answer, so an approved command continues without a retry.

Keys: 1 approves the command once, 2 and 3 approve any command with the same
secrets for 15 minutes or 1 hour, n denies, s skips and q quits. Enabling
secret delivery for a Project takes e, then y. Keys pressed before a request
appeared are ignored.

--on-request runs a shell command for each new request, for example to send a
notification. It receives CTXFERRY_REQUEST_KIND (command or trust), _PROJECT,
_SUMMARY, _TOKEN and, for a command, _ID.

--json writes one event per line for tools that show the requests themselves
and answer with trust grant, trust deny or trust enable. A request event
carries the same fields as trust pending, and appears again when its command
asks again. ready follows the requests that were already pending. resolved
names a request that is no longer pending, with the decision and its surface
when there was one. Ignore ping events and types you do not know.`

const (
	// watchRecent is how old a request may be for a person to be asked about
	// it. Older ones stay in trust pending.
	watchRecent = 10 * time.Minute
	// watchArm is how long a request is on screen before a key answers it, so
	// typing meant for something else does not.
	watchArm = 400 * time.Millisecond
)

func trustWatchCommand(ctx context.Context, invoke invoker, jsonOutput *bool, streamed func()) *cobra.Command {
	var hook string
	cmd := &cobra.Command{Use: "watch", Short: "Answer approval requests as they arrive", Long: trustWatchHelp, Args: cobra.NoArgs}
	cmd.Flags().StringVar(&hook, "on-request", "", "Shell command to run for each new request")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return invoke(func(a app.App) (any, error) {
			if *jsonOutput {
				streamed()
				notify := requestHook(ctx, hook, func(problem string) { fmt.Fprintln(cmd.ErrOrStderr(), problem) })
				return nil, streamTrust(ctx, a, cmd.OutOrStdout(), notify)
			}
			if err := requireHuman("trust watch"); err != nil {
				return nil, err
			}
			if cmd.InOrStdin() != os.Stdin || cmd.OutOrStdout() != os.Stdout || !terminals(os.Stdin, os.Stdout) {
				return nil, app.Fail("usage", "trust watch needs a terminal; tools can use trust watch --json")
			}
			// Keys arrive one by one and are not echoed.
			state, err := term.MakeRaw(int(os.Stdin.Fd()))
			if err != nil {
				return nil, app.Fail("usage", "trust watch could not read single keys from this terminal: "+err.Error())
			}
			defer term.Restore(int(os.Stdin.Fd()), state)
			defer markPastes(os.Stdout)()
			keys := make(chan keyPress)
			go readKeys(os.Stdin, keys)
			a.Surface = "watch"
			w := &trustWatcher{app: a, out: rawTerminal{os.Stdout}, keys: keys, problems: make(chan string, 1)}
			w.notify = requestHook(ctx, hook, func(problem string) {
				select {
				case w.problems <- problem:
				default:
				}
			})
			return nil, w.run(ctx)
		})(cmd, args)
	}
	return cmd
}

// streamTrust writes the events of trust watch --json.
func streamTrust(ctx context.Context, a app.App, out io.Writer, notify func(app.TrustEvent)) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	known := map[string]bool{}
	return a.WatchTrust(ctx, func(e app.TrustEvent) error {
		switch e.Type {
		case app.TrustRequest:
			if !known[e.Key()] && recentRequest(e) {
				notify(e)
			}
			known[e.Key()] = true
		case app.TrustResolved:
			delete(known, e.Key())
		}
		if err := encoder.Encode(e); err != nil {
			return app.Fail("output-failed", "could not write approval events")
		}
		return nil
	})
}

func recentRequest(e app.TrustEvent) bool {
	at, err := time.Parse(time.RFC3339Nano, e.RequestedAt())
	return err == nil && time.Since(at) <= watchRecent
}

type keyPress struct {
	key byte
	at  time.Time
}

const (
	keyInterrupt = 0x03
	keyEOF       = 0x04

	// keyGap is the silence around a key press. Bytes that arrive closer
	// together come from a paste or from a key that sends a sequence.
	keyGap = 100 * time.Millisecond

	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// markPastes makes the terminal send pasteStart and pasteEnd around pasted
// text, until the returned function is called.
func markPastes(terminal *os.File) func() {
	restore, ok := enableSequences(terminal)
	if !ok {
		return func() {}
	}
	_, _ = terminal.WriteString("\x1b[?2004h")
	return func() {
		_, _ = terminal.WriteString("\x1b[?2004l")
		restore()
	}
}

// readKeys sends single key presses and closes keys when the terminal is
// gone. Pasted text, and the sequences that arrow and function keys send,
// contain digits and letters that must not count as answers. One read can end
// anywhere in them, so its size says nothing: a key is a byte outside a paste
// with keyGap of silence before and after it. Ctrl-C always counts.
func readKeys(in io.Reader, keys chan<- keyPress) {
	defer close(keys)
	type input struct {
		text []byte
		at   time.Time
	}
	inputs := make(chan input)
	go func() {
		defer close(inputs)
		for {
			buffer := make([]byte, 256)
			n, err := in.Read(buffer)
			if n != 0 {
				inputs <- input{buffer[:n], time.Now()}
			}
			if err != nil {
				return
			}
		}
	}()
	var (
		recent  []byte // The last bytes, where a paste marker may end.
		pasting bool
		last    time.Time
		key     keyPress
		silence <-chan time.Time // Set while key waits for the silence after it.
	)
	for {
		select {
		case <-silence:
			silence = nil
			keys <- key
		case i, ok := <-inputs:
			if !ok {
				return
			}
			silence = nil
			if bytes.IndexByte(i.text, keyInterrupt) >= 0 {
				keys <- keyPress{keyInterrupt, i.at}
			}
			single := len(i.text) == 1 && !pasting && i.at.Sub(last) >= keyGap
			for _, b := range i.text {
				recent = append(recent, b)
				recent = recent[max(0, len(recent)-len(pasteStart)):]
				switch string(recent) {
				case pasteStart:
					pasting = true
				case pasteEnd:
					pasting = false
				}
			}
			last = i.at
			if single && i.text[0] != keyInterrupt {
				key, silence = keyPress{i.text[0], i.at}, time.After(keyGap)
			}
		}
	}
}

// rawTerminal returns the cursor to the first column on each new line, which
// a terminal in raw mode does not do.
type rawTerminal struct{ io.Writer }

func (t rawTerminal) Write(p []byte) (int, error) {
	if _, err := t.Writer.Write(bytes.ReplaceAll(p, []byte("\n"), []byte("\r\n"))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// trustWatcher shows one request at a time and answers it with a key.
type trustWatcher struct {
	app      app.App
	out      io.Writer
	keys     <-chan keyPress
	notify   func(app.TrustEvent)
	problems chan string

	queue []app.TrustEvent // The first one is on screen.
	// asked is when the user answered or skipped a request. The same request
	// returns only if its command asks again later.
	asked      map[string]time.Time
	older      int
	armed      time.Time
	confirming bool
}

func (w *trustWatcher) run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	events, stopped := make(chan app.TrustEvent), make(chan error, 1)
	go func() {
		stopped <- w.app.WatchTrust(ctx, func(e app.TrustEvent) error {
			select {
			case events <- e:
			case <-ctx.Done():
			}
			return nil
		})
	}()
	running := true
	defer func() {
		cancel()
		if running {
			<-stopped // Release the watch lock before returning.
		}
	}()
	w.asked = map[string]time.Time{}
	w.print("Watching approval requests on this device. q quits.\nexec waits up to 60 seconds for an answer while this runs.\n")
	for {
		select {
		case err := <-stopped:
			running = false
			return err
		case problem := <-w.problems:
			w.print(problem + "\n")
		case e := <-events:
			w.handle(e)
		case k, ok := <-w.keys:
			if !ok || k.key == 'q' || k.key == keyInterrupt || k.key == keyEOF {
				w.print("\n")
				return nil
			}
			if len(w.queue) != 0 && !k.at.Before(w.armed) {
				w.answer(ctx, k.key)
			}
		}
	}
}

func (w *trustWatcher) print(text string) { _, _ = io.WriteString(w.out, text) }

func (w *trustWatcher) handle(e app.TrustEvent) {
	at := slices.IndexFunc(w.queue, func(q app.TrustEvent) bool { return q.Key() == e.Key() })
	switch e.Type {
	case app.TrustReady:
		if w.older != 0 {
			w.print(fmt.Sprintf("%d older request(s): ctxferry trust pending\n", w.older))
		}
	case app.TrustRequest:
		if at >= 0 {
			w.queue[at] = e // Asked again while waiting for the answer.
			return
		}
		if asked, err := time.Parse(time.RFC3339Nano, e.RequestedAt()); err == nil && !asked.After(w.asked[e.Key()]) {
			return
		}
		if !recentRequest(e) {
			w.older++
			return
		}
		w.queue = append(w.queue, e)
		w.notify(e)
		w.print("\a")
		if len(w.queue) == 1 {
			w.show()
		}
	case app.TrustResolved:
		if at < 0 {
			return
		}
		w.queue = slices.Delete(w.queue, at, at+1)
		if at == 0 {
			outcome := "No longer pending."
			if e.Decision != "" {
				outcome = "Already " + decisionLabel(e.Decision, "") + " via " + oneLine(e.Via) + "."
			}
			w.print(outcome + "\n")
			w.show()
		}
	}
}

// show puts the first queued request on screen.
func (w *trustWatcher) show() {
	w.confirming = false
	if len(w.queue) == 0 {
		w.print("\nWaiting for requests.\n")
		return
	}
	e := w.queue[0]
	var p textPage
	ago := func(stamp string) string {
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			return ""
		}
		return time.Since(at).Truncate(time.Second).String() + " ago"
	}
	if l := e.Lease; l != nil {
		p.line("\n%s: run a command with confirm-each-run secrets? (asked %s)", oneLine(l.ProjectSlug), ago(l.RequestedAt))
		renderConfirmation(&p, app.ExecConfirmation{Command: l.Command, Variant: l.Variant, Dir: l.Dir, Bindings: l.Bindings})
		p.line("  Repository: %s", oneLine(l.RepoScope))
	} else {
		r := e.Review
		p.line("\n%s: enable secret delivery on this device? (asked %s)", oneLine(r.ProjectSlug), ago(r.RequestedAt))
		p.line("Variant %s in %s", dashless(r.Variant), oneLine(r.RepoScope))
		p.line("Checkout: %s", oneLine(r.CheckoutDir))
		renderDefinition(&p, r.Definition)
		renderChanges(&p, r.Changes)
	}
	if more := len(w.queue) - 1; more > 0 {
		p.line("(%d more waiting)", more)
	}
	p.line("%s", choices(e))
	_ = p.flush(w.out)
	w.armed = time.Now().Add(watchArm)
}

func choices(e app.TrustEvent) string {
	if e.Lease != nil {
		return "[1] this command once  [2] any command with these secrets, 15 min  [3] the same, 1 hour  [n] deny  [s] skip"
	}
	return "[e] enable  [n] deny  [s] skip"
}

// answer applies a key to the request on screen. Other keys do nothing.
func (w *trustWatcher) answer(ctx context.Context, key byte) {
	e := w.queue[0]
	var done string
	var err error
	switch lease := e.Lease; {
	case w.confirming:
		if key != 'y' {
			w.confirming = false
			w.print("Not enabled.\n" + choices(e) + "\n")
			return
		}
		done = "Enabled."
		_, err = w.app.EnableTrust(ctx, e.Review.ProjectID, e.Review.CheckoutDir, e.Review.Variant, e.Review.Digest)
	case key == 's':
		done = "Skipped. It stays in ctxferry trust pending."
	case key == 'n':
		done = "Denied. The same command is refused for 2 minutes."
		if lease != nil {
			_, err = w.app.DenyTrust(ctx, lease.Token, lease.RequestID)
		} else {
			_, err = w.app.DenyTrust(ctx, e.Review.Digest, "")
		}
	case lease == nil && key == 'e':
		w.confirming = true
		w.armed = time.Now().Add(watchArm)
		w.print("Every command that uses this env then receives these secrets, until the definition changes.\n[y] enable  [any other key] go back\n")
		return
	case lease != nil && key == '1':
		done = "Approved once."
		_, err = w.app.GrantPendingLease(ctx, lease.Token, 0, lease.RequestID)
	case lease != nil && key == '2':
		done = "Approved any command with these secrets for 15 minutes."
		_, err = w.app.GrantPendingLease(ctx, lease.Token, 15*time.Minute, lease.RequestID)
	case lease != nil && key == '3':
		done = "Approved any command with these secrets for 1 hour."
		_, err = w.app.GrantPendingLease(ctx, lease.Token, time.Hour, lease.RequestID)
	default:
		return
	}
	if err != nil {
		failure := app.Classify(err)
		done = "Failed: " + failure.Message
		if failure.Code == "store-busy" { // Still pending, so keep asking.
			w.confirming = false
			w.print(done + "\n" + choices(e) + "\n")
			return
		}
	}
	w.asked[e.Key()] = time.Now()
	w.queue = w.queue[1:]
	w.print(done + "\n")
	w.show()
}

// requestHook runs a shell command for a request, without waiting for it. The
// request's details are in the environment and never part of the command.
func requestHook(ctx context.Context, command string, failed func(string)) func(app.TrustEvent) {
	if command == "" {
		return func(app.TrustEvent) {}
	}
	return func(e app.TrustEvent) {
		go func() {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			shell := []string{"sh", "-c", command}
			if runtime.GOOS == "windows" {
				shell = []string{"cmd", "/C", command}
			}
			cmd := exec.CommandContext(ctx, shell[0], shell[1:]...)
			cmd.Env = append(os.Environ(), hookVariables(e)...)
			cmd.WaitDelay = time.Second
			if err := cmd.Run(); err != nil && !errors.Is(ctx.Err(), context.Canceled) {
				failed("--on-request failed: " + err.Error())
			}
		}()
	}
}

func hookVariables(e app.TrustEvent) []string {
	kind, project, token, id, summary := "command", "", "", "", ""
	if l := e.Lease; l != nil {
		project, token, id, summary = l.ProjectSlug, l.Token, l.RequestID, shellWords(l.Command)
	} else {
		kind, project, token, summary = "trust", e.Review.ProjectSlug, e.Review.Digest, "enable secret delivery"
	}
	const limit = 200
	summary = strings.ToValidUTF8(project+": "+summary, "?")
	if short := []rune(summary); len(short) > limit {
		summary = string(short[:limit-1]) + "…"
	}
	return []string{"CTXFERRY_REQUEST_KIND=" + kind, "CTXFERRY_REQUEST_PROJECT=" + project, "CTXFERRY_REQUEST_SUMMARY=" + summary,
		"CTXFERRY_REQUEST_TOKEN=" + token, "CTXFERRY_REQUEST_ID=" + id}
}

// waitNotice tells a person at a terminal why exec has not started yet.
func waitNotice(w io.Writer) func(time.Duration) {
	return func(d time.Duration) {
		fmt.Fprintf(w, "Waiting up to %s for approval in ctxferry trust watch.\n", d)
	}
}
