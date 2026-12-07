package app

import (
	"regexp"
	"strings"
)

// A Project env template interpolates placeholders exactly once:
//
//	{{res.<name>.url|endpoint|scheme|user|host|port|path|attr.<key>}}
//	{{secret.<alias>}}            a standalone SecretBinding
//	{{secret.<resource>:<alias>}} a SecretBinding on a Resource
//	{{use.<k>.url|endpoint|scheme|user|host|port|path|attr.<key>|secret}}
//
// Resolved values are never parsed again, never reach a shell and never read
// the caller's environment. Every "{{" must open a valid placeholder.
type placeholder struct {
	kind     string // res, secret or use
	resource string
	alias    string
	use      string
	field    string // url, endpoint, scheme, user, host, port, path, attr or secret
	attr     string
}

type templatePart struct {
	literal string
	ph      *placeholder
}

var (
	resPlaceholder    = regexp.MustCompile(`^res\.([a-z0-9][a-z0-9_-]{0,62})\.(endpoint|scheme|user|host|port|path|url|attr\.([A-Za-z0-9][A-Za-z0-9_-]{0,62}))$`)
	secretPlaceholder = regexp.MustCompile(`^secret\.(?:([a-z0-9][a-z0-9_-]{0,62}):)?([a-z0-9][a-z0-9_-]{0,62})$`)
	usePlaceholder    = regexp.MustCompile(`^use\.([a-z0-9][a-z0-9_]{0,30})\.(endpoint|scheme|user|host|port|path|url|secret|attr\.([A-Za-z0-9][A-Za-z0-9_-]{0,62}))$`)
	useKey            = regexp.MustCompile(`^[a-z0-9][a-z0-9_]{0,30}$`)
)

func invalidTemplate(message string) error { return Fail("invalid-template", message) }

func parseTemplate(s string) ([]templatePart, error) {
	var parts []templatePart
	for {
		i := strings.Index(s, "{{")
		if i < 0 {
			if strings.Contains(s, "}}") {
				return nil, invalidTemplate("template has }} without a matching {{")
			}
			if s != "" {
				parts = append(parts, templatePart{literal: s})
			}
			return parts, nil
		}
		if strings.Contains(s[:i], "}}") {
			return nil, invalidTemplate("template has }} without a matching {{")
		}
		if i > 0 {
			parts = append(parts, templatePart{literal: s[:i]})
		}
		rest := s[i+2:]
		j := strings.Index(rest, "}}")
		if j < 0 {
			return nil, invalidTemplate("template has {{ without a matching }}")
		}
		ph, err := parsePlaceholder(rest[:j])
		if err != nil {
			return nil, err
		}
		parts = append(parts, templatePart{ph: &ph})
		s = rest[j+2:]
	}
}

func parsePlaceholder(s string) (placeholder, error) {
	if m := resPlaceholder.FindStringSubmatch(s); m != nil {
		field := m[2]
		if m[3] != "" {
			field = "attr"
		}
		return placeholder{kind: "res", resource: m[1], field: field, attr: m[3]}, nil
	}
	if m := secretPlaceholder.FindStringSubmatch(s); m != nil {
		return placeholder{kind: "secret", resource: m[1], alias: m[2], field: "secret"}, nil
	}
	if m := usePlaceholder.FindStringSubmatch(s); m != nil {
		field := m[2]
		if m[3] != "" {
			field = "attr"
		}
		return placeholder{kind: "use", use: m[1], field: field, attr: m[3]}, nil
	}
	return placeholder{}, invalidTemplate("unknown placeholder {{" + s + "}}")
}

// endpointField reads one field of a resolved endpoint and its attributes.
func endpointField(name string, e Endpoint, attrs map[string]string, field, attr string) (string, error) {
	var value string
	switch field {
	case "endpoint":
		value = e.Address()
		if value == "" {
			value = e.Path
		}
	case "scheme":
		value = e.Scheme
	case "user":
		value = e.User
	case "path":
		value = e.Path
	case "host":
		value = e.Host
	case "port":
		value = e.Port
	case "url":
		value = e.URL
	case "attr":
		v, ok := attrs[attr]
		if !ok {
			return "", &Error{Code: "binding-missing", Message: "Resource " + name + " has no attribute " + attr}
		}
		return v, nil
	}
	if value == "" {
		return "", invalidTemplate("Resource " + name + " endpoint " + e.URL + " has no " + field)
	}
	return value, nil
}
