package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestVoiceLiveReplyActivityBypassesSpoolAndPreservesStableIDs(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setLilyVoiceEnabled(false, nil)
	msgID := "msg_1"
	stream := newControlledReplyStream()
	startedAt := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	duration := int64(7)
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueStarted,
		MessageID: msgID,
		Speech: &ports.DialogueSpeech{
			Signal: "first_round",
			Round:  1,
		},
	})
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueReasoning,
		MessageID: msgID,
		Reasoning: "think",
		ActivityEntries: []ports.DialogueActivityEntry{{
			ID:        "seg_1",
			Kind:      "reasoning",
			Round:     1,
			Placement: "round",
			Range:     &ports.DialogueActivityRange{Source: "reasoning", Start: 0, End: 5},
			Timing: &ports.DialogueActivityTiming{
				StartedAt:  &startedAt,
				DurationMs: &duration,
			},
		}},
		ActivityRounds: []ports.DialogueActivityRound{{Number: 1, Boundary: "open"}},
	})
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueToolCallEvent,
		MessageID: msgID,
		ToolCall: &ports.DialogueToolCall{
			ID:        "call_1",
			Name:      "custom",
			Arguments: `{"secret":"ARG_PAYLOAD"}`,
			Status:    "running",
		},
		Speech: &ports.DialogueSpeech{
			Signal:            "tool_boundary",
			Round:             1,
			FirstRoundHadText: false,
		},
		ActivityEntries: []ports.DialogueActivityEntry{{
			ID:        "call_1",
			Kind:      "action",
			Round:     1,
			Placement: "tool_boundary",
			Metadata: &ports.DialogueActivityMetadata{
				Kind:  "custom_kind",
				Label: "Custom action",
				Icon:  "custom_icon",
				Group: "custom_group",
			},
		}},
		ActivityRounds: []ports.DialogueActivityRound{{Number: 1, Boundary: "tool_calls"}},
	})
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueToolCallEvent,
		MessageID: msgID,
		ToolCall: &ports.DialogueToolCall{
			ID:         "call_1",
			Name:       "custom",
			Arguments:  `{"secret":"ARG_PAYLOAD"}`,
			Result:     `{"secret":"RESULT_PAYLOAD"}`,
			Status:     "completed",
			DurationMs: 5,
		},
	})
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueDelta,
		MessageID: msgID,
		Delta:     "Hi.",
		ActivityEntries: []ports.DialogueActivityEntry{{
			ID:        "seg_2",
			Kind:      "commentary",
			Round:     2,
			Placement: "round",
			Range:     &ports.DialogueActivityRange{Source: "text", Start: 0, End: 3},
		}},
		ActivityRounds: []ports.DialogueActivityRound{{Number: 2, Boundary: "open"}},
	})
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueDone,
		MessageID: msgID,
		Text:      "Hi.",
		Speech: &ports.DialogueSpeech{
			Signal:          "final",
			Round:           2,
			FinalText:       "Hi.",
			AlreadyStreamed: false,
		},
		ActivityEntries: []ports.DialogueActivityEntry{{
			ID:        "seg_2",
			Kind:      "final",
			Round:     2,
			Placement: "round",
			Range:     &ports.DialogueActivityRange{Source: "text", Start: 0, End: 3},
		}},
		ActivityRounds: []ports.DialogueActivityRound{{Number: 2, Boundary: "completed"}},
	})
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (ports.DialogueStream, error) {
			return stream, nil
		},
	}
	env.start()
	env.enableMic()
	env.feedSegment(8)
	env.waitReplyState(1, 0, 0)

	reasoning := env.sink.liveReasoningSnapshot()
	require.Len(t, reasoning, 1)
	require.Equal(t, string(env.convID), reasoning[0].ConversationID)
	require.Equal(t, msgID, reasoning[0].MessageID)
	require.Equal(t, "think", reasoning[0].Delta)

	tools := env.sink.liveToolsSnapshot()
	require.Len(t, tools, 2)
	require.Equal(t, "call_1", tools[0].Call.ID)
	require.Equal(t, "running", tools[0].Call.Status)
	require.Equal(t, `{"secret":"ARG_PAYLOAD"}`, tools[0].Call.Arguments)
	require.Equal(t, "completed", tools[1].Call.Status)
	require.Equal(t, `{"secret":"RESULT_PAYLOAD"}`, tools[1].Call.Result)

	activity := env.sink.liveActivitySnapshot()
	require.Len(t, activity, 4)
	for _, ev := range activity {
		require.Equal(t, string(env.convID), ev.ConversationID)
		require.Equal(t, msgID, ev.MessageID)
	}
	require.Len(t, activity[0].Entries, 1)
	require.Equal(t, "seg_1", activity[0].Entries[0].ID)
	require.Equal(t, "reasoning", activity[0].Entries[0].Kind)
	require.Equal(t, "round", activity[0].Entries[0].Placement)
	require.NotNil(t, activity[0].Entries[0].Range)
	require.Equal(t, 0, activity[0].Entries[0].Range.Start)
	require.Equal(t, 5, activity[0].Entries[0].Range.End)
	require.NotNil(t, activity[0].Entries[0].Timing)
	require.Equal(t, &duration, activity[0].Entries[0].Timing.DurationMs)
	require.Len(t, activity[0].Rounds, 1)
	require.Equal(t, 1, activity[0].Rounds[0].Number)
	require.Equal(t, "open", activity[0].Rounds[0].Boundary)

	require.Len(t, activity[1].Entries, 1)
	require.Equal(t, "call_1", activity[1].Entries[0].ID)
	require.Equal(t, "action", activity[1].Entries[0].Kind)
	require.NotNil(t, activity[1].Entries[0].Metadata)
	require.Equal(t, "custom_kind", activity[1].Entries[0].Metadata.Kind)
	require.Equal(t, "Custom action", activity[1].Entries[0].Metadata.Label)
	require.Len(t, activity[1].Rounds, 1)
	require.Equal(t, "tool_calls", activity[1].Rounds[0].Boundary)

	require.Equal(t, "seg_2", activity[2].Entries[0].ID)
	require.Equal(t, "commentary", activity[2].Entries[0].Kind)
	require.Equal(t, "seg_2", activity[3].Entries[0].ID)
	require.Equal(t, "final", activity[3].Entries[0].Kind)
	require.Equal(t, "completed", activity[3].Rounds[0].Boundary)

	// The voice event spooled path still only carries the existing speech/UI
	// delta and terminal events.
	require.Len(t, env.sink.replyDeltasSnapshot(), 1)
	require.Len(t, env.sink.replyDonesSnapshot(), 1)
	for _, event := range []any{
		VoiceReplyReasoningEvent{},
		VoiceReplyToolCallEvent{},
		VoiceReplyActivityEvent{},
	} {
		_, err := encodeVoiceEvent(event)
		require.Error(t, err)
	}
}

func TestVoiceLiveActivityFollowsMoveOwner(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setLilyVoiceEnabled(false, nil)
	msgID := "msg_1"
	stream := newControlledReplyStream()
	stream.send(ports.DialogueEvent{Kind: ports.DialogueStarted, MessageID: msgID})
	stream.send(ports.DialogueEvent{
		Kind:                 ports.DialogueConversationCreated,
		ConversationID:       "conv_dest",
		MessageID:            msgID,
		Title:                "Moved",
		OriginConversationID: string(env.convID),
		OriginDeleted:        true,
	})
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueDelta,
		MessageID: msgID,
		Delta:     "Hi.",
		ActivityEntries: []ports.DialogueActivityEntry{{
			ID:        "seg_1",
			Kind:      "commentary",
			Round:     2,
			Placement: "round",
			Range:     &ports.DialogueActivityRange{Source: "text", Start: 0, End: 3},
		}},
		ActivityRounds: []ports.DialogueActivityRound{{Number: 2, Boundary: "open"}},
	})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDone, MessageID: msgID, Text: "Hi."})
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (ports.DialogueStream, error) {
			return stream, nil
		},
	}
	env.start()
	env.enableMic()
	env.feedSegment(8)
	env.waitReplyState(1, 0, 0)

	activity := env.sink.liveActivitySnapshot()
	require.Len(t, activity, 1)
	require.Equal(t, "conv_dest", activity[0].ConversationID)
	require.Equal(t, msgID, activity[0].MessageID)
	require.Equal(t, "seg_1", activity[0].Entries[0].ID)
	convs := env.sink.createdConvsSnapshot()
	require.Len(t, convs, 1)
	require.Equal(t, "conv_dest", convs[0].ConversationID)
	require.Empty(t, convs[0].UserMessageIDs)
}
