package nativetools

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/lynvael/Lily/internal/tools"
)

const (
	maxClipboardWriteBytes = 16 * 1024
	maxClipboardReadBytes  = 64 * 1024
)

type clipboardTool struct {
	clipboard Clipboard
}

func newClipboardTool(clipboard Clipboard) *clipboardTool {
	return &clipboardTool{clipboard: clipboard}
}

func (t *clipboardTool) definition() tools.Definition {
	return tools.Definition{
		Name: "clipboard",
		Description: "Read or write plain text in the system clipboard on demand. Use action " +
			"\"read\" or \"write\"; text is required for write and limited to 16 KiB.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"action":{"type":"string",` +
			`"enum":["read","write"],"description":"Clipboard operation"},` +
			`"text":{"type":"string","maxLength":16384,"description":"Plain text for write"}},` +
			`"required":["action"],"additionalProperties":false}`),
		Metadata: nativeMetadata("Clipboard", "clipboard"),
	}
}

type clipboardArguments struct {
	Action string  `json:"action"`
	Text   *string `json:"text"`
}

type clipboardReadResult struct {
	Action    string `json:"action"`
	Text      string `json:"text"`
	Bytes     int    `json:"bytes"`
	Truncated bool   `json:"truncated"`
}

type clipboardWriteResult struct {
	Action  string `json:"action"`
	Bytes   int    `json:"bytes"`
	Written bool   `json:"written"`
}

func (t *clipboardTool) execute(ctx context.Context, raw string) (any, error) {
	var args clipboardArguments
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	switch args.Action {
	case "read":
		if args.Text != nil {
			return nil, errClipboardTextUnexpected
		}
		text, err := t.clipboard.ReadText(ctx)
		if err != nil {
			if cancelled(ctx, err) {
				return nil, errOperationCancelled
			}
			return nil, errClipboardUnavailable
		}
		truncated := false
		if len(text) > maxClipboardReadBytes {
			text = string(trimPartialUTF8Tail([]byte(text[:maxClipboardReadBytes])))
			truncated = true
		}
		return clipboardReadResult{
			Action:    "read",
			Text:      text,
			Bytes:     len(text),
			Truncated: truncated,
		}, nil
	case "write":
		if args.Text == nil {
			return nil, errClipboardTextRequired
		}
		text := *args.Text
		if text == "" {
			return nil, errClipboardTextRequired
		}
		if len(text) > maxClipboardWriteBytes {
			return nil, errClipboardTextTooLarge
		}
		if strings.IndexByte(text, 0) >= 0 {
			return nil, errInvalidArguments
		}
		if err := t.clipboard.WriteText(ctx, text); err != nil {
			if cancelled(ctx, err) {
				return nil, errOperationCancelled
			}
			return nil, errClipboardUnavailable
		}
		return clipboardWriteResult{Action: "write", Bytes: len(text), Written: true}, nil
	default:
		return nil, errClipboardInvalidAction
	}
}
