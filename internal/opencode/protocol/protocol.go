// Package protocol parses OpenCode REST message pages and reconciles the final
// reply for one outstanding prompt per session. It performs no transport.
package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// MessageType is an OpenCode session message type.
type MessageType string

const (
	MessageUser      MessageType = "user"
	MessageAssistant MessageType = "assistant"
	MessageIdle      MessageType = "idle"
)

// Outcome is the terminal outcome carried by an idle message.
type Outcome string

const (
	OutcomeSucceeded   Outcome = "succeeded"
	OutcomeFailed      Outcome = "failed"
	OutcomeInterrupted Outcome = "interrupted"
)

// Message is the minimal REST message shape needed for reconciliation.
// Text holds the user's text or the concatenated assistant text parts only;
// reasoning and tool payloads are discarded during parsing.
type Message struct {
	ID      string
	Type    MessageType
	Text    string
	Outcome Outcome
	Finish  string
}

// Cursor is the opaque page cursor pair returned by the message endpoint.
type Cursor struct {
	Previous string
	Next     string
}

// Page is one REST message page. Messages must be chronological.
type Page struct {
	Messages []Message
	Cursor   Cursor
}

// Result is the reconciled outcome for the anchored prompt.
type Result struct {
	Outcome Outcome
	Text    string
}

var (
	ErrMalformedPage        = errors.New("opencode protocol: malformed message page")
	ErrRepeatedCursor       = errors.New("opencode protocol: repeated page cursor")
	ErrDuplicateMessageID   = errors.New("opencode protocol: duplicate message id")
	ErrUnknownBoundary      = errors.New("opencode protocol: unknown message boundary")
	ErrMissingAnchor        = errors.New("opencode protocol: prompt anchor not found")
	ErrAmbiguous            = errors.New("opencode protocol: ambiguous prompt history")
	ErrNoTerminalIdle       = errors.New("opencode protocol: no terminal idle after prompt")
	ErrAssistantNotFinished = errors.New("opencode protocol: final assistant did not finish with stop")
	ErrNoFinalText          = errors.New("opencode protocol: no identifiable final text")
)

type rawPage struct {
	Data   *[]rawMessage `json:"data"`
	Cursor *rawCursor    `json:"cursor"`
}

type rawCursor struct {
	Previous *string `json:"previous"`
	Next     *string `json:"next"`
}

type rawMessage struct {
	ID      string       `json:"id"`
	Type    string       `json:"type"`
	Text    string       `json:"text"`
	Outcome string       `json:"outcome"`
	Finish  string       `json:"finish"`
	Content []rawContent `json:"content"`
}

type rawContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ParsePage parses a message-list response body and keeps only fields used by
// reconciliation.
func ParsePage(data []byte) (Page, error) {
	var raw rawPage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Page{}, fmt.Errorf("%w: %v", ErrMalformedPage, err)
	}
	if raw.Data == nil || raw.Cursor == nil {
		return Page{}, fmt.Errorf("%w: missing data or cursor", ErrMalformedPage)
	}

	page := Page{
		Messages: make([]Message, 0, len(*raw.Data)),
		Cursor: Cursor{
			Previous: stringValue(raw.Cursor.Previous),
			Next:     stringValue(raw.Cursor.Next),
		},
	}
	for _, item := range *raw.Data {
		message, err := parseMessage(item)
		if err != nil {
			return Page{}, err
		}
		page.Messages = append(page.Messages, message)
	}
	return page, nil
}

// Reconcile finds the exact prompt anchor in chronological pages and requires a
// subsequent terminal idle. Callers must supply history from the session
// beginning or from a known idle boundary; truncation before the first message
// cannot be detected. Unknown message types, duplicate IDs, interleaved users,
// and multiple assistants fail closed. Interrupted and failed outcomes carry no
// partial text.
func Reconcile(promptID string, pages []Page) (Result, error) {
	messages, err := flattenPages(pages)
	if err != nil {
		return Result{}, err
	}
	if err := validateMessages(messages); err != nil {
		return Result{}, err
	}

	anchor := -1
	for index, message := range messages {
		if message.Type == MessageUser && message.ID == promptID {
			anchor = index
			break
		}
	}
	if anchor < 0 {
		return Result{}, ErrMissingAnchor
	}
	if err := requireAnchorBoundary(messages, anchor); err != nil {
		return Result{}, err
	}

	var assistant *Message
	for _, message := range messages[anchor+1:] {
		switch message.Type {
		case MessageUser:
			return Result{}, ErrAmbiguous
		case MessageAssistant:
			if assistant != nil {
				return Result{}, ErrAmbiguous
			}
			copied := message
			assistant = &copied
		case MessageIdle:
			switch message.Outcome {
			case OutcomeSucceeded:
				if assistant == nil {
					return Result{}, ErrNoFinalText
				}
				if assistant.Finish != "stop" {
					return Result{}, fmt.Errorf("%w: finish %q", ErrAssistantNotFinished, assistant.Finish)
				}
				if strings.TrimSpace(assistant.Text) == "" {
					return Result{}, ErrNoFinalText
				}
				return Result{Outcome: OutcomeSucceeded, Text: assistant.Text}, nil
			case OutcomeFailed, OutcomeInterrupted:
				return Result{Outcome: message.Outcome}, nil
			default:
				return Result{}, fmt.Errorf("%w: unknown idle outcome %q", ErrMalformedPage, message.Outcome)
			}
		default:
			return Result{}, fmt.Errorf("%w: %s", ErrUnknownBoundary, message.Type)
		}
	}
	return Result{}, ErrNoTerminalIdle
}

func parseMessage(raw rawMessage) (Message, error) {
	if raw.ID == "" || raw.Type == "" {
		return Message{}, fmt.Errorf("%w: message id or type missing", ErrMalformedPage)
	}
	message := Message{
		ID:      raw.ID,
		Type:    MessageType(raw.Type),
		Outcome: Outcome(raw.Outcome),
		Finish:  raw.Finish,
	}
	switch message.Type {
	case MessageAssistant:
		var text strings.Builder
		for _, part := range raw.Content {
			if part.Type == "text" {
				text.WriteString(part.Text)
			}
		}
		message.Text = text.String()
	case MessageUser:
		message.Text = raw.Text
	case MessageIdle:
		switch message.Outcome {
		case OutcomeSucceeded, OutcomeFailed, OutcomeInterrupted:
		default:
			return Message{}, fmt.Errorf("%w: unknown idle outcome %q", ErrMalformedPage, message.Outcome)
		}
	}
	return message, nil
}

func validateMessages(messages []Message) error {
	seenIDs := make(map[string]struct{}, len(messages))
	for _, message := range messages {
		if _, exists := seenIDs[message.ID]; exists {
			return fmt.Errorf("%w: %s", ErrDuplicateMessageID, message.ID)
		}
		seenIDs[message.ID] = struct{}{}
		switch message.Type {
		case MessageUser, MessageAssistant, MessageIdle:
		default:
			return fmt.Errorf("%w: %s", ErrUnknownBoundary, message.Type)
		}
	}
	return nil
}

func requireAnchorBoundary(messages []Message, anchor int) error {
	for index := anchor - 1; index >= 0; index-- {
		switch messages[index].Type {
		case MessageIdle:
			return nil
		case MessageUser:
			return ErrAmbiguous
		case MessageAssistant:
		default:
			return fmt.Errorf("%w: %s", ErrUnknownBoundary, messages[index].Type)
		}
	}
	if anchor == 0 {
		return nil
	}
	return ErrAmbiguous
}

func flattenPages(pages []Page) ([]Message, error) {
	var messages []Message
	seenNext := make(map[string]struct{})
	for _, page := range pages {
		if next := page.Cursor.Next; next != "" {
			if _, exists := seenNext[next]; exists {
				return nil, ErrRepeatedCursor
			}
			seenNext[next] = struct{}{}
		}
		messages = append(messages, page.Messages...)
	}
	return messages, nil
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
