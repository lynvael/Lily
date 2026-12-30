package mcptools

import (
	"context"
	"errors"
	"fmt"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/mcp"
	"github.com/lynvael/Lily/internal/tools"
)

type mcpToolAdapter struct {
	manager    *mcp.Manager
	definition mcp.Definition
}

var _ tools.Tool[conversationapp.ReplyEvent] = (*mcpToolAdapter)(nil)

func (t *mcpToolAdapter) Definition() tools.Definition {
	label := t.definition.Label
	if label == "" {
		label = t.definition.Name
	}
	return tools.Definition{
		Name:        t.definition.Name,
		Description: t.definition.Description,
		Parameters:  t.definition.Parameters,
		Binding:     t.definition.Binding,
		Metadata: &tools.SemanticMetadata{
			Kind:  "mcp",
			Label: label,
			Group: t.definition.Group,
		},
	}
}

func (t *mcpToolAdapter) Execute(
	ctx context.Context,
	call tools.Call,
) (tools.Result[conversationapp.ReplyEvent], error) {
	if call.Name != t.definition.Name {
		return tools.Result[conversationapp.ReplyEvent]{}, errors.New("mcp: tool is not available")
	}
	result, err := t.manager.Call(ctx, mcp.Call{
		ID:        call.ID,
		Name:      t.definition.Name,
		Arguments: call.Arguments,
		Binding:   call.Binding,
	})
	if err != nil {
		return tools.Result[conversationapp.ReplyEvent]{}, err
	}
	return tools.Result[conversationapp.ReplyEvent]{
		Content: result.Content,
		IsError: result.IsError,
	}, nil
}

type combinedToolRegistry struct {
	base tools.Registry[conversationapp.ReplyEvent]
	mcp  *mcp.Manager
}

// NewRegistry combines the standalone base registry with MCP tools behind one
// binding-aware registry.
func NewRegistry(
	base tools.Registry[conversationapp.ReplyEvent],
	mcpManager *mcp.Manager,
) tools.Registry[conversationapp.ReplyEvent] {
	if base == nil && mcpManager == nil {
		return tools.NewRegistry[conversationapp.ReplyEvent]()
	}
	return &combinedToolRegistry{base: base, mcp: mcpManager}
}

func (r *combinedToolRegistry) globalAccess() (bool, string) {
	if r.mcp == nil {
		return true, ""
	}
	enabled, generation := r.mcp.GlobalAccess()
	if !enabled {
		return false, ""
	}
	return true, fmt.Sprintf("builtin:%d", generation)
}

func (r *combinedToolRegistry) Definitions() []tools.Definition {
	enabled, binding := r.globalAccess()
	if !enabled {
		return []tools.Definition{}
	}
	definitions := make([]tools.Definition, 0)
	if r.base != nil {
		for _, definition := range r.base.Definitions() {
			definition.Binding = binding
			definitions = append(definitions, definition)
		}
	}
	if r.mcp != nil {
		for _, definition := range r.mcp.Definitions() {
			definitions = append(definitions, mcpDefinitionToTools(definition))
		}
	}
	return definitions
}

// Lookup stays bound-only: MCP tools and built-ins are resolved through
// LookupBound so a stale reply cannot bypass its captured instance binding.
func (r *combinedToolRegistry) Lookup(string) (tools.Tool[conversationapp.ReplyEvent], bool) {
	return nil, false
}

func (r *combinedToolRegistry) LookupBound(
	name, binding string,
) (tools.Tool[conversationapp.ReplyEvent], bool) {
	enabled, baseBinding := r.globalAccess()
	if !enabled {
		return nil, false
	}
	if r.base != nil {
		if tool, ok := r.base.Lookup(name); ok {
			if binding != baseBinding {
				return nil, false
			}
			return tool, true
		}
	}
	if r.mcp != nil {
		definition, ok := r.mcp.LookupBound(name, binding)
		if !ok {
			return nil, false
		}
		return &mcpToolAdapter{manager: r.mcp, definition: definition}, true
	}
	return nil, false
}

func mcpDefinitionToTools(definition mcp.Definition) tools.Definition {
	return tools.Definition{
		Name:        definition.Name,
		Description: definition.Description,
		Parameters:  definition.Parameters,
		Binding:     definition.Binding,
		Metadata: &tools.SemanticMetadata{
			Kind:  "mcp",
			Label: definition.Label,
			Group: definition.Group,
		},
	}
}
