package cli

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableSequences makes a console act on escape sequences instead of printing
// them. ok is false when it cannot.
func enableSequences(out *os.File) (restore func(), ok bool) {
	console := windows.Handle(out.Fd())
	var mode uint32
	if windows.GetConsoleMode(console, &mode) != nil ||
		windows.SetConsoleMode(console, mode|windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) != nil {
		return nil, false
	}
	return func() { _ = windows.SetConsoleMode(console, mode) }, true
}
