//go:build !windows

package cli

import "os"

func enableSequences(*os.File) (restore func(), ok bool) { return func() {}, true }
