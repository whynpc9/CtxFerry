package app

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// fieldText reports nonempty single-line UTF-8 text of at most 1024 bytes.
func fieldText(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 1024 && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// portablePath reports a slash-separated relative path without traversal, so
// the same catalog value names the same location on every device.
func portablePath(s string) bool {
	return s != "." && len(s) <= 1024 && fs.ValidPath(s) && !strings.ContainsAny(s, "\\:\x00") && !strings.ContainsFunc(s, unicode.IsControl)
}

func validTimestamp(s string) bool {
	_, err := time.Parse(time.RFC3339Nano, s)
	return err == nil
}

// objectFields decodes the members of a JSON object before a map can
// silently collapse duplicate keys.
func objectFields(raw []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, Fail("invalid-record", "a JSON object is required")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, Fail("invalid-record", "malformed JSON object")
		}
		key := token.(string)
		if _, exists := fields[key]; exists {
			return nil, Fail("invalid-record", "duplicate JSON object member "+key)
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, Fail("invalid-record", "malformed JSON value")
		}
		fields[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, Fail("invalid-record", "malformed JSON object")
	}
	return fields, nil
}

// distinctMembers reports whether no JSON object in raw, at any depth, names a
// member twice. Go's decoder keeps the last duplicate silently, so a record
// another implementation reads differently is refused instead.
func distinctMembers(raw []byte) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	type frame struct {
		keys      map[string]bool // nil for an array
		expectKey bool
	}
	var stack []*frame
	for {
		token, err := d.Token()
		if err == io.EOF {
			return len(stack) == 0
		}
		if err != nil {
			return false
		}
		var top *frame
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		if top != nil && top.keys != nil && top.expectKey {
			if key, ok := token.(string); ok {
				if top.keys[key] {
					return false
				}
				top.keys[key], top.expectKey = true, false
				continue
			}
		}
		switch token {
		case json.Delim('{'):
			stack = append(stack, &frame{keys: map[string]bool{}, expectKey: true})
			continue
		case json.Delim('['):
			stack = append(stack, &frame{})
			continue
		case json.Delim('}'), json.Delim(']'):
			if len(stack) == 0 {
				return false
			}
			stack = stack[:len(stack)-1]
		}
		// A value ended; an enclosing object expects a key next.
		if len(stack) > 0 && stack[len(stack)-1].keys != nil {
			stack[len(stack)-1].expectKey = true
		}
	}
}
