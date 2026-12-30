// Command asdlc-init creates and governs Agentic SDLC repositories.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/m-ujaffer/asdlc-tui/internal/cli"
)

// version is set by the release build.
var version = "0.1.0"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.NewApp(version).Main(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
