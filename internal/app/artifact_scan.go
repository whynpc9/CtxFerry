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
	// scanFieldLimit bounds the files whose field names are read.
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
	started, binary, token, key bool
	tail, body                  []byte
	overflow                    bool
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
	if !s.overflow {
		if s.overflow = len(s.body)+len(p) > scanFieldLimit; s.overflow {
			s.body = nil
		} else {
			s.body = append(s.body, p...)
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

func (s *credentialScanner) findings(p string) []ArtifactFinding {
	var out []ArtifactFinding
	if s.key {
		out = append(out, ArtifactFinding{Path: p, Type: "private-key"})
	}
	if s.token {
		out = append(out, ArtifactFinding{Path: p, Type: "credential-like-token"})
	}
	var fields []string
	if !s.binary && !s.overflow {
		for _, f := range scanOnboardingNote(string(s.body)).Findings {
			if f.Type == "credential-like-field" && len(fields) < 10 {
				fields = append(fields, f.Field)
			}
		}
	}
	if len(fields) > 0 {
		out = append(out, ArtifactFinding{Path: p, Type: "credential-like-field", Fields: fields})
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
