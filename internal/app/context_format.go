package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf16"
)

// longContext is the size from which some harness cuts the context: Claude
// Code previews longer hook output, and shell tools keep only one end of long
// output.
const longContext = 10000

// characters counts as JavaScript does, the way harnesses measure limits.
func characters(s string) int { return len(utf16.Encode([]rune(s))) }

// markLongContext brackets a long context with notices, so that an agent
// that receives only its beginning or its end knows and can read the rest.
func markLongContext(markdown string) string {
	size := characters(markdown)
	if size <= longContext {
		return markdown
	}
	const read = "read all of it before you start: run `" + InjectCommand + "` with its output sent to a temporary file, and read that file in parts"
	return fmt.Sprintf("<!-- ctxferry: this context is long (%d characters) and ends with a line that says so. If that line is missing, you received only a part; %s. -->\n\n", size, read) +
		markdown +
		"\n<!-- ctxferry: end of the context. If you do not see the line that announces its length, you received only a part; " + read + ". -->\n"
}

// InjectFormats are the values of context inject --format.
var InjectFormats = []string{"markdown", "gemini-cli", "copilot-cli", "cursor"}

// FormatInjection renders the context as the given harness's session hook
// must print it. Markdown is what the other harnesses take as it is.
func FormatInjection(format, markdown string) (string, error) {
	var out any
	switch format {
	case "", "markdown":
		return markdown, nil
	case "gemini-cli":
		out = map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": "SessionStart", "additionalContext": markdown}}
	case "copilot-cli":
		out = map[string]string{"additionalContext": markdown}
	case "cursor":
		out = map[string]string{"additional_context": markdown}
	default:
		return "", Fail("usage", "--format must be one of "+strings.Join(InjectFormats, ", "))
	}
	if markdown == "" {
		return "{}\n", nil // These harnesses parse whatever a hook prints.
	}
	b, err := json.Marshal(out)
	return string(b) + "\n", err
}
