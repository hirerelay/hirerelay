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

	t.Run("logs the client with initialize, as the older protocols connect", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		stdinReader, stdinWriter := io.Pipe()
		stdoutReader, stdoutWriter := io.Pipe()

		done := make(chan error, 1)
		go func() {
			err := app.Run(
				t.Context(),
				[]string{"hirerelay", "--db", path, "mcp"},
				stdinReader,
				stdoutWriter,
				io.Discard,
			)
			_ = stdoutWriter.Close()
			done <- err
		}()

		client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "old-client", Version: "0.9"}, nil)
		transport := &mcpsdk.IOTransport{Reader: stdoutReader, Writer: stdinWriter}

		session, err := client.Connect(
			t.Context(),
			transport,
			&mcpsdk.ClientSessionOptions{ProtocolVersion: "2025-11-25"},
		)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}

		if err := session.Close(); err != nil {
			t.Errorf("close session: %v", err)
		}

		if err := <-done; err != nil {
			t.Fatalf("mcp: %v", err)
		}

		connected := onlyLineWithMessage(t, readLog(t, path), "client connected")
		if connected["client"] != "old-client" || connected["protocol"] != "2025-11-25" {
			t.Errorf("client line = %v, want old-client with protocol 2025-11-25", connected)
		}
	})

	t.Run("logs the client and each tool call with its own number", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		stdinReader, stdinWriter := io.Pipe()
		stdoutReader, stdoutWriter := io.Pipe()

		done := make(chan error, 1)
		go func() {
			err := app.Run(
				t.Context(),
				[]string{"hirerelay", "--db", path, "mcp"},
				stdinReader,
				stdoutWriter,
				io.Discard,
			)
			_ = stdoutWriter.Close()
			done <- err
		}()

		client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test-client", Version: "1.2"}, nil)

		session, err := client.Connect(t.Context(), &mcpsdk.IOTransport{Reader: stdoutReader, Writer: stdinWriter}, nil)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}

		for _, params := range []*mcpsdk.CallToolParams{
			{Name: "list_jobs", Arguments: map[string]any{"query": "secret words", "limit": 5}},
			{Name: "get_job", Arguments: map[string]any{"id": 42}},
		} {
			if _, err := session.CallTool(t.Context(), params); err != nil {
				t.Fatalf("call %s: %v", params.Name, err)
			}
		}

		if err := session.Close(); err != nil {
			t.Errorf("close session: %v", err)
		}

		if err := <-done; err != nil {
			t.Fatalf("mcp: %v", err)
		}

		lines := readLog(t, path)

		connected := onlyLineWithMessage(t, lines, "client connected")
		if connected["client"] != "test-client" || connected["client_version"] != "1.2" || connected["call"] != 1.0 {
			t.Errorf("client line = %v, want test-client 1.2 in call 1", connected)
		}

		calls := linesWithMessage(lines, "tool call")
		if len(calls) != 2 {
			t.Fatalf("log has %d tool calls, want 2: %v", len(calls), lines)
		}

		listJobs, getJob := calls[0], calls[1]
		if listJobs["tool"] != "list_jobs" || listJobs["class"] != "read" || listJobs["call"] != 2.0 {
			t.Errorf("first call = %v, want list_jobs, read, call 2", listJobs)
		}

		if input, _ := listJobs["input"].(map[string]any); input["limit"] != 5.0 || input["query"] != nil {
			t.Errorf("list_jobs input = %v, want the limit and no query", listJobs["input"])
		}

		if getJob["tool"] != "get_job" || getJob["call"] != 3.0 || getJob["error"] == nil {
			t.Errorf("second call = %v, want get_job in call 3 with the error of a missing job", getJob)
		}

		if finished := onlyLineWithMessage(t, lines, "command finished"); finished["command"] != "mcp" {
			t.Errorf("end = %v, want the command mcp", finished)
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
