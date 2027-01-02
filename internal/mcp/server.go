// SPDX-License-Identifier: AGPL-3.0-only

// Package mcp gives the hirerelay tools to AI harnesses through the Model Context Protocol.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hirerelay/hirerelay/internal/guidance"
	"github.com/hirerelay/hirerelay/internal/logging"
	"github.com/hirerelay/hirerelay/internal/tools"
)

// NewServer logs the client that connects and each tool call. Each tool call gets the next number of calls.
func NewServer(logger *slog.Logger, calls *logging.Calls, version string, registry []tools.Tool) *mcpsdk.Server {
	capabilities := &mcpsdk.ServerCapabilities{}
	capabilities.AddExtension(skillsExtension, nil)

	server := mcpsdk.NewServer(
		&mcpsdk.Implementation{Name: "hirerelay", Version: version},
		&mcpsdk.ServerOptions{
			Instructions: guidance.Instructions,
			Logger:       logger,
			Capabilities: capabilities,
		},
	)
	server.AddReceivingMiddleware(clientLogger(logger))

	for _, tool := range registry {
		server.AddTool(sdkTool(tool), handlerFor(logger, calls, tool))
	}

	for _, prompt := range guidance.Prompts() {
		server.AddPrompt(sdkPrompt(prompt), promptHandlerFor(prompt))
	}

	mustAddSkill(server)

	return server
}

// Run serves one client over stdin and stdout until the client disconnects or ctx ends. Both ends return nil.
func Run(ctx context.Context, server *mcpsdk.Server, stdin io.Reader, stdout io.Writer) error {
	transport := &mcpsdk.IOTransport{Reader: io.NopCloser(stdin), Writer: nopWriteCloser{stdout}}

	err := server.Run(ctx, transport)
	if ctx.Err() != nil {
		return nil
	}

	return err
}

type nopWriteCloser struct {
	io.Writer
}

func (nopWriteCloser) Close() error { return nil }

func sdkTool(tool tools.Tool) *mcpsdk.Tool {
	isExternal := tool.SideEffect == tools.SideEffectExternal
	isOpenWorld := isExternal || tool.OpenWorld

	return &mcpsdk.Tool{
		Name:         tool.Name,
		Title:        tool.Title,
		Description:  tool.Description,
		InputSchema:  tool.InputSchema,
		OutputSchema: tool.OutputSchema,
		Annotations: &mcpsdk.ToolAnnotations{
			ReadOnlyHint:    tool.SideEffect == tools.SideEffectRead,
			DestructiveHint: &isExternal,
			OpenWorldHint:   &isOpenWorld,
		},
	}
}

// handlerFor returns errors of the tool as tool results, not as protocol errors, so that the model sees them and can
// correct the call.
func handlerFor(logger *slog.Logger, calls *logging.Calls, tool tools.Tool) mcpsdk.ToolHandler {
	return func(ctx context.Context, request *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		ctx = calls.Start(ctx)
		started := time.Now()
		output, err := tool.Call(ctx, request.Params.Arguments)
		attrs := toolCallAttrs(tool, request.Params.Arguments, time.Since(started), err)
		logger.LogAttrs(ctx, slog.LevelInfo, "tool call", attrs...)

		if err != nil {
			return &mcpsdk.CallToolResult{
				Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: err.Error()}},
				IsError: true,
			}, nil
		}

		text, err := json.Marshal(output)
		if err != nil {
			return nil, fmt.Errorf("encode the result of %s: %w", tool.Name, err)
		}

		return &mcpsdk.CallToolResult{
			Content:           []mcpsdk.Content{&mcpsdk.TextContent{Text: string(text)}},
			StructuredContent: json.RawMessage(text),
		}, nil
	}
}

// toolCallAttrs gives the attributes of the log line of a tool call. Of the arguments, it gives only the fields that
// the tool allows in the log.
func toolCallAttrs(tool tools.Tool, arguments json.RawMessage, duration time.Duration, err error) []slog.Attr {
	attrs := []slog.Attr{slog.String("tool", tool.Name), slog.String("class", string(tool.SideEffect))}

	if input := loggedInputOf(tool.LoggedInputs, arguments); len(input) > 0 {
		attrs = append(attrs, slog.GroupAttrs("input", input...))
	}

	attrs = append(attrs, slog.Int64("duration_ms", duration.Milliseconds()))

	if err != nil {
		attrs = append(attrs, slog.Any("error", err))
	}

	return attrs
}

func loggedInputOf(names []string, arguments json.RawMessage) []slog.Attr {
	var fields map[string]any
	if err := json.Unmarshal(arguments, &fields); err != nil {
		return nil
	}

	var input []slog.Attr

	for _, name := range names {
		if value, ok := fields[name]; ok {
			input = append(input, slog.Any(name, value))
		}
	}

	return input
}

// clientLogger logs the client one time, after the first request that tells who the client is: initialize in the
// older protocols, and the first request in the protocols without initialize. The server serves one client over
// stdio, so one line is enough.
func clientLogger(logger *slog.Logger) mcpsdk.Middleware {
	return func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		var once sync.Once

		return func(ctx context.Context, method string, request mcpsdk.Request) (mcpsdk.Result, error) {
			result, err := next(ctx, method, request)

			if session, ok := request.GetSession().(*mcpsdk.ServerSession); ok {
				if params := session.InitializeParams(); params != nil {
					once.Do(func() { logger.InfoContext(ctx, "client connected", clientAttrs(params)...) })
				}
			}

			return result, err
		}
	}
}

func clientAttrs(params *mcpsdk.InitializeParams) []any {
	var attrs []any
	if client := params.ClientInfo; client != nil {
		attrs = append(attrs, "client", client.Name, "client_version", client.Version)
	}

	return append(attrs, "protocol", params.ProtocolVersion)
}

func sdkPrompt(prompt guidance.Prompt) *mcpsdk.Prompt {
	arguments := make([]*mcpsdk.PromptArgument, len(prompt.Arguments))
	for i, argument := range prompt.Arguments {
		arguments[i] = &mcpsdk.PromptArgument{
			Name:        argument.Name,
			Description: argument.Description,
			Required:    argument.Required,
		}
	}

	return &mcpsdk.Prompt{
		Name:        prompt.Name,
		Title:       prompt.Title,
		Description: prompt.Description,
		Arguments:   arguments,
	}
}

func promptHandlerFor(prompt guidance.Prompt) mcpsdk.PromptHandler {
	return func(_ context.Context, request *mcpsdk.GetPromptRequest) (*mcpsdk.GetPromptResult, error) {
		message := &mcpsdk.PromptMessage{
			Role:    "user",
			Content: &mcpsdk.TextContent{Text: prompt.Text(request.Params.Arguments)},
		}

		return &mcpsdk.GetPromptResult{Description: prompt.Description, Messages: []*mcpsdk.PromptMessage{message}}, nil
	}
}
