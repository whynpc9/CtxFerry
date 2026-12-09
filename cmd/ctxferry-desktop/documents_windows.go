package main

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// documentsDir is the Documents known folder, which Folder Redirection or
// OneDrive may move away from the home directory; Windows PowerShell keeps
// its profile there.
func documentsDir(home string) string {
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); err == nil && dir != "" {
		return dir
	}
	return filepath.Join(home, "Documents")
}
