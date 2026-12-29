package ui_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type fakeVoiceBackend struct {
	status           voiceapp.VoiceStatus
	intentResult     bool
	intentErr        error
	intentCalls      int
	lastSequence     int64
	lastConversation string
	volume           float64
	volumeCalls      int
	devices          voiceports.AudioDevices
	devicesErr       error
	devicesCalls     int
	monitorID        string
	startErr         error
	startCalls       int
	stopErr          error
	stopCalls        int
	playbackID       string
	playbackErr      error
	playbackCalls    int
}

func (f *fakeVoiceBackend) SetMicIntent(_ context.Context, sequence int64, conversationID string) (bool, error) {
	f.intentCalls++
	f.lastSequence = sequence
	f.lastConversation = conversationID
	return f.intentResult, f.intentErr
}

func (f *fakeVoiceBackend) GetVoiceStatus() voiceapp.VoiceStatus {
	return f.status
}

func (f *fakeVoiceBackend) SetVolume(volume float64) {
	f.volumeCalls++
	f.volume = volume
}

func (f *fakeVoiceBackend) ListAudioDevices(context.Context) (voiceports.AudioDevices, error) {
	f.devicesCalls++
	return f.devices, f.devicesErr
}

func (f *fakeVoiceBackend) StartMicMonitor(_ context.Context, deviceID string) error {
	f.startCalls++
	f.monitorID = deviceID
	return f.startErr
}

func (f *fakeVoiceBackend) StopMicMonitor(context.Context) error {
	f.stopCalls++
	return f.stopErr
}

func (f *fakeVoiceBackend) StopPlayback(_ context.Context, messageID string) error {
	f.playbackCalls++
	f.playbackID = messageID
	return f.playbackErr
}

func TestVoiceServiceGetAudioDevices(t *testing.T) {
	tests := []struct {
		name     string
		status   voiceapp.VoiceStatus
		devices  voiceports.AudioDevices
		listErr  error
		want     ui.AudioDevices
		wantErr  string
		wantCall int
	}{
		{
			name:     "unavailable returns empty lists without listing",
			status:   voiceapp.VoiceStatus{Available: false},
			want:     ui.AudioDevices{Available: false, Inputs: []ui.AudioDevice{}, Outputs: []ui.AudioDevice{}},
			wantCall: 0,
		},
		{
			name:   "available maps devices",
			status: voiceapp.VoiceStatus{Available: true},
			devices: voiceports.AudioDevices{
				Inputs: []voiceports.AudioDevice{
					{ID: "mic-1", Name: "USB Mic", IsDefault: true},
					{ID: "mic-2", Name: "Headset"},
				},
				Outputs: []voiceports.AudioDevice{{ID: "spk-1", Name: "Speakers", IsDefault: true}},
			},
			want: ui.AudioDevices{
				Available: true,
				Inputs: []ui.AudioDevice{
					{ID: "mic-1", Name: "USB Mic", IsDefault: true},
					{ID: "mic-2", Name: "Headset", IsDefault: false},
				},
				Outputs: []ui.AudioDevice{{ID: "spk-1", Name: "Speakers", IsDefault: true}},
			},
			wantCall: 1,
		},
		{
			name:     "available with no devices returns non-nil empty slices",
			status:   voiceapp.VoiceStatus{Available: true},
			want:     ui.AudioDevices{Available: true, Inputs: []ui.AudioDevice{}, Outputs: []ui.AudioDevice{}},
			wantCall: 1,
		},
		{
			name:     "listing error is reported",
			status:   voiceapp.VoiceStatus{Available: true},
			listErr:  voiceports.ErrDeviceUnavailable,
			want:     ui.AudioDevices{Inputs: []ui.AudioDevice{}, Outputs: []ui.AudioDevice{}},
			wantErr:  "ui: list audio devices: voice: audio device unavailable",
			wantCall: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeVoiceBackend{status: tc.status, devices: tc.devices, devicesErr: tc.listErr}
			svc := ui.NewVoiceService(backend)

			got, err := svc.GetAudioDevices()
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.NotNil(t, got.Inputs)
				require.NotNil(t, got.Outputs)
				require.Equal(t, tc.wantCall, backend.devicesCalls)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.wantCall, backend.devicesCalls)
			require.NotNil(t, got.Inputs)
			require.NotNil(t, got.Outputs)

			payload, jsonErr := json.Marshal(got)
			require.NoError(t, jsonErr)
			require.Contains(t, string(payload), `"inputs":`)
			require.Contains(t, string(payload), `"outputs":`)
		})
	}
}

func TestVoiceServiceMicMonitor(t *testing.T) {
	tests := []struct {
		name      string
		startErr  error
		stopErr   error
		wantStart string
		wantStop  string
	}{
		{name: "start and stop"},
		{name: "superseded start is ignored", startErr: voiceapp.ErrMonitorSuperseded},
		{
			name:      "start error",
			startErr:  voiceapp.ErrUnavailable,
			wantStart: "ui: start mic monitor: voice: audio pipeline unavailable",
		},
		{
			name:     "stop error",
			stopErr:  voiceapp.ErrStopped,
			wantStop: "ui: stop mic monitor: voice: service stopped",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeVoiceBackend{startErr: tc.startErr, stopErr: tc.stopErr}
			svc := ui.NewVoiceService(backend)

			err := svc.StartMicMonitor("mic-1")
			if tc.wantStart != "" {
				require.ErrorContains(t, err, tc.wantStart)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, 1, backend.startCalls)
			require.Equal(t, "mic-1", backend.monitorID)

			stopErr := svc.StopMicMonitor()
			if tc.wantStop != "" {
				require.ErrorContains(t, stopErr, tc.wantStop)
			} else {
				require.NoError(t, stopErr)
			}
			require.Equal(t, 1, backend.stopCalls)
		})
	}
}

func TestVoiceServiceSetMicIntent(t *testing.T) {
	tests := []struct {
		name        string
		sequence    int64
		id          string
		result      bool
		err         error
		wantApplied bool
		wantErr     string
	}{
		{name: "enable applied", sequence: 1, id: "conv_1", result: true, wantApplied: true},
		{name: "off applied", sequence: 2, id: "", result: true, wantApplied: true},
		{name: "stale intent is not applied", sequence: 1, id: "conv_1", result: false},
		{
			name:        "backend error",
			sequence:    3,
			id:          "conv_1",
			result:      true,
			err:         voiceapp.ErrUnavailable,
			wantApplied: false,
			wantErr:     "ui: set mic intent: voice: audio pipeline unavailable",
		},
		{
			name:        "invalid conversation",
			sequence:    4,
			id:          "conv_1",
			result:      true,
			err:         voiceapp.ErrInvalidConversationID,
			wantApplied: false,
			wantErr:     "ui: set mic intent: voice: invalid conversation id",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeVoiceBackend{intentResult: tc.result, intentErr: tc.err}
			svc := ui.NewVoiceService(backend)

			applied, err := svc.SetMicIntent(tc.sequence, tc.id)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.wantApplied, applied)
			require.Equal(t, 1, backend.intentCalls)
			require.Equal(t, tc.sequence, backend.lastSequence)
			require.Equal(t, tc.id, backend.lastConversation)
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
			name: "speaking available",
			status: voiceapp.VoiceStatus{
				State:             domain.VoiceSpeaking,
				Available:         true,
				MicEnabled:        false,
				Volume:            0.25,
				ConversationID:    "conv_1",
				PlaybackMessageID: "msg_9",
			},
			want: ui.VoiceStatus{
				State:             "speaking",
				Available:         true,
				MicEnabled:        false,
				Volume:            0.25,
				ConversationID:    "conv_1",
				PlaybackMessageID: "msg_9",
			},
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
				"volume": `+floatText(tc.want.Volume)+`,
				"conversationId": "`+tc.want.ConversationID+`",
				"playbackMessageId": "`+tc.want.PlaybackMessageID+`"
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

func TestVoiceServiceStopPlayback(t *testing.T) {
	tests := []struct {
		name      string
		messageID string
		err       error
		wantErr   string
	}{
		{name: "stops playback", messageID: "msg_1"},
		{name: "empty message is a no-op", messageID: ""},
		{
			name:      "error is wrapped",
			messageID: "msg_1",
			err:       voiceapp.ErrStopped,
			wantErr:   "ui: stop playback: voice: service stopped",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeVoiceBackend{playbackErr: tc.err}
			svc := ui.NewVoiceService(backend)

			err := svc.StopPlayback(tc.messageID)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, 1, backend.playbackCalls)
			require.Equal(t, tc.messageID, backend.playbackID)
		})
	}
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
					State:             domain.VoiceSpeaking,
					SessionID:         "vs_1",
					ConversationID:    "conv_1",
					MicEnabled:        true,
					PlaybackMessageID: "msg_1",
				})
			},
			event: ui.EventVoiceState,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceStatePayload)
				require.True(t, ok)
				require.Equal(t, "speaking", payload.State)
				require.Equal(t, "vs_1", payload.SessionID)
				require.Equal(t, "conv_1", payload.ConversationID)
				require.True(t, payload.MicEnabled)
				require.Equal(t, "msg_1", payload.PlaybackMessageID)
				require.Empty(t, payload.Error)
			},
			json: `{"state":"speaking","sessionId":"vs_1","conversationId":"conv_1","micEnabled":true,"playbackMessageId":"msg_1"}`,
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
			json: `{"state":"idle","sessionId":"vs_2","conversationId":"conv_2","micEnabled":false,"playbackMessageId":"","error":"no active profile"}`,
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
					ConversationID:       "conv_2",
					Title:                "Fresh topic",
					MessageID:            "msg_1",
					UserMessageIDs:       []string{"msg_u1"},
					OriginConversationID: "conv_1",
					OriginDeleted:        true,
				})
			},
			event: ui.EventConversationCreated,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.ConversationCreatedPayload)
				require.True(t, ok)
				require.Equal(t, "conv_2", payload.ConversationID)
				require.Equal(t, "Fresh topic", payload.Title)
				require.Equal(t, "msg_1", payload.MessageID)
				require.Equal(t, []string{"msg_u1"}, payload.UserMessageIDs)
				require.Equal(t, "conv_1", payload.OriginConversationID)
				require.True(t, payload.OriginDeleted)
				require.Empty(t, payload.Messages)
			},
			json: `{"conversationId":"conv_2","title":"Fresh topic","messageId":"msg_1","userMessageIds":["msg_u1"],"originConversationId":"conv_1","originDeleted":true}`,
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
			},
			json: `{"sessionId":"vs_1","conversationId":"conv_1","decision":"yield","transcript":"stop"}`,
		},
		{
			name: "voice interruption retort",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceInterruption(voiceapp.VoiceInterruptionEvent{
					SessionID:      "vs_1",
					ConversationID: "conv_1",
					Decision:       domain.InterruptionRetort,
					Transcript:     "tease",
				})
			},
			event: ui.EventVoiceInterruption,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceInterruptionPayload)
				require.True(t, ok)
				require.Equal(t, "retort", payload.Decision)
				require.Equal(t, "tease", payload.Transcript)
			},
			json: `{"sessionId":"vs_1","conversationId":"conv_1","decision":"retort","transcript":"tease"}`,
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
		{
			name: "voice mic level",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceMicLevel(voiceapp.VoiceMicLevelEvent{Level: 0.42})
			},
			event: ui.EventVoiceMicLevel,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceMicLevelPayload)
				require.True(t, ok)
				require.Equal(t, 0.42, payload.Level)
				require.Empty(t, payload.Error)
			},
			json: `{"level":0.42}`,
		},
		{
			name: "voice mic level error",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceMicLevel(voiceapp.VoiceMicLevelEvent{Error: "microphone is unavailable: unplugged"})
			},
			event: ui.EventVoiceMicLevel,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceMicLevelPayload)
				require.True(t, ok)
				require.Zero(t, payload.Level)
				require.Equal(t, "microphone is unavailable: unplugged", payload.Error)
			},
			json: `{"level":0,"error":"microphone is unavailable: unplugged"}`,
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
		sink.VoiceReplyReasoning(voiceapp.VoiceReplyReasoningEvent{ConversationID: "conv_1"})
		sink.VoiceReplyToolCall(voiceapp.VoiceReplyToolCallEvent{ConversationID: "conv_1"})
		sink.VoiceReplyActivity(voiceapp.VoiceReplyActivityEvent{ConversationID: "conv_1"})
		sink.VoiceMicLevel(voiceapp.VoiceMicLevelEvent{Level: 0.1})
	})
}
