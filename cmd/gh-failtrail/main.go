// Command gh-failtrail is a read-only GitHub CLI extension.
package main

import (
	"context"
	"os"
	"os/signal"
	"time"

	"github.com/SuhelMulla22/gh-failtrail/internal/cli"
	"github.com/SuhelMulla22/gh-failtrail/internal/github"
)

// version is set by the release build with -ldflags "-X main.version=...".
var version = "dev"
var revision = "unknown"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr,
		cli.Deps{Transport: &github.GH{}, Version: version + " (" + revision + ")"})
	cancel()
	stop()
	os.Exit(code)
}
