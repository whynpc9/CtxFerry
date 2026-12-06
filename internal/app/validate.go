package app

import (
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
