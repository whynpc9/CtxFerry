package infisical

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Sockets fail with Winsock codes here. The syscall.ECONN* values are Go's own
// on Windows, and errors.Is does not match them to those codes.

func connectionRefused(err error) bool { return errors.Is(err, windows.WSAECONNREFUSED) }

func connectionReset(err error) bool {
	return errors.Is(err, windows.WSAECONNRESET) || errors.Is(err, windows.WSAECONNABORTED)
}
