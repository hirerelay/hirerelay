// SPDX-License-Identifier: AGPL-3.0-only

// Package tools defines the tools that an AI agent can call. A tool has a JSON Schema for its input and its output, and
// a side-effect class. The MCP server shows the tools to a harness.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
)

// SideEffect tells what a tool changes. The front ends use it to decide what needs the approval of a person.
type SideEffect string

const (
	SideEffectRead     SideEffect = "read"
	SideEffectLocal    SideEffect = "local"
	SideEffectExternal SideEffect = "external"
)

var ErrInvalidArguments = errors.New("invalid arguments")

// Tool is one action that an agent can call. OpenWorld tells that the tool reads from sites outside this computer.
// LoggedInputs names the input fields that the log shows, such as IDs and names. The other fields, such as the text of
// a CV, never go into the log.
type Tool struct {
	Name         string
	Title        string
	Description  string
	SideEffect   SideEffect
	OpenWorld    bool
	LoggedInputs []string
	InputSchema  *jsonschema.Schema
	OutputSchema *jsonschema.Schema
	Call         CallFunc
}

func New(
	jobService JobService,
	jobUseCase JobUseCase,
	watchlistService WatchlistService,
	watchlistUseCase WatchlistUseCase,
	searchUseCase SearchUseCase,
	savedSearchService SavedSearchService,
	savedSearchUseCase SavedSearchUseCase,
	profileService ProfileService,
	applicationUseCase ApplicationUseCase,
) []Tool {
	return []Tool{
		listJobsTool(jobUseCase),
		getJobTool(jobUseCase),
		updateJobTool(jobService),
		addJobTool(jobUseCase),
		searchJobsTool(searchUseCase),
		listWatchlistTool(watchlistService),
		watchCompanyTool(watchlistUseCase),
		unwatchCompanyTool(watchlistService),
		listSearchesTool(savedSearchUseCase),
		saveSearchTool(savedSearchService),
		deleteSearchTool(savedSearchUseCase),
		getProfileTool(profileService),
		saveProfileTool(profileService),
		saveApplicationTool(applicationUseCase),
		markApplicationSentTool(applicationUseCase),
		exportApplicationTool(applicationUseCase),
		listApplicationsTool(applicationUseCase),
	}
}

// CallFunc runs a tool with the JSON arguments from the agent. If the arguments do not match the input type, the error
// wraps ErrInvalidArguments.
type CallFunc func(ctx context.Context, arguments json.RawMessage) (any, error)

// mustNewTool makes the schemas from In and Out and puts handle in a CallFunc. It panics if jsonschema cannot make a
// schema from one of the types.
func mustNewTool[In, Out any](tool Tool, handle func(context.Context, In) (Out, error)) Tool {
	tool.InputSchema = mustSchemaFor[In]()
	tool.OutputSchema = mustSchemaFor[Out]()
	tool.Call = func(ctx context.Context, arguments json.RawMessage) (any, error) {
		var input In
		if err := decodeArguments(arguments, &input); err != nil {
			return nil, err
		}

		return handle(ctx, input)
	}

	return tool
}

func mustSchemaFor[T any]() *jsonschema.Schema {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic(fmt.Sprintf("schema for %T: %v", *new(T), err))
	}

	return schema
}

func decodeArguments(arguments json.RawMessage, input any) error {
	if len(bytes.TrimSpace(arguments)) == 0 {
		return nil
	}

	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(input); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidArguments, err)
	}

	return nil
}

// enumOf gives the values of a string enum for a JSON Schema.
func enumOf[S ~string](values []S) []any {
	enum := make([]any, len(values))
	for i, value := range values {
		enum[i] = string(value)
	}

	return enum
}
