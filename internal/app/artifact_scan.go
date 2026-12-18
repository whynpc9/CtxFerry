package app

import (
	"bytes"
	"path"
	"regexp"
	"slices"
	"strings"
)

// ArtifactFinding is one file of a bundle that looks like it holds a
// credential. It names the kind and the fields, never a value.
type ArtifactFinding struct {
	Path string `json:"path"`
	// Type is private-key, credential-like-token or credential-like-field.
	Type   string   `json:"type"`
	Fields []string `json:"fields,omitempty"`
}

// blocks reports findings that stop an upload. Field names alone are common
// in reports and logs, so they block only in env files.
func (f ArtifactFinding) blocks() bool {
	return f.Type != "credential-like-field" || isEnvFile(f.Path)
}

func isEnvFile(p string) bool {
	base := strings.ToLower(path.Base(p))
	return strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env")
}

const (
	// scanOverlap is carried between writes so a token split across two is
	// still seen whole.
	scanOverlap = 512
	// scanFieldLimit is how much text is held to read field names from.
	scanFieldLimit = BodyLimit
)

// Every credentialToken and privateKey match contains one of these, so the
// regular expressions run only where one occurs.
var credentialHints = [][]byte{
	[]byte("ghp_"), []byte("gho_"), []byte("ghu_"), []byte("ghs_"), []byte("ghr_"), []byte("github_pat_"),
	[]byte("sk-"), []byte("AKIA"), []byte("ASIA"), []byte("PRIVATE KEY-----"),
}

// credentialScanner is a Writer that looks for credentials in the text
// written to it. It is fed the bytes being hashed, so what it checked is
// what is stored. Binary content, archives included, is not inspected.
type credentialScanner struct {
	path                        string
	started, binary, token, key bool
	tail, body                  []byte
	fields                      []string
	fieldsDone                  bool
}

func (s *credentialScanner) Write(p []byte) (int, error) {
	if len(p) == 0 || s.binary {
		return len(p), nil
	}
	first := !s.started
	if first {
		s.started = true
		s.binary = bytes.IndexByte(p[:min(len(p), 8000)], 0) >= 0
		if s.binary {
			return len(p), nil
		}
	}
	window := append(s.tail, p...)
	if slices.ContainsFunc(credentialHints, func(h []byte) bool { return bytes.Contains(window, h) }) {
		s.token = s.token || matchesWithin(credentialToken, window, first)
		s.key = s.key || matchesWithin(privateKey, window, first)
	}
	if !s.fieldsDone {
		if s.body = append(s.body, p...); len(s.body) > scanFieldLimit {
			s.readFullLines()
		}
	}
	s.tail = slices.Clone(window[max(0, len(window)-scanOverlap):])
	return len(p), nil
}

// matchesWithin ignores a match at the start of a later window: its left
// word boundary is an artifact of the cut, and a real one was seen before.
func matchesWithin(re *regexp.Regexp, window []byte, first bool) bool {
	return slices.ContainsFunc(re.FindAllIndex(window, -1), func(m []int) bool { return first || m[0] > 0 })
}

// readFullLines reads the field names held so far and keeps the unfinished
// line. Only env files are read to the end: elsewhere fields are just listed.
func (s *credentialScanner) readFullLines() {
	end := bytes.LastIndexByte(s.body, '\n') + 1
	if end == 0 {
		// One huge line: its field is at the start, and what follows must not
		// look like a new line, so it continues as a comment.
		s.readFields(s.body)
		s.body = []byte("#")
	} else {
		s.readFields(s.body[:end])
		s.body = slices.Clone(s.body[end:])
	}
	if s.fieldsDone = !isEnvFile(s.path); s.fieldsDone {
		s.body = nil
	}
}

func (s *credentialScanner) readFields(text []byte) {
	for _, f := range scanOnboardingNote(string(text)).Findings {
		if f.Type == "credential-like-field" && len(s.fields) < 10 && !slices.Contains(s.fields, f.Field) {
			s.fields = append(s.fields, f.Field)
		}
	}
}

func (s *credentialScanner) findings() []ArtifactFinding {
	var out []ArtifactFinding
	if s.key {
		out = append(out, ArtifactFinding{Path: s.path, Type: "private-key"})
	}
	if s.token {
		out = append(out, ArtifactFinding{Path: s.path, Type: "credential-like-token"})
	}
	s.readFields(s.body)
	if len(s.fields) > 0 {
		out = append(out, ArtifactFinding{Path: s.path, Type: "credential-like-field", Fields: s.fields})
	}
	return out
}

// flaggedFiles are the distinct paths with a blocking finding.
func flaggedFiles(findings []ArtifactFinding) []string {
	var out []string
	for _, f := range findings {
		if f.blocks() && !slices.Contains(out, f.Path) {
			out = append(out, f.Path)
		}
	}
	return out
}

// someOf joins up to three names and counts the rest.
func someOf(names []string) string {
	if len(names) <= 3 {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:3], ", ") + " and more"
}
