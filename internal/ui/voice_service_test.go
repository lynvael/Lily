package ui_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	voicedomain "github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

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
				require.Equal(t, tc.want, got)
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
		enabled     bool
		result      bool
		err         error
		wantApplied bool
		wantErr     string
	}{
		{name: "enable applied", sequence: 1, enabled: true, result: true, wantApplied: true},
		{name: "off applied", sequence: 2, enabled: false, result: true, wantApplied: true},
		{name: "stale intent is not applied", sequence: 1, enabled: true, result: false},
		{
			name:        "backend error",
			sequence:    3,
			enabled:     true,
			result:      true,
			err:         voiceapp.ErrUnavailable,
			wantApplied: false,
			wantErr:     "ui: set mic intent: voice: audio pipeline unavailable",
		},
		{
			name:        "invalid sequence",
			sequence:    0,
			enabled:     true,
			result:      false,
			err:         voiceapp.ErrInvalidMicSequence,
			wantApplied: false,
			wantErr:     "ui: set mic intent: voice: invalid microphone intent sequence",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeVoiceBackend{intentResult: tc.result, intentErr: tc.err}
			svc := ui.NewVoiceService(backend)

			applied, err := svc.SetMicIntent(tc.sequence, tc.enabled)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.wantApplied, applied)
			require.Equal(t, 1, backend.intentCalls)
			require.Equal(t, tc.sequence, backend.lastSequence)
			require.Equal(t, tc.enabled, backend.lastEnabled)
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
			status: voiceapp.VoiceStatus{State: voicedomain.VoiceIdle, Available: false, MicEnabled: false, Volume: 0.5},
			want:   ui.VoiceStatus{State: "idle", Available: false, MicEnabled: false, Volume: 0.5, Draft: ui.VoiceDraft{Status: "idle"}},
		},
		{
			name:   "listening available",
			status: voiceapp.VoiceStatus{State: voicedomain.VoiceListening, Available: true, MicEnabled: true, Volume: 1},
			want:   ui.VoiceStatus{State: "listening", Available: true, MicEnabled: true, Volume: 1, Draft: ui.VoiceDraft{Status: "idle"}},
		},
		{
			name: "speaking available",
			status: voiceapp.VoiceStatus{
				State:             voicedomain.VoiceSpeaking,
				Available:         true,
				MicEnabled:        false,
				Volume:            0.25,
				PlaybackMessageID: "msg_9",
			},
			want: ui.VoiceStatus{
				State:             "speaking",
				Available:         true,
				MicEnabled:        false,
				Volume:            0.25,
				PlaybackMessageID: "msg_9",
				Draft:             ui.VoiceDraft{Status: "idle"},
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
				"playbackMessageId": "`+tc.want.PlaybackMessageID+`",
				"draft": {"version":0,"status":"idle","text":"","countdownMs":0,"autoSend":false,"recoverable":false,"pendingFragments":0}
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
			require.Equal(t, tc.messageID, backend.stopped)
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
					State:             voicedomain.VoiceSpeaking,
					SessionID:         "vs_1",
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
				require.True(t, payload.MicEnabled)
				require.Equal(t, "msg_1", payload.PlaybackMessageID)
				require.Empty(t, payload.Error)
			},
			json: `{"state":"speaking","sessionId":"vs_1","micEnabled":true,"playbackMessageId":"msg_1"}`,
		},
		{
			name: "voice state with error",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceState(voiceapp.VoiceStateEvent{
					State:      voicedomain.VoiceIdle,
					SessionID:  "vs_2",
					MicEnabled: false,
					Error:      "no active profile",
				})
			},
			event: ui.EventVoiceState,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceStatePayload)
				require.True(t, ok)
				require.Equal(t, "idle", payload.State)
				require.Equal(t, "no active profile", payload.Error)
			},
			json: `{"state":"idle","sessionId":"vs_2","micEnabled":false,"playbackMessageId":"","error":"no active profile"}`,
		},
		{
			name: "voice transcript",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceTranscript(voiceapp.VoiceTranscriptEvent{
					Text: "hello",
				})
			},
			event: ui.EventVoiceTranscript,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceTranscriptPayload)
				require.True(t, ok)
				require.Equal(t, "hello", payload.Text)
			},
			json: `{"text":"hello"}`,
		},
		{
			name: "voice interruption yield",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceInterruption(voiceapp.VoiceInterruptionEvent{
					SessionID:  "vs_1",
					Decision:   voicedomain.InterruptionYield,
					Transcript: "stop",
				})
			},
			event: ui.EventVoiceInterruption,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceInterruptionPayload)
				require.True(t, ok)
				require.Equal(t, "vs_1", payload.SessionID)
				require.Equal(t, "yield", payload.Decision)
				require.Equal(t, "stop", payload.Transcript)
			},
			json: `{"sessionId":"vs_1","decision":"yield","transcript":"stop"}`,
		},
		{
			name: "voice interruption retort",
			emit: func(sink *ui.VoiceEventSink) {
				sink.VoiceInterruption(voiceapp.VoiceInterruptionEvent{
					SessionID:  "vs_1",
					Decision:   voicedomain.InterruptionRetort,
					Transcript: "tease",
				})
			},
			event: ui.EventVoiceInterruption,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceInterruptionPayload)
				require.True(t, ok)
				require.Equal(t, "retort", payload.Decision)
				require.Equal(t, "tease", payload.Transcript)
			},
			json: `{"sessionId":"vs_1","decision":"retort","transcript":"tease"}`,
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
				require.Nil(t, payload.InputDbfs)
				require.False(t, payload.Processed)
				require.Empty(t, payload.Error)
			},
			json: `{"level":0.42,"processed":false}`,
		},
		{
			name: "voice mic level processed input",
			emit: func(sink *ui.VoiceEventSink) {
				inputDbfs := -23.5
				sink.VoiceMicLevel(voiceapp.VoiceMicLevelEvent{
					Level:     0.5,
					InputDbfs: &inputDbfs,
					Processed: true,
				})
			},
			event: ui.EventVoiceMicLevel,
			check: func(t *testing.T, data any) {
				payload, ok := data.(ui.VoiceMicLevelPayload)
				require.True(t, ok)
				require.Equal(t, 0.5, payload.Level)
				require.NotNil(t, payload.InputDbfs)
				require.Equal(t, -23.5, *payload.InputDbfs)
				require.True(t, payload.Processed)
				require.Empty(t, payload.Error)
			},
			json: `{"level":0.5,"inputDbfs":-23.5,"processed":true}`,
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
				require.Nil(t, payload.InputDbfs)
				require.False(t, payload.Processed)
				require.Equal(t, "microphone is unavailable: unplugged", payload.Error)
			},
			json: `{"level":0,"processed":false,"error":"microphone is unavailable: unplugged"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			emitter := &emitter{}
			sink := ui.NewVoiceEventSink(emitter)
			tc.emit(sink)

			events := emitter.snapshot()
			require.Len(t, events, 1)
			require.Equal(t, tc.event, events[0].name)
			tc.check(t, events[0].data)

			payload, err := json.Marshal(events[0].data)
			require.NoError(t, err)
			require.JSONEq(t, tc.json, string(payload))
		})
	}
}

func TestVoiceEventSinkNilEmitter(t *testing.T) {
	sink := ui.NewVoiceEventSink(nil)
	require.NotPanics(t, func() {
		sink.VoiceState(voiceapp.VoiceStateEvent{State: voicedomain.VoiceIdle})
		sink.VoiceTranscript(voiceapp.VoiceTranscriptEvent{Text: "hi"})
		sink.VoiceInterruption(voiceapp.VoiceInterruptionEvent{Decision: voicedomain.InterruptionYield})
		sink.VoiceMicLevel(voiceapp.VoiceMicLevelEvent{Level: 0.1})
	})
}

func TestVoiceServiceDraftSnapshotAndDismiss(t *testing.T) {
	backend := &fakeVoiceBackend{draft: voiceapp.VoiceDraftEvent{
		Version:          4,
		Status:           voicedomain.DraftRecoverable,
		Text:             "recovered text",
		CountdownMs:      0,
		AutoSend:         false,
		Recoverable:      true,
		PendingFragments: 0,
		Error:            "transcription failed",
	}}
	svc := ui.NewVoiceService(backend)
	got := svc.GetVoiceDraft()
	require.Equal(t, ui.VoiceDraft{
		Version:     4,
		Status:      "recoverable",
		Text:        "recovered text",
		Recoverable: true,
		Error:       "transcription failed",
	}, got)
	require.NoError(t, svc.DismissVoiceDraft())
	require.True(t, backend.draftDismissed)

	backend.dismissErr = voiceapp.ErrDraftActive
	require.ErrorContains(t, svc.DismissVoiceDraft(), "ui: dismiss voice draft: voice: draft is active")
}

func TestVoiceDraftEventSinkAndNilEmitter(t *testing.T) {
	em := &emitter{}
	sink := ui.NewVoiceEventSink(em)
	event := voiceapp.VoiceDraftEvent{
		Version:          7,
		Status:           voicedomain.DraftRecoverable,
		Text:             "recovered",
		CountdownMs:      0,
		AutoSend:         false,
		Recoverable:      true,
		PendingFragments: 1,
		Error:            "transcription failed",
	}
	sink.VoiceDraft(event)
	events := em.snapshot()
	require.Len(t, events, 1)
	require.Equal(t, ui.EventVoiceDraft, events[0].name)
	payload, ok := events[0].data.(ui.VoiceDraft)
	require.True(t, ok)
	require.Equal(t, ui.VoiceDraft{
		Version:          7,
		Status:           "recoverable",
		Text:             "recovered",
		CountdownMs:      0,
		AutoSend:         false,
		Recoverable:      true,
		PendingFragments: 1,
		Error:            "transcription failed",
	}, payload)

	nilSink := ui.NewVoiceEventSink(nil)
	require.NotPanics(t, func() { nilSink.VoiceDraft(event) })
}
