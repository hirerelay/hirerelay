// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import (
	"context"
	"io"
	"slices"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hirerelay/hirerelay/internal/app"
)

func TestMCPCommand(t *testing.T) {
	t.Parallel()

	t.Run("serves the tools over stdin and stdout", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		stdinReader, stdinWriter := io.Pipe()
		stdoutReader, stdoutWriter := io.Pipe()

		done := make(chan error, 1)
		go func() {
			args := []string{"hirerelay", "--db", path, "mcp"}
			err := app.Run(t.Context(), args, stdinReader, stdoutWriter, io.Discard)
			_ = stdoutWriter.Close()
			done <- err
		}()

		client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test-client", Version: "1"}, nil)

		session, err := client.Connect(t.Context(), &mcpsdk.IOTransport{Reader: stdoutReader, Writer: stdinWriter}, nil)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}

		result, err := session.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatalf("list tools: %v", err)
		}

		names := make([]string, len(result.Tools))
		for i, tool := range result.Tools {
			names[i] = tool.Name
		}

		for _, want := range []string{"list_jobs", "search_jobs", "watch_company"} {
			if !slices.Contains(names, want) {
				t.Errorf("tools = %v, want %s among them", names, want)
			}
		}

		if err := session.Close(); err != nil {
			t.Errorf("close session: %v", err)
		}

		if err := <-done; err != nil {
			t.Fatalf("mcp: %v", err)
		}
	})

	t.Run("stops without an error when the harness stops it", func(t *testing.T) {
		t.Parallel()

		ctx, stop := context.WithCancel(t.Context())
		stdinReader, stdinWriter := io.Pipe()
		stdoutReader, stdoutWriter := io.Pipe()

		done := make(chan error, 1)
		go func() {
			done <- app.Run(ctx, []string{"hirerelay", "--db", dbPath(t), "mcp"}, stdinReader, stdoutWriter, io.Discard)
		}()

		client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test-client", Version: "1"}, nil)

		session, err := client.Connect(t.Context(), &mcpsdk.IOTransport{Reader: stdoutReader, Writer: stdinWriter}, nil)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}

		t.Cleanup(func() { _ = session.Close() })

		stop()

		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("mcp: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("mcp did not stop")
		}
	})
}
