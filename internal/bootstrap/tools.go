package bootstrap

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

func newToolExecutor(
	custom tools.Registry[conversationapp.ReplyEvent],
) convports.ToolExecutor[conversationapp.ReplyEvent] {
	return &toolExecutorAdapter{
		registry: tools.NewDefaultRegistry[conversationapp.ReplyEvent](custom),
	}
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
		})
	}
	return out
}

func (a *toolExecutorAdapter) Execute(
	ctx context.Context,
	call convports.ToolCall,
	create convports.ToolCreateConversationFunc,
) convports.ToolResult[conversationapp.ReplyEvent] {
	result := tools.Execute(
		ctx,
		a.registry,
		tools.Call{
			ID:        call.ID,
			Name:      call.Name,
			Arguments: call.Arguments,
		},
		translateCreateConversation(create),
	)
	return convports.ToolResult[conversationapp.ReplyEvent]{
		Content: result.Content,
		IsError: result.IsError,
		Events:  result.Events,
	}
}

func translateCreateConversation(
	create convports.ToolCreateConversationFunc,
) tools.CreateConversationFunc {
	if create == nil {
		return nil
	}
	return func(ctx context.Context, title string) (string, error) {
		return create(ctx, title)
	}
}
