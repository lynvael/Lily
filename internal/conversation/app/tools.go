package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/lynvael/Lily/internal/conversation/ports"
)

// AppTool is an application capability exposed to the model as a function.
type AppTool interface {
	Definition() ports.ToolDefinition
	Execute(ctx context.Context, call ports.ToolCall) (ToolResult, error)
}

// ToolResult is the outcome of an app tool execution.
type ToolResult struct {
	Content string // returned to the model as the tool message content (JSON by convention)
	IsError bool
	// Events are emitted on the active reply stream when the tool succeeds.
	Events []ReplyEvent
}

// ToolRegistry lists tool definitions and resolves tools by name.
type ToolRegistry interface {
	Definitions() []ports.ToolDefinition
	Lookup(name string) (AppTool, bool)
}

type toolRegistry struct {
	tools  []AppTool
	byName map[string]AppTool
}

// NewToolRegistry builds a registry from the given tools; tools with an empty
// name are ignored and the first registration wins on duplicate names.
func NewToolRegistry(tools ...AppTool) ToolRegistry {
	r := &toolRegistry{byName: make(map[string]AppTool, len(tools))}
	for _, tool := range tools {
		if tool == nil {
			continue
		}
		name := tool.Definition().Name
		if name == "" {
			continue
		}
		if _, exists := r.byName[name]; exists {
			continue
		}
		r.tools = append(r.tools, tool)
		r.byName[name] = tool
	}
	return r
}

var _ ToolRegistry = (*toolRegistry)(nil)

func (r *toolRegistry) Definitions() []ports.ToolDefinition {
	defs := make([]ports.ToolDefinition, 0, len(r.tools))
	for _, tool := range r.tools {
		defs = append(defs, tool.Definition())
	}
	return defs
}

func (r *toolRegistry) Lookup(name string) (AppTool, bool) {
	tool, ok := r.byName[name]
	return tool, ok
}

// overlayRegistry puts primary tools in front of fallback tools; a primary
// tool with the same name shadows the fallback one.
type overlayRegistry struct {
	primary  ToolRegistry
	fallback ToolRegistry
}

var _ ToolRegistry = overlayRegistry{}

func (r overlayRegistry) Definitions() []ports.ToolDefinition {
	primaryDefs := r.primary.Definitions()
	shadowed := make(map[string]struct{}, len(primaryDefs))
	defs := make([]ports.ToolDefinition, 0, len(primaryDefs)+1)
	for _, def := range primaryDefs {
		defs = append(defs, def)
		shadowed[def.Name] = struct{}{}
	}
	for _, def := range r.fallback.Definitions() {
		if _, ok := shadowed[def.Name]; ok {
			continue
		}
		defs = append(defs, def)
	}
	return defs
}

func (r overlayRegistry) Lookup(name string) (AppTool, bool) {
	if tool, ok := r.primary.Lookup(name); ok {
		return tool, true
	}
	return r.fallback.Lookup(name)
}

const createConversationToolName = "create_conversation"

var createConversationParameters = json.RawMessage(
	`{"type":"object","properties":{"title":{"type":"string","maxLength":200}},"required":["title"]}`,
)

// createConversationTool is stateless: it creates a conversation and returns
// the stream event for the turn to emit.
type createConversationTool struct {
	service *Service
}

var _ AppTool = (*createConversationTool)(nil)

func (t *createConversationTool) Definition() ports.ToolDefinition {
	return ports.ToolDefinition{
		Name:        createConversationToolName,
		Description: "Create a new conversation for a new topic and return its id and title.",
		Parameters:  createConversationParameters,
	}
}

func (t *createConversationTool) Execute(ctx context.Context, call ports.ToolCall) (ToolResult, error) {
	// Missing title defaults to defaultTitle below; an explicit null or a
	// non-string title is an argument error.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(call.Arguments), &fields); err != nil {
		return ToolResult{}, fmt.Errorf("create_conversation: parse arguments: %w", err)
	}
	var title string
	if rawTitle, ok := fields["title"]; ok {
		if bytes.Equal(bytes.TrimSpace(rawTitle), []byte("null")) {
			return ToolResult{}, errors.New("create_conversation: title must be a string")
		}
		if err := json.Unmarshal(rawTitle, &title); err != nil {
			return ToolResult{}, fmt.Errorf("create_conversation: parse title: %w", err)
		}
	}
	conv, err := t.service.CreateConversation(ctx, title)
	if err != nil {
		return ToolResult{}, fmt.Errorf("create_conversation: %w", err)
	}
	content, err := json.Marshal(createConversationResult{
		ConversationID: string(conv.ID()),
		Title:          conv.Title(),
	})
	if err != nil {
		return ToolResult{}, fmt.Errorf("create_conversation: encode result: %w", err)
	}
	return ToolResult{
		Content: string(content),
		Events: []ReplyEvent{{
			Kind:           ReplyConversationCreated,
			ConversationID: conv.ID(),
			Title:          conv.Title(),
		}},
	}, nil
}

type createConversationResult struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
}

func errorToolResult(message string) ToolResult {
	return ToolResult{
		Content: encodeToolError(message),
		IsError: true,
	}
}

func encodeToolError(message string) string {
	data, err := json.Marshal(struct {
		Error string `json:"error"`
	}{Error: message})
	if err != nil {
		return message
	}
	return string(data)
}

// isJSONObject validates tool arguments before execution. An empty string is
// rejected too: arguments must be a complete JSON object ("{}" for no-arg
// tools), so a create_conversation call with empty arguments becomes an error
// tool result instead of silently creating a conversation.
func isJSONObject(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") {
		return false
	}
	return json.Valid([]byte(trimmed))
}
