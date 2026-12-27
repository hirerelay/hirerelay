// SPDX-License-Identifier: AGPL-3.0-only

// Package mcp gives the hirerelay tools to AI harnesses through the Model Context Protocol.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hirerelay/hirerelay/internal/guidance"
	"github.com/hirerelay/hirerelay/internal/tools"
)

func NewServer(logger *slog.Logger, version string, registry []tools.Tool) *mcpsdk.Server {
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

	for _, tool := range registry {
		server.AddTool(sdkTool(tool), handlerFor(logger, tool))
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
func handlerFor(logger *slog.Logger, tool tools.Tool) mcpsdk.ToolHandler {
	return func(ctx context.Context, request *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		output, err := tool.Call(ctx, request.Params.Arguments)
		if err != nil {
			logger.DebugContext(ctx, "tool call failed", "tool", tool.Name, "error", err)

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
