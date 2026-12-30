// Package toolsexecutor adapts the composed tools registry to conversation's
// tool executor port.
package toolsexecutor

import (
	"context"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/tools"
)

type toolExecutorAdapter struct {
	registry tools.Registry[conversationapp.ReplyEvent]
}

var _ convports.ToolExecutor[conversationapp.ReplyEvent] = (*toolExecutorAdapter)(nil)

// NewExecutor adapts a tools registry to conversation's tool executor port.
func NewExecutor(
	registry tools.Registry[conversationapp.ReplyEvent],
) convports.ToolExecutor[conversationapp.ReplyEvent] {
	if registry == nil {
		registry = tools.NewRegistry[conversationapp.ReplyEvent]()
	}
	return &toolExecutorAdapter{registry: registry}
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
