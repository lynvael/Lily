package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func TestSpeechSignalsAcrossMove(t *testing.T) {
	tests := []struct {
		name             string
		firstText        string
		wantFirstHadText bool
		wantFinalText    string
		wantCanonical    string
		wantCommentary   string
	}{
		{
			name:             "first round text then move",
			firstText:        "Before ",
			wantFirstHadText: true,
			wantFinalText:    "After.",
			wantCanonical:    "Before After.",
			wantCommentary:   "Before ",
		},
		{
			name:             "silent first round then move",
			wantFirstHadText: false,
			wantFinalText:    "After.",
			wantCanonical:    "After.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			firstChunks := make([]ports.ChatChunk, 0, 3)
			if tc.firstText != "" {
				firstChunks = append(firstChunks, ports.ChatChunk{TextDelta: tc.firstText})
			}
			firstChunks = append(firstChunks, scriptedToolCallChunk(
				"call_1",
				"create_conversation",
				`{"title":"Moved"}`,
				ports.FinishToolCalls,
			))
			model, _ := newRoundsModel(
				scriptedRound{chunks: firstChunks},
				scriptedRound{chunks: []ports.ChatChunk{
					{TextDelta: tc.wantFinalText},
					{FinishReason: ports.FinishStop},
				}},
			)
			svc, _, _ := setupWithTools(t, model, nil, app.WithClock(steppingClock(1_000_000)))
			originID := createConversation(t, svc)
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: originID,
				Text:           "hi",
			})
			require.NoError(t, err)
			events := collect(t, stream)

			started := firstEventOfKind(t, events, app.ReplyStarted)
			require.NotNil(t, started.Speech)
			require.Equal(t, app.SpeechFirstRound, started.Speech.Signal)
			require.Equal(t, 1, started.Speech.Round)

			moveIndex := -1
			destinationID := originID
			for i, ev := range events {
				if ev.Kind == app.ReplyConversationCreated {
					moveIndex = i
					destinationID = ev.ConversationID
					break
				}
			}
			require.Greater(t, moveIndex, -1)

			boundaryIndex := -1
			for i, ev := range events {
				if ev.Kind != app.ReplyToolCall || ev.Speech == nil {
					continue
				}
				boundaryIndex = i
				require.Equal(t, app.SpeechToolBoundary, ev.Speech.Signal)
				require.Equal(t, 1, ev.Speech.Round)
				require.Equal(t, tc.wantFirstHadText, ev.Speech.FirstRoundHadText)
				require.Equal(t, originID, ev.ConversationID)
				break
			}
			require.Greater(t, boundaryIndex, -1)
			require.Less(t, boundaryIndex, moveIndex)

			done := firstEventOfKind(t, events, app.ReplyDone)
			require.NotNil(t, done.Speech)
			require.Equal(t, app.SpeechFinal, done.Speech.Signal)
			require.Equal(t, 2, done.Speech.Round)
			require.Equal(t, tc.wantFinalText, done.Speech.FinalText)
			require.False(t, done.Speech.AlreadyStreamed)
			require.Equal(t, destinationID, done.ConversationID)
			require.Equal(t, tc.wantCanonical, done.Text)

			for i, ev := range events {
				if ev.Kind == app.ReplyToolCall && ev.Speech != nil {
					require.Less(t, i, moveIndex)
				}
				if i > moveIndex && ev.Kind != app.ReplyConversationCreated {
					require.Equal(t, destinationID, ev.ConversationID, "event %d (%s)", i, ev.Kind)
				}
			}

			conv, err := svc.GetConversation(context.Background(), destinationID)
			require.NoError(t, err)
			require.Equal(t, tc.wantFinalText, conv.Messages()[1].FinalText())
			require.Equal(t, tc.wantCommentary, conv.Messages()[1].CommentaryText())
		})
	}
}

func TestSpeechSignalsOnlyOnFirstToolBoundary(t *testing.T) {
	model, _ := newRoundsModel(
		scriptedRound{chunks: []ports.ChatChunk{
			{TextDelta: "Checking."},
			scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
		}},
		scriptedRound{chunks: []ports.ChatChunk{
			scriptedToolCallChunk("call_2", "custom", `{}`, ports.FinishToolCalls),
		}},
		scriptedRound{chunks: []ports.ChatChunk{
			{TextDelta: "Done."},
			{FinishReason: ports.FinishStop},
		}},
	)
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(customTool("ok")), app.WithClock(steppingClock(1_000_000)))
	id := createConversation(t, svc)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)

	var withSpeech int
	for _, ev := range events {
		if ev.Kind != app.ReplyToolCall || ev.Speech == nil {
			continue
		}
		withSpeech++
		require.Equal(t, app.SpeechToolBoundary, ev.Speech.Signal)
		require.Equal(t, 1, ev.Speech.Round)
		require.True(t, ev.Speech.FirstRoundHadText)
	}
	require.Equal(t, 1, withSpeech)
	done := firstEventOfKind(t, events, app.ReplyDone)
	require.NotNil(t, done.Speech)
	require.Equal(t, app.SpeechFinal, done.Speech.Signal)
	require.Equal(t, 3, done.Speech.Round)
	require.Equal(t, "Done.", done.Speech.FinalText)
	require.False(t, done.Speech.AlreadyStreamed)
}

func TestSpeechSignalsEarlyFailure(t *testing.T) {
	model, _ := newRoundsModel(scriptedRound{err: errors.New("provider boom")})
	svc, _, _ := setupWithTools(t, model, nil, app.WithClock(steppingClock(1_000_000)))
	id := createConversation(t, svc)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)

	started := firstEventOfKind(t, events, app.ReplyStarted)
	require.NotNil(t, started.Speech)
	require.Equal(t, app.SpeechFirstRound, started.Speech.Signal)
	require.Equal(t, 1, started.Speech.Round)

	failed := events[len(events)-1]
	require.Equal(t, app.ReplyFailed, failed.Kind)
	require.Nil(t, failed.Speech)
	for _, ev := range events {
		if ev.Kind == app.ReplyToolCall || ev.Kind == app.ReplyDone {
			require.Nil(t, ev.Speech)
		}
	}
	require.Empty(t, eventsOfKind(events, app.ReplyDone))
}

func eventsOfKind(events []app.ReplyEvent, kind app.ReplyEventKind) []app.ReplyEvent {
	var out []app.ReplyEvent
	for _, ev := range events {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}
