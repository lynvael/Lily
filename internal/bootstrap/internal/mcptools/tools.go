// Package mcptools adapts the standalone tools registry and MCP runtime to
// conversation's tool executor port and binds MCP tools for one reply.
package mcptools

import (
	"context"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/tools"
)

// toolExecutorAdapter adapts the standalone tools registry to conversation's
// consumer executor port.
type toolExecutorAdapter struct {
	registry tools.Registry[conversationapp.ReplyEvent]
}

var _ convports.ToolExecutor[conversationapp.ReplyEvent] = (*toolExecutorAdapter)(nil)

// NewExecutor adapts a tools registry to conversation's tool executor port.
func NewExecutor(
	custom tools.Registry[conversationapp.ReplyEvent],
) convports.ToolExecutor[conversationapp.ReplyEvent] {
	if custom == nil {
		custom = tools.NewRegistry[conversationapp.ReplyEvent]()
	}
	return &toolExecutorAdapter{registry: custom}
}

func (a *toolExecutorAdapter) Definitions() []convports.ToolDefinition {
	definitions := a.registry.Definitions()
	out := make([]convports.ToolDefinition, 0, len(definitions))
	for _, definition := range definitions {
		var metadata *convdomain.ActivityMetadata
		if definition.Metadata != nil {
			metadata = &convdomain.ActivityMetadata{
				Kind:  definition.Metadata.Kind,
				Label: definition.Metadata.Label,
				Icon:  definition.Metadata.Icon,
				Group: definition.Metadata.Group,
			}
		}
		out = append(out, convports.ToolDefinition{
			Name:        definition.Name,
			Description: definition.Description,
			Parameters:  definition.Parameters,
			Metadata:    metadata,
			Binding:     definition.Binding,
		})
	}
	return out
}

func (a *toolExecutorAdapter) Execute(
	ctx context.Context,
	call convports.ToolCall,
) convports.ToolResult[conversationapp.ReplyEvent] {
	result := tools.Execute(
		ctx,
		a.registry,
		tools.Call{
			ID:        call.ID,
			Name:      call.Name,
			Arguments: call.Arguments,
			Binding:   call.Binding,
		},
	)
	return convports.ToolResult[conversationapp.ReplyEvent]{
		Content: result.Content,
		IsError: result.IsError,
		Events:  result.Events,
	}
}
