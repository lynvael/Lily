// Package mcptools adapts the MCP runtime as a toolpool source.
package mcptools

import (
	"context"
	"errors"

	"github.com/lynvael/Lily/internal/mcp"
	"github.com/lynvael/Lily/internal/toolpool"
	"github.com/lynvael/Lily/internal/tools"
)

const sourceID = "mcp"

type source[Event any] struct {
	manager *mcp.Manager
}

var _ toolpool.Source[any] = (*source[any])(nil)

// NewSource adapts the MCP manager as a toolpool source.
func NewSource[Event any](manager *mcp.Manager) toolpool.Source[Event] {
	return &source[Event]{manager: manager}
}

func (s *source[Event]) SourceID() string {
	return sourceID
}

func (s *source[Event]) Definitions() []tools.Definition {
	if s.manager == nil {
		return []tools.Definition{}
	}
	definitions := s.manager.Definitions()
	out := make([]tools.Definition, 0, len(definitions))
	for _, definition := range definitions {
		out = append(out, mcpDefinitionToTools(definition))
	}
	return out
}

func (s *source[Event]) LookupBound(name, binding string) (tools.Tool[Event], bool) {
	if s.manager == nil {
		return nil, false
	}
	definition, ok := s.manager.LookupBound(name, binding)
	if !ok {
		return nil, false
	}
	return &mcpToolAdapter[Event]{manager: s.manager, definition: definition}, true
}

type mcpToolAdapter[Event any] struct {
	manager    *mcp.Manager
	definition mcp.Definition
}

var _ tools.Tool[any] = (*mcpToolAdapter[any])(nil)

func (t *mcpToolAdapter[Event]) Definition() tools.Definition {
	return mcpDefinitionToTools(t.definition)
}

func (t *mcpToolAdapter[Event]) Execute(
	ctx context.Context,
	call tools.Call,
) (tools.Result[Event], error) {
	if call.Name != t.definition.Name {
		return tools.Result[Event]{}, errors.New("mcp: tool is not available")
	}
	result, err := t.manager.Call(ctx, mcp.Call{
		ID:        call.ID,
		Name:      t.definition.Name,
		Arguments: call.Arguments,
		Binding:   call.Binding,
	})
	if err != nil {
		return tools.Result[Event]{}, err
	}
	return tools.Result[Event]{
		Content: result.Content,
		IsError: result.IsError,
	}, nil
}

func mcpDefinitionToTools(definition mcp.Definition) tools.Definition {
	label := definition.Label
	if label == "" {
		label = definition.Name
	}
	return tools.Definition{
		Name:        definition.Name,
		Description: definition.Description,
		Parameters:  definition.Parameters,
		Binding:     definition.Binding,
		Metadata: &tools.SemanticMetadata{
			Kind:  "mcp",
			Label: label,
			Group: definition.Group,
		},
	}
}
