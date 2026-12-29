// Package tools implements app tools exposed to the model: definitions,
// registries, validation, execution and the built-in create_conversation tool.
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
}

// Call is one complete tool call requested by the model.
type Call struct {
	ID        string
	Name      string
	Arguments string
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

// overlayRegistry puts primary tools in front of fallback tools; a primary
// tool with the same name shadows the fallback one.
type overlayRegistry[Event any] struct {
	primary  Registry[Event]
	fallback Registry[Event]
}

// NewDefaultRegistry returns the built-in create_conversation registry with
// custom tools overlaid first; a custom tool with the same name shadows the
// built-in.
func NewDefaultRegistry[Event any](custom Registry[Event]) Registry[Event] {
	builtin := NewRegistry[Event](&createConversationTool[Event]{})
	if custom == nil {
		return builtin
	}
	return overlayRegistry[Event]{primary: custom, fallback: builtin}
}

var _ Registry[any] = overlayRegistry[any]{}

func (r overlayRegistry[Event]) Definitions() []Definition {
	primaryDefs := r.primary.Definitions()
	shadowed := make(map[string]struct{}, len(primaryDefs))
	defs := make([]Definition, 0, len(primaryDefs)+1)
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

func (r overlayRegistry[Event]) Lookup(name string) (Tool[Event], bool) {
	if tool, ok := r.primary.Lookup(name); ok {
		return tool, true
	}
	return r.fallback.Lookup(name)
}
