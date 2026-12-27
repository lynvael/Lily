package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func TestCreateConversationToolDefinition(t *testing.T) {
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	collect(t, stream)

	require.Len(t, *requests, 1)
	require.Len(t, (*requests)[0].Tools, 1)
	def := (*requests)[0].Tools[0]
	require.Equal(t, "create_conversation", def.Name)
	require.NotEmpty(t, def.Description)
	require.JSONEq(t,
		`{"type":"object","properties":{"title":{"type":"string","maxLength":200}},"required":["title"]}`,
		string(def.Parameters),
	)
}

func TestCreateConversationTool(t *testing.T) {
	overlong := strings.Repeat("a", 201)
	tests := []struct {
		name        string
		arguments   string
		wantTitle   string
		wantCreated bool
	}{
		{name: "title provided", arguments: `{"title":"New topic"}`, wantTitle: "New topic", wantCreated: true},
		{name: "title trimmed", arguments: `{"title":"  Spaced  "}`, wantTitle: "Spaced", wantCreated: true},
		{name: "empty title defaults", arguments: `{"title":""}`, wantTitle: "New conversation", wantCreated: true},
		{name: "missing title defaults", arguments: `{}`, wantTitle: "New conversation", wantCreated: true},
		{name: "title too long", arguments: fmt.Sprintf(`{"title":%q}`, overlong)},
		{name: "title null rejected", arguments: `{"title":null}`},
		{name: "title wrong type", arguments: `{"title":123}`},
		{name: "title bool rejected", arguments: `{"title":true}`},
		{name: "invalid json arguments", arguments: `{"title":`},
		{name: "empty arguments rejected", arguments: ``},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, requests := newRequestsRecorder(
				[]ports.ChatChunk{
					scriptedToolCallChunk("call_1", "create_conversation", tc.arguments, ports.FinishToolCalls),
				},
				[]ports.ChatChunk{{TextDelta: "Done.", FinishReason: ports.FinishStop}},
			)
			svc, _, _ := setup(t, model)
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "make a new chat",
			})
			require.NoError(t, err)
			events := collect(t, stream)
			toolMsg := lastToolMessage(t, *requests)

			if !tc.wantCreated {
				require.Equal(t, []app.ReplyEventKind{
					app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyDelta, app.ReplyDone,
				}, kinds(events))
				var errPayload struct {
					Error string `json:"error"`
				}
				require.NoError(t, json.Unmarshal([]byte(toolMsg.Content), &errPayload))
				require.NotEmpty(t, errPayload.Error)

				summaries, err := svc.ListConversations(context.Background())
				require.NoError(t, err)
				require.Len(t, summaries, 1)
				return
			}

			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted,
				app.ReplyToolCall,
				app.ReplyConversationCreated,
				app.ReplyToolCall,
				app.ReplyDelta,
				app.ReplyDone,
			}, kinds(events))
			created := events[2]
			require.Equal(t, tc.wantTitle, created.Title)
			require.NoError(t, created.ConversationID.Validate())
			require.NotEqual(t, id, created.ConversationID)
			require.Equal(t, id, created.OriginConversationID)
			require.True(t, created.OriginDeleted)
			require.Equal(t, events[0].MessageID, created.MessageID)
			require.Equal(t, events[0].UserMessageIDs, created.UserMessageIDs)
			require.Len(t, created.Exchange, 2)
			require.Equal(t, domain.RoleUser, created.Exchange[0].Role())
			require.Equal(t, domain.RoleAssistant, created.Exchange[1].Role())
			require.Equal(t, created.MessageID, created.Exchange[1].ID())
			require.Equal(t, "make a new chat", created.Exchange[0].Text())

			newConv, err := svc.GetConversation(context.Background(), created.ConversationID)
			require.NoError(t, err)
			require.Equal(t, tc.wantTitle, newConv.Title())
			require.Len(t, newConv.Messages(), 2)
			require.Equal(t, "make a new chat", newConv.Messages()[0].Text())
			require.Equal(t, "Done.", newConv.Messages()[1].Text())
			require.Equal(t, domain.MessageCompleted, newConv.Messages()[1].Status())

			_, err = svc.GetConversation(context.Background(), id)
			require.ErrorIs(t, err, ports.ErrNotFound)

			var payload struct {
				ConversationID string `json:"conversationId"`
				Title          string `json:"title"`
			}
			require.NoError(t, json.Unmarshal([]byte(toolMsg.Content), &payload))
			require.Equal(t, string(created.ConversationID), payload.ConversationID)
			require.Equal(t, tc.wantTitle, payload.Title)
		})
	}
}

func TestWithToolsShadowsBuiltinCreateConversation(t *testing.T) {
	custom := &fakeTool{definition: ports.ToolDefinition{
		Name:        "create_conversation",
		Description: "custom",
	}}
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"x"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "custom done", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(custom)))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyDelta, app.ReplyDone,
	}, kinds(events))
	require.Len(t, custom.recordedCalls(), 1)
	require.Len(t, (*requests)[0].Tools, 1)
	require.Equal(t, "custom", (*requests)[0].Tools[0].Description)
	require.Equal(t, `{"ok":true}`, lastToolMessage(t, *requests).Content)

	summaries, err := svc.ListConversations(context.Background())
	require.NoError(t, err)
	require.Len(t, summaries, 1)
}

func TestToolTerminalEventsAreSkipped(t *testing.T) {
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(context.Context, ports.ToolCall) (app.ToolResult, error) {
			return app.ToolResult{
				Content: `{"ok":true}`,
				Events: []app.ReplyEvent{
					{Kind: app.ReplyDone, Text: "fake done"},
					{Kind: app.ReplyFailed, Err: errors.New("fake failed")},
					{Kind: app.ReplyCancelled},
					{Kind: app.ReplyConversationCreated, ConversationID: "conv_fake", Title: "Topic"},
				},
			}, nil
		},
	}
	model, _ := newRequestsRecorder(
		[]ports.ChatChunk{scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls)},
		[]ports.ChatChunk{{TextDelta: "real", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(tool)))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyToolCall,
		app.ReplyConversationCreated,
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(events))
	terminals := 0
	for _, ev := range events {
		if ev.Kind == app.ReplyDone || ev.Kind == app.ReplyFailed || ev.Kind == app.ReplyCancelled {
			terminals++
			require.Equal(t, app.ReplyDone, ev.Kind)
			require.Equal(t, "real", ev.Text)
		}
	}
	require.Equal(t, 1, terminals)
}

func TestNewToolRegistry(t *testing.T) {
	first := &fakeTool{definition: ports.ToolDefinition{Name: "dup", Description: "first"}}
	second := &fakeTool{definition: ports.ToolDefinition{Name: "dup", Description: "second"}}
	unnamed := &fakeTool{definition: ports.ToolDefinition{Description: "no name"}}
	other := &fakeTool{definition: ports.ToolDefinition{Name: "other"}}
	registry := app.NewToolRegistry(first, nil, second, unnamed, other)

	defs := registry.Definitions()
	require.Len(t, defs, 2)
	require.Equal(t, "dup", defs[0].Name)
	require.Equal(t, "first", defs[0].Description)
	require.Equal(t, "other", defs[1].Name)

	defs[0].Name = "mutated"
	require.Equal(t, "dup", registry.Definitions()[0].Name)

	tool, ok := registry.Lookup("dup")
	require.True(t, ok)
	require.Same(t, first, tool)
	_, ok = registry.Lookup("missing")
	require.False(t, ok)
}

func lastToolMessage(t *testing.T, requests []ports.ChatRequest) ports.ChatMessage {
	t.Helper()
	require.Len(t, requests, 2)
	messages := requests[1].Messages
	require.Len(t, messages, 3)
	require.Equal(t, domain.RoleTool, messages[2].Role)
	return messages[2]
}
