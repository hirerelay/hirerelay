// SPDX-License-Identifier: AGPL-3.0-only

// Command hirerelay is a local-first job search agent. One binary contains an MCP server for AI harnesses and a CLI.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/hirerelay/hirerelay/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.Run(ctx, os.Args, os.Stdin, os.Stdout, os.Stderr)

	stop()

	if err != nil {
		fmt.Fprintf(os.Stderr, "hirerelay: %v\n", err)
		os.Exit(1)
	}
}
