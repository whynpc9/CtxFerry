package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type NoteFinding struct {
	Type  string `json:"type"`
	Field string `json:"field,omitempty"`
}

type NoteScan struct {
	Findings []NoteFinding `json:"findings"`
}

var (
	noteField       = regexp.MustCompile("(?m)^[ \\t]*(?:[-*][ \\t]+)?(?:export[ \\t]+)?[\"`]?(?P<field>[A-Za-z_][A-Za-z0-9_.-]{0,63})[\"`]?[ \\t]*[:=][ \\t]*[^ \\t\\r\\n]")
	credentialField = regexp.MustCompile(`(?i)(?:password|passwd|secret|token|apikey|privatekey|clientsecret|databaseurl|authkey)$`)
	credentialToken = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{16,}|sk-(?:proj-)?[A-Za-z0-9_-]{16,}|(?:AKIA|ASIA)[A-Z0-9]{16})\b`)
	privateKey      = regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----`)
)

func scanOnboardingNote(body string) NoteScan {
	report := NoteScan{Findings: []NoteFinding{}}
	seen := map[string]bool{}
	for _, match := range noteField.FindAllStringSubmatch(body, -1) {
		field := match[1]
		normalized := strings.NewReplacer("_", "", "-", "", ".", "").Replace(field)
		if !seen[field] && credentialField.MatchString(normalized) && !credentialToken.MatchString(field) {
			seen[field] = true
			report.Findings = append(report.Findings, NoteFinding{Type: "credential-like-field", Field: field})
		}
	}
	if credentialToken.MatchString(body) {
		report.Findings = append(report.Findings, NoteFinding{Type: "credential-like-token"})
	}
	if privateKey.MatchString(body) {
		report.Findings = append(report.Findings, NoteFinding{Type: "private-key"})
	}
	return report
}

func readOnboardingNote(path string) (string, string, error) {
	invalid := func() error {
		return Fail("invalid-note", "choose a regular UTF-8 Markdown or text note (.md, .markdown or .txt)")
	}
	base := strings.ToLower(filepath.Base(path))
	switch filepath.Ext(base) {
	case ".md", ".markdown", ".txt":
	default:
		return "", "", invalid()
	}
	if strings.HasPrefix(base, ".env.") {
		return "", "", invalid()
	}
	parent, err := canonical(filepath.Dir(path))
	if err != nil {
		return "", "", invalid()
	}
	path = filepath.Join(parent, filepath.Base(path))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", "", invalid()
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", invalid()
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", "", invalid()
	}
	body, err := io.ReadAll(io.LimitReader(f, BodyLimit+1))
	if err != nil || !utf8.Valid(body) {
		return "", "", invalid()
	}
	if len(body) > BodyLimit {
		return "", "", Fail("size-limit", "note exceeds the context body limit of 1 MiB")
	}
	return path, string(body), nil
}

// ContextImport is context import: a Markdown or text file becomes a
// document. Name defaults to the file name and Title to its first heading.
type ContextImport struct {
	Name     string
	Scope    ContextScope
	Local    bool
	Title    string
	ScanOnly bool
	// AcceptFields acknowledges credential-like field names whose values the
	// person checked are not secrets.
	AcceptFields []string
}

type ContextImportReceipt struct {
	NoteScan
	Path     string          `json:"path"`
	Imported *ContextReceipt `json:"imported,omitempty"`
}

// ImportContext scans a note and, unless only scanning, stores it as a
// document. A credential-like token or private key refuses the import:
// document content is agent-visible and synced in plaintext.
func (a App) ImportContext(ctx context.Context, selector, cwd, path string, in ContextImport) (ContextImportReceipt, error) {
	var out ContextImportReceipt
	path, body, err := readOnboardingNote(path)
	if err != nil {
		return out, err
	}
	out.Path, out.NoteScan = path, scanOnboardingNote(body)
	if in.ScanOnly {
		return out, nil
	}
	for _, f := range out.Findings {
		if f.Type != "credential-like-field" {
			return out, &Error{Code: "secret-detected", Message: "the note contains a " + f.Type + "; remove it and store secrets with secret bind", Details: out}
		}
		if !slices.Contains(in.AcceptFields, f.Field) {
			return out, &Error{Code: "secret-detected", Message: "the note has a credential-like field " + f.Field +
				"; remove its value and store it with secret bind, or pass --accept-field " + f.Field + " if it holds no secret", Details: out}
		}
	}
	name := in.Name
	if name == "" {
		name = legacySlug(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	}
	title := in.Title
	if title == "" {
		title = name
		for _, line := range strings.Split(body, "\n") {
			if heading, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok && strings.TrimSpace(heading) != "" {
				title = strings.TrimSpace(heading)
				break
			}
		}
	}
	receipt, err := a.PutContext(ctx, selector, cwd, ContextInput{Name: name, Scope: in.Scope, Local: in.Local, Title: &title, Body: body})
	if err != nil {
		return out, err
	}
	out.Imported = &receipt
	return out, nil
}
