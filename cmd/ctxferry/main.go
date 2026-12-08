package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/whynpc9/CtxFerry/internal/cli"
	"github.com/whynpc9/CtxFerry/internal/platform"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if name, ok := shimName(os.Args[0]); ok {
		services := cli.Services{Providers: platform.ProviderServices(), Replace: replaceProcess, Arg0: os.Args[0]}
		os.Exit(cli.RunShim(ctx, name, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, services))
	}
	os.Exit(cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// shimName reports the program this binary stands in for when it runs
// under another name (ADR 0004). Any name starting with ctxferry, such as a
// renamed release download, is the CLI itself.
func shimName(arg0 string) (string, bool) {
	name := filepath.Base(arg0)
	if runtime.GOOS == "windows" {
		name = strings.TrimSuffix(strings.ToLower(name), ".exe")
	}
	if name == "" || strings.HasPrefix(strings.ToLower(name), "ctxferry") {
		return "", false
	}
	return name, true
}
