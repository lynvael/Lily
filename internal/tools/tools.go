// Package tools implements standalone app tools exposed to the model:
// definitions, registries, validation and execution. It has no built-in tools
// and no persistence.
package tools

import (
	"context"
	"encoding/json"
)

// SemanticMetadata is optional trusted open-vocabulary metadata declared by a
// tool registration. Presentation falls back to the generic action form or the
// tool name for missing or unknown values; provider payloads never supply it.
type SemanticMetadata struct {
	Kind  string
	Label string
	Icon  string
	Group string
}

// Definition describes an app tool offered to the model.
type Definition struct {
	Name        string
	Description string
	Parameters  json.RawMessage
	Metadata    *SemanticMetadata
	// Binding identifies the concrete offered tool instance while Name stays
	// the stable tool id.
	Binding string
}

// Call is one complete tool call requested by the model.
type Call struct {
	ID        string
	Name      string
	Arguments string
	Binding   string
}

// Result is the outcome of one app tool execution.
type Result[Event any] struct {
	Content string // returned to the model as the tool message content (JSON by convention)
	IsError bool
	// Events are emitted on the active reply stream when the tool succeeds.
	Events []Event
}

// Tool is an application capability exposed to the model as a function.
type Tool[Event any] interface {
	Definition() Definition
	Execute(ctx context.Context, call Call) (Result[Event], error)
}

// Registry lists tool definitions and resolves tools by name.
type Registry[Event any] interface {
	Definitions() []Definition
	Lookup(name string) (Tool[Event], bool)
}

type registry[Event any] struct {
	tools  []Tool[Event]
	byName map[string]Tool[Event]
}

// NewRegistry builds a registry from the given tools; tools with an empty
// name are ignored and the first registration wins on duplicate names.
func NewRegistry[Event any](tools ...Tool[Event]) Registry[Event] {
	r := &registry[Event]{byName: make(map[string]Tool[Event], len(tools))}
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

var _ Registry[any] = (*registry[any])(nil)

func (r *registry[Event]) Definitions() []Definition {
	defs := make([]Definition, 0, len(r.tools))
	for _, tool := range r.tools {
		defs = append(defs, tool.Definition())
	}
	return defs
}

func (r *registry[Event]) Lookup(name string) (Tool[Event], bool) {
	tool, ok := r.byName[name]
	return tool, ok
}
