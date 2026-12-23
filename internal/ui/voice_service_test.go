package ui_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
)

type fakeVoiceBackend struct {
	status       voiceapp.VoiceStatus
	enableErr    error
	disableErr   error
	enabledID    string
	enableCalls  int
	disableCalls int
	volume       float64
	volumeCalls  int
}

func (f *fakeVoiceBackend) EnableMic(_ context.Context, conversationID string) error {
	f.enableCalls++
	f.enabledID = conversationID
	return f.enableErr
}

func (f *fakeVoiceBackend) DisableMic(_ context.Context) error {
	f.disableCalls++
	return f.disableErr
}

func (f *fakeVoiceBackend) GetVoiceStatus() voiceapp.VoiceStatus {
	return f.status
}

func (f *fakeVoiceBackend) SetVolume(volume float64) {
	f.volumeCalls++
	f.volume = volume
}

func TestVoiceServiceEnableMic(t *testing.T) {
	tests := []struct {
		name    string
		id      string
		err     error
		wantErr string
	}{
		{name: "success", id: "conv_1"},
		{name: "empty id is forwarded", id: ""},
		{name: "backend error", id: "conv_1", err: voiceapp.ErrUnavailable, wantErr: "ui: enable mic: voice: audio pipeline unavailable"},
		{name: "invalid conversation", id: "", err: voiceapp.ErrInvalidConversationID, wantErr: "ui: enable mic: voice: invalid conversation id"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeVoiceBackend{enableErr: tc.err}
			svc := ui.NewVoiceService(backend)

			err := svc.EnableMic(tc.id)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, 1, backend.enableCalls)
			require.Equal(t, tc.id, backend.enabledID)
		})
	}
}

func TestVoiceServiceDisableMic(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		wantErr string
	}{
		{name: "success"},
		{name: "error", err: voiceapp.ErrStopped, wantErr: "ui: disable mic: voice: service stopped"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeVoiceBackend{disableErr: tc.err}
			svc := ui.NewVoiceService(backend)

			err := svc.DisableMic()
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, 1, backend.disableCalls)
		})
	}
}

func TestVoiceServiceGetVoiceStatus(t *testing.T) {
	tests := []struct {
		name   string
		status voiceapp.VoiceStatus
		want   ui.VoiceStatus
	}{
		{
			name:   "idle unavailable",
			status: voiceapp.VoiceStatus{State: domain.VoiceIdle, Available: false, MicEnabled: false, Volume: 0.5},
			want:   ui.VoiceStatus{State: "idle", Available: false, MicEnabled: false, Volume: 0.5},
		},
		{
			name:   "listening available",
			status: voiceapp.VoiceStatus{State: domain.VoiceListening, Available: true, MicEnabled: true, Volume: 1},
			want:   ui.VoiceStatus{State: "listening", Available: true, MicEnabled: true, Volume: 1},
		},
		{
			name:   "speaking available",
			status: voiceapp.VoiceStatus{State: domain.VoiceSpeaking, Available: true, MicEnabled: false, Volume: 0.25},
			want:   ui.VoiceStatus{State: "speaking", Available: true, MicEnabled: false, Volume: 0.25},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := ui.NewVoiceService(&fakeVoiceBackend{status: tc.status})
			got := svc.GetVoiceStatus()
			require.Equal(t, tc.want, got)

			payload, err := json.Marshal(got)
			require.NoError(t, err)
			require.JSONEq(t, `{
				"state": "`+tc.want.State+`",
				"available": `+boolText(tc.want.Available)+`,
				"micEnabled": `+boolText(tc.want.MicEnabled)+`,
				"volume": `+floatText(tc.want.Volume)+`
			}`, string(payload))
		})
	}
}

func boolText(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func floatText(v float64) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestVoiceServiceSetVolume(t *testing.T) {
	tests := []struct {
		name   string
		volume float64
	}{
		{name: "full", volume: 1},
		{name: "half", volume: 0.5},
		{name: "zero", volume: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeVoiceBackend{}
			svc := ui.NewVoiceService(backend)
			svc.SetVolume(tc.volume)
			require.Equal(t, 1, backend.volumeCalls)
			require.Equal(t, tc.volume, backend.volume)
		})
	}
}

func TestVoiceEventSinkEvents(t *testing.T) {
	tests := []struct {
		name  string
		emit  func(sink *ui.VoiceEventSink)
		event string
		check func(t *testing.T, data any)
		json  string
	}{
		{
			name: "voice state without error",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceState(voiceapp.VoiceStateEvent{
					State:          domain.VoiceListening,
					SessionID:      "vs_1",
					ConversationID: "conv_1",
					MicEnabled:     true,
				})
			},
			event: ui.EventVoiceState,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceStatePayload)
				require.True(t, ok)
				require.Equal(t, "listening", payload.State)
				require.Equal(t, "vs_1", payload.SessionID)
				require.Equal(t, "conv_1", payload.ConversationID)
				require.True(t, payload.MicEnabled)
				require.Empty(t, payload.Error)
			},
			json: `{"state":"listening","sessionId":"vs_1","conversationId":"conv_1","micEnabled":true}`,
		},
		{
			name: "voice state with error",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceState(voiceapp.VoiceStateEvent{
					State:          domain.VoiceIdle,
					SessionID:      "vs_2",
					ConversationID: "conv_2",
					MicEnabled:     false,
					Error:          "no active profile",
				})
			},
			event: ui.EventVoiceState,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceStatePayload)
				require.True(t, ok)
				require.Equal(t, "idle", payload.State)
				require.Equal(t, "no active profile", payload.Error)
			},
			json: `{"state":"idle","sessionId":"vs_2","conversationId":"conv_2","micEnabled":false,"error":"no active profile"}`,
		},
		{
			name: "voice transcript",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceTranscript(voiceapp.VoiceTranscriptEvent{
					ConversationID: "conv_1",
					Text:           "hello",
				})
			},
			event: ui.EventVoiceTranscript,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceTranscriptPayload)
				require.True(t, ok)
				require.Equal(t, "conv_1", payload.ConversationID)
				require.Equal(t, "hello", payload.Text)
			},
			json: `{"conversationId":"conv_1","text":"hello"}`,
		},
		{
			name: "voice conversation created",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceConversationCreated(voiceapp.VoiceConversationCreatedEvent{
					ConversationID: "conv_2",
					Title:          "Fresh topic",
				})
			},
			event: ui.EventConversationCreated,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.ConversationCreatedPayload)
				require.True(t, ok)
				require.Equal(t, "conv_2", payload.ConversationID)
				require.Equal(t, "Fresh topic", payload.Title)
			},
			json: `{"conversationId":"conv_2","title":"Fresh topic"}`,
		},
		{
			name: "voice interruption yield",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceInterruption(voiceapp.VoiceInterruptionEvent{
					SessionID:      "vs_1",
					ConversationID: "conv_1",
					Decision:       domain.InterruptionYield,
					Transcript:     "stop",
				})
			},
			event: ui.EventVoiceInterruption,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceInterruptionPayload)
				require.True(t, ok)
				require.Equal(t, "yield", payload.Decision)
				require.Equal(t, "stop", payload.Transcript)
				require.Empty(t, payload.Emotion)
				require.Empty(t, payload.Style)
				require.Empty(t, payload.Retort)
			},
			json: `{"sessionId":"vs_1","conversationId":"conv_1","decision":"yield","transcript":"stop"}`,
		},
		{
			name: "voice interruption retort with fields",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceInterruption(voiceapp.VoiceInterruptionEvent{
					SessionID:      "vs_1",
					ConversationID: "conv_1",
					Decision:       domain.InterruptionRetort,
					Transcript:     "tease",
					Emotion:        "amused",
					Style:          "dry",
					Retort:         "Very funny.",
				})
			},
			event: ui.EventVoiceInterruption,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceInterruptionPayload)
				require.True(t, ok)
				require.Equal(t, "retort", payload.Decision)
				require.Equal(t, "amused", payload.Emotion)
				require.Equal(t, "dry", payload.Style)
				require.Equal(t, "Very funny.", payload.Retort)
			},
			json: `{"sessionId":"vs_1","conversationId":"conv_1","decision":"retort","transcript":"tease","emotion":"amused","style":"dry","retort":"Very funny."}`,
		},
		{
			name: "voice reply delta",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceReplyDelta(voiceapp.VoiceReplyDeltaEvent{
					ConversationID: "conv_1",
					MessageID:      "msg_1",
					Delta:          "Hi",
				})
			},
			event: ui.EventReplyDelta,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.ReplyDeltaPayload)
				require.True(t, ok)
				require.Equal(t, "conv_1", payload.ConversationID)
				require.Equal(t, "msg_1", payload.MessageID)
				require.Equal(t, "Hi", payload.Delta)
			},
			json: `{"conversationId":"conv_1","messageId":"msg_1","delta":"Hi"}`,
		},
		{
			name: "voice reply done",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceReplyDone(voiceapp.VoiceReplyDoneEvent{
					ConversationID: "conv_1",
					MessageID:      "msg_1",
					Text:           "Hello there.",
				})
			},
			event: ui.EventReplyDone,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.ReplyDonePayload)
				require.True(t, ok)
				require.Equal(t, "conv_1", payload.ConversationID)
				require.Equal(t, "msg_1", payload.MessageID)
				require.Equal(t, "Hello there.", payload.Text)
			},
			json: `{"conversationId":"conv_1","messageId":"msg_1","text":"Hello there."}`,
		},
		{
			name: "voice reply failed",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceReplyFailed(voiceapp.VoiceReplyFailedEvent{
					ConversationID: "conv_1",
					MessageID:      "msg_1",
					Error:          "provider down",
				})
			},
			event: ui.EventReplyFailed,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.ReplyFailedPayload)
				require.True(t, ok)
				require.Equal(t, "conv_1", payload.ConversationID)
				require.Equal(t, "msg_1", payload.MessageID)
				require.Equal(t, "provider down", payload.Error)
			},
			json: `{"conversationId":"conv_1","messageId":"msg_1","error":"provider down"}`,
		},
		{
			name: "voice reply cancelled",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceReplyCancelled(voiceapp.VoiceReplyCancelledEvent{
					ConversationID: "conv_1",
					MessageID:      "msg_1",
				})
			},
			event: ui.EventReplyCancelled,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.ReplyCancelledPayload)
				require.True(t, ok)
				require.Equal(t, "conv_1", payload.ConversationID)
				require.Equal(t, "msg_1", payload.MessageID)
			},
			json: `{"conversationId":"conv_1","messageId":"msg_1"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			emitter := &fakeEmitter{}
			sink := ui.NewVoiceEventSink(emitter)
			tc.emit(sink)

			events := emitter.snapshot()
			require.Len(t, events, 1)
			require.Equal(t, tc.event, events[0].Name)
			tc.check(t, events[0].Data)

			payload, err := json.Marshal(events[0].Data)
			require.NoError(t, err)
			require.JSONEq(t, tc.json, string(payload))
		})
	}
}

func TestVoiceEventSinkNilEmitter(t *testing.T) {
	sink := ui.NewVoiceEventSink(nil)
	require.NotPanics(t, func() {
		sink.VoiceState(voiceapp.VoiceStateEvent{State: domain.VoiceIdle})
		sink.VoiceTranscript(voiceapp.VoiceTranscriptEvent{Text: "hi"})
		sink.VoiceConversationCreated(voiceapp.VoiceConversationCreatedEvent{ConversationID: "conv_1"})
		sink.VoiceInterruption(voiceapp.VoiceInterruptionEvent{Decision: domain.InterruptionYield})
		sink.VoiceReplyDelta(voiceapp.VoiceReplyDeltaEvent{ConversationID: "conv_1"})
		sink.VoiceReplyDone(voiceapp.VoiceReplyDoneEvent{ConversationID: "conv_1"})
		sink.VoiceReplyFailed(voiceapp.VoiceReplyFailedEvent{ConversationID: "conv_1"})
		sink.VoiceReplyCancelled(voiceapp.VoiceReplyCancelledEvent{ConversationID: "conv_1"})
	})
}
