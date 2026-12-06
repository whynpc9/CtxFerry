package app

import (
	"bytes"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"
)

// deliverableValue reports whether the child receives exactly these bytes.
// Windows environments are UTF-16, so invalid UTF-8 would be altered there and
// then escape byte-exact redaction.
func deliverableValue(value []byte) bool {
	return bytes.IndexByte(value, 0) < 0 && (runtime.GOOS != "windows" || utf8.Valid(value))
}

const redactionMarker = "[REDACTED]"

// redactor replaces delivered values in a child output stream, choosing the
// longest value at the leftmost position. A KMP state per value tracks the
// earliest position where a value could still begin, so output is held only
// while it may be part of a value and each byte is examined once per value.
// This reduces accidental disclosure; it cannot stop a program that encodes or
// transmits what it was given.
type redactor struct {
	w       io.Writer
	values  [][]byte
	fail    [][]int
	state   []int
	matches map[int]int // absolute start offset -> longest complete match
	pending []byte
	base    int // absolute offset of pending[0]
	err     error
}

func newRedactor(w io.Writer, values [][]byte) *redactor {
	if w == nil {
		w = io.Discard
	}
	r := &redactor{w: w, matches: map[int]int{}}
	for _, value := range values {
		if len(value) != 0 && !slices.ContainsFunc(r.values, func(v []byte) bool { return bytes.Equal(v, value) }) {
			r.values = append(r.values, value)
			r.fail = append(r.fail, kmpFailure(value))
		}
	}
	r.state = make([]int, len(r.values))
	return r
}

// kmpFailure returns, for each prefix length, its longest proper border.
func kmpFailure(v []byte) []int {
	f := make([]int, len(v)+1)
	for i, k := 1, 0; i < len(v); i++ {
		for k > 0 && v[i] != v[k] {
			k = f[k]
		}
		if v[i] == v[k] {
			k++
		}
		f[i+1] = k
	}
	return f
}

func (r *redactor) Write(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	for _, c := range p {
		pos := r.base + len(r.pending)
		r.pending = append(r.pending, c)
		for j, v := range r.values {
			s := r.state[j]
			for s > 0 && v[s] != c {
				s = r.fail[j][s]
			}
			if v[s] == c {
				s++
			}
			if s == len(v) {
				if start := pos + 1 - s; s > r.matches[start] {
					r.matches[start] = s
				}
				s = r.fail[j][s]
			}
			r.state[j] = s
		}
	}
	if r.emit(false); r.err != nil {
		return 0, r.err
	}
	return len(p), nil
}

// emit decides every position before the earliest possible value start. At
// EOF no value can still grow, so everything is decided.
func (r *redactor) emit(eof bool) {
	end := r.base + len(r.pending)
	live := end
	if !eof {
		for _, s := range r.state {
			live = min(live, end-s)
		}
	}
	var out []byte
	i := r.base
	for i < live {
		if n := r.matches[i]; n > 0 {
			out = append(out, redactionMarker...)
			i += n
			continue
		}
		out = append(out, r.pending[i-r.base])
		i++
	}
	for start := range r.matches {
		if start < i {
			delete(r.matches, start)
		}
	}
	n := copy(r.pending, r.pending[i-r.base:])
	clear(r.pending[n:])
	r.pending, r.base = r.pending[:n], i
	if len(out) != 0 {
		_, r.err = r.w.Write(out)
	}
}

// Flush decides the held bytes once the stream has ended.
func (r *redactor) Flush() error {
	if r.err == nil {
		r.emit(true)
	}
	clear(r.pending)
	r.pending = nil
	return r.err
}

func (r *redactor) wipe() {
	clear(r.pending)
	clear(r.state)
	r.pending, r.values, r.fail, r.matches = nil, nil, nil, nil
}

// childEnvironment combines the neutral base with the delivered variables. A delivered variable replaces a base entry of the same name.
func childEnvironment(delivered []string) []string {
	names := map[string]bool{}
	for _, entry := range delivered {
		name, _, _ := strings.Cut(entry, "=")
		names[environmentKey(name)] = true
	}
	env := []string{}
	for _, entry := range baseEnvironment(environmentKey) {
		name, _, _ := strings.Cut(entry, "=")
		if !names[environmentKey(name)] {
			env = append(env, entry)
		}
	}
	return append(env, delivered...)
}

var baseEnvironmentNames = []string{"PATH", "PATHEXT", "SYSTEMROOT", "WINDIR", "HOME", "USERPROFILE", "TMP", "TMPDIR", "TEMP",
	"LANG", "LC_ALL", "TERM", "COLORTERM"}

// environmentKey folds variable names only where the platform does.
func environmentKey(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// baseEnvironment selects the neutral variables passed to an exec child.
func baseEnvironment(key func(string) string) []string {
	env := []string{}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if slices.Contains(baseEnvironmentNames, key(name)) {
			env = append(env, entry)
		}
	}
	return env
}
