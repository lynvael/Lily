// Package ports declares the Lily context's outbound contracts.
package ports

import "context"

// SendUserMessagesCommand carries one batch of user messages and the pure
// per-turn system prompt composer prepared by Lily for the single dialogue.
type SendUserMessagesCommand struct {
	Texts               []string
	ComposeSystemPrompt func(basePrompt string) string
}

// Generation submits one batch of user messages and returns the dialogue's
// reply stream. Stream is the conversation stream type instantiated by
// bootstrap so Lily does not duplicate its schema.
type Generation[Stream any] interface {
	SendUserMessages(ctx context.Context, cmd SendUserMessagesCommand) (Stream, error)
	CancelReply(ctx context.Context, replyID string) error
}

// SystemInstructions snapshots the ordered enabled system instructions for one
// reply. It is read once per turn before any message is written.
type SystemInstructions interface {
	SystemInstructions(ctx context.Context) ([]string, error)
}
