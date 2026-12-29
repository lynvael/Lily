package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

const createConversationToolName = "create_conversation"

var createConversationParameters = json.RawMessage(
	`{"type":"object","properties":{"title":{"type":"string","maxLength":200}},"required":["title"]}`,
)

// CreateConversationFunc asks the active generation to create and move the
// exchange for the built-in create_conversation tool and returns the committed
// result content.
type CreateConversationFunc func(ctx context.Context, title string) (string, error)

// createConversationTool is stateless: it validates the arguments and asks the
// active generation to create and move the exchange.
type createConversationTool[Event any] struct{}

var _ Tool[any] = (*createConversationTool[any])(nil)

func (t *createConversationTool[Event]) Definition() Definition {
	return Definition{
		Name:        createConversationToolName,
		Description: "Create a new conversation for a new topic and return its id and title.",
		Parameters:  createConversationParameters,
		Metadata: &SemanticMetadata{
			Kind:  "conversation",
			Label: "Create conversation",
			Icon:  "message-square-plus",
			Group: "conversation",
		},
	}
}

func (t *createConversationTool[Event]) Execute(
	ctx context.Context,
	call Call,
) (Result[Event], error) {
	return t.call(ctx, call, nil)
}

func (t *createConversationTool[Event]) call(
	ctx context.Context,
	call Call,
	create CreateConversationFunc,
) (Result[Event], error) {
	title, err := parseCreateConversationTitle(call.Arguments)
	if err != nil {
		return Result[Event]{}, err
	}
	if create == nil {
		return Result[Event]{}, errors.New("create_conversation: no active generation")
	}
	content, err := create(ctx, title)
	if err != nil {
		return Result[Event]{}, fmt.Errorf("create_conversation: %w", err)
	}
	return Result[Event]{Content: content}, nil
}

// parseCreateConversationTitle validates the call arguments and returns the
// requested title. Normalization and defaulting happen when the destination
// is built.
func parseCreateConversationTitle(arguments string) (string, error) {
	// Missing title defaults to defaultTitle later; an explicit null or a
	// non-string title is an argument error.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(arguments), &fields); err != nil {
		return "", fmt.Errorf("create_conversation: parse arguments: %w", err)
	}
	var title string
	if rawTitle, ok := fields["title"]; ok {
		if bytes.Equal(bytes.TrimSpace(rawTitle), []byte("null")) {
			return "", errors.New("create_conversation: title must be a string")
		}
		if err := json.Unmarshal(rawTitle, &title); err != nil {
			return "", fmt.Errorf("create_conversation: parse title: %w", err)
		}
	}
	return title, nil
}
