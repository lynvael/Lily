package domain_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
)

var testNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func mustSessionID(t *testing.T) domain.VoiceSessionID {
	t.Helper()
	id, err := domain.NewVoiceSessionID()
	require.NoError(t, err)
	return id
}

func newSession(t *testing.T) *domain.VoiceSession {
	t.Helper()
	v, err := domain.NewVoiceSession(mustSessionID(t), testNow)
	require.NoError(t, err)
	return v
}

func testSegment(t *testing.T) domain.SpeechSegment {
	t.Helper()
	seg, err := domain.NewSpeechSegment(make([]float32, 1600), 16000, 0)
	require.NoError(t, err)
	return seg
}

func testTranscript(t *testing.T) domain.Transcript {
	t.Helper()
	tr, err := domain.NewTranscript("hello", "en")
	require.NoError(t, err)
	return tr
}

func eventNames(events []domain.Event) []string {
	if len(events) == 0 {
		return nil
	}
	names := make([]string, 0, len(events))
	for _, e := range events {
		name := fmt.Sprintf("%T", e)
		if i := strings.LastIndex(name, "."); i >= 0 {
			name = name[i+1:]
		}
		names = append(names, name)
	}
	return names
}

func listeningSession(t *testing.T) *domain.VoiceSession {
	t.Helper()
	v := newSession(t)
	require.NoError(t, v.EnableMic(testNow))
	return v
}

func capturingSession(t *testing.T) *domain.VoiceSession {
	t.Helper()
	v := listeningSession(t)
	require.NoError(t, v.SpeechStarted(testNow))
	return v
}

func transcribingSession(t *testing.T) *domain.VoiceSession {
	t.Helper()
	v := capturingSession(t)
	require.NoError(t, v.SpeechEnded(testSegment(t), testNow))
	return v
}

func thinkingSession(t *testing.T) *domain.VoiceSession {
	t.Helper()
	v := transcribingSession(t)
	require.NoError(t, v.TranscriptReady(testTranscript(t), false, testNow))
	return v
}

func speakingSession(t *testing.T) *domain.VoiceSession {
	t.Helper()
	v := thinkingSession(t)
	require.NoError(t, v.SpeakingStarted(testNow))
	return v
}

func bargeInCapturingSession(t *testing.T) *domain.VoiceSession {
	t.Helper()
	v := speakingSession(t)
	require.NoError(t, v.Interrupted(testNow))
	return v
}

func bargeInTranscribingSession(t *testing.T) *domain.VoiceSession {
	t.Helper()
	v := bargeInCapturingSession(t)
	require.NoError(t, v.SpeechEnded(testSegment(t), testNow))
	return v
}

func arbitratingSession(t *testing.T) *domain.VoiceSession {
	t.Helper()
	v := bargeInTranscribingSession(t)
	require.NoError(t, v.TranscriptReady(testTranscript(t), true, testNow))
	return v
}

func TestNewVoiceSession(t *testing.T) {
	id := mustSessionID(t)
	v, err := domain.NewVoiceSession(id, testNow)
	require.NoError(t, err)
	require.Equal(t, id, v.ID())
	require.Equal(t, domain.VoiceIdle, v.State())
	require.False(t, v.MicEnabled())

	events := v.PullEvents()
	require.Len(t, events, 1)
	started, ok := events[0].(domain.VoiceSessionStarted)
	require.True(t, ok)
	require.Equal(t, id, started.SessionID)
	require.Equal(t, testNow, started.OccurredAt)
	require.Empty(t, v.PullEvents())
}

func TestNewVoiceSessionInvalidID(t *testing.T) {
	tests := []struct {
		name string
		id   domain.VoiceSessionID
	}{
		{name: "empty", id: ""},
		{name: "wrong prefix", id: "conv_0194f4a2-3b2e-7c1e-8f4a-1b2c3d4e5f60"},
		{name: "invalid uuid", id: "vs_not-a-uuid"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.NewVoiceSession(tc.id, testNow)
			require.Error(t, err)
		})
	}
}

func TestVoiceStateValidate(t *testing.T) {
	tests := []struct {
		name    string
		state   domain.VoiceState
		wantErr error
	}{
		{name: "idle", state: domain.VoiceIdle},
		{name: "listening", state: domain.VoiceListening},
		{name: "capturing", state: domain.VoiceCapturing},
		{name: "transcribing", state: domain.VoiceTranscribing},
		{name: "arbitrating", state: domain.VoiceArbitrating},
		{name: "thinking", state: domain.VoiceThinking},
		{name: "speaking", state: domain.VoiceSpeaking},
		{name: "empty", state: "", wantErr: domain.ErrInvalidVoiceState},
		{name: "unknown", state: "paused", wantErr: domain.ErrInvalidVoiceState},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.state.Validate()
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestInterruptionDecisionValidate(t *testing.T) {
	tests := []struct {
		name     string
		decision domain.InterruptionDecision
		wantErr  error
	}{
		{name: "yield", decision: domain.InterruptionYield},
		{name: "continue", decision: domain.InterruptionContinue},
		{name: "retort", decision: domain.InterruptionRetort},
		{name: "silence", decision: domain.InterruptionSilence},
		{name: "empty", decision: "", wantErr: domain.ErrInvalidDecision},
		{name: "unknown", decision: "stop", wantErr: domain.ErrInvalidDecision},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.decision.Validate()
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

type outcome struct {
	state  domain.VoiceState
	mic    bool
	events []string
}

const (
	fxIdle                = "idle"
	fxListening           = "listening"
	fxCapturing           = "capturing"
	fxBargeInCapturing    = "barge-in capturing"
	fxTranscribing        = "transcribing"
	fxBargeInTranscribing = "barge-in transcribing"
	fxArbitrating         = "arbitrating"
	fxThinkingMicOn       = "thinking mic on"
	fxThinkingMicOff      = "thinking mic off"
	fxSpeakingMicOn       = "speaking mic on"
	fxSpeakingMicOff      = "speaking mic off"
)

func TestVoiceSessionTransitionMatrix(t *testing.T) {
	fixtures := []struct {
		name  string
		state domain.VoiceState
		mic   bool
		build func(t *testing.T) *domain.VoiceSession
	}{
		{
			name:  fxIdle,
			state: domain.VoiceIdle,
			mic:   false,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return newSession(t)
			},
		},
		{
			name:  fxListening,
			state: domain.VoiceListening,
			mic:   true,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return listeningSession(t)
			},
		},
		{
			name:  fxCapturing,
			state: domain.VoiceCapturing,
			mic:   true,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return capturingSession(t)
			},
		},
		{
			name:  fxBargeInCapturing,
			state: domain.VoiceCapturing,
			mic:   true,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return bargeInCapturingSession(t)
			},
		},
		{
			name:  fxTranscribing,
			state: domain.VoiceTranscribing,
			mic:   true,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return transcribingSession(t)
			},
		},
		{
			name:  fxBargeInTranscribing,
			state: domain.VoiceTranscribing,
			mic:   true,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return bargeInTranscribingSession(t)
			},
		},
		{
			name:  fxArbitrating,
			state: domain.VoiceArbitrating,
			mic:   true,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return arbitratingSession(t)
			},
		},
		{
			name:  fxThinkingMicOn,
			state: domain.VoiceThinking,
			mic:   true,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return thinkingSession(t)
			},
		},
		{
			name:  fxThinkingMicOff,
			state: domain.VoiceThinking,
			mic:   false,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				v := thinkingSession(t)
				require.NoError(t, v.DisableMic(testNow))
				return v
			},
		},
		{
			name:  fxSpeakingMicOn,
			state: domain.VoiceSpeaking,
			mic:   true,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return speakingSession(t)
			},
		},
		{
			name:  fxSpeakingMicOff,
			state: domain.VoiceSpeaking,
			mic:   false,
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				v := speakingSession(t)
				require.NoError(t, v.DisableMic(testNow))
				return v
			},
		},
	}

	actions := []struct {
		name    string
		run     func(v *domain.VoiceSession) error
		allowed map[string]outcome
	}{
		{
			name: "EnableMic",
			run:  func(v *domain.VoiceSession) error { return v.EnableMic(testNow) },
			allowed: map[string]outcome{
				fxIdle:                {state: domain.VoiceListening, mic: true, events: []string{"MicEnabled"}},
				fxListening:           {state: domain.VoiceListening, mic: true},
				fxCapturing:           {state: domain.VoiceCapturing, mic: true},
				fxBargeInCapturing:    {state: domain.VoiceCapturing, mic: true},
				fxTranscribing:        {state: domain.VoiceTranscribing, mic: true},
				fxBargeInTranscribing: {state: domain.VoiceTranscribing, mic: true},
				fxArbitrating:         {state: domain.VoiceArbitrating, mic: true},
				fxThinkingMicOn:       {state: domain.VoiceThinking, mic: true},
				fxThinkingMicOff:      {state: domain.VoiceThinking, mic: true, events: []string{"MicEnabled"}},
				fxSpeakingMicOn:       {state: domain.VoiceSpeaking, mic: true},
				fxSpeakingMicOff:      {state: domain.VoiceSpeaking, mic: true, events: []string{"MicEnabled"}},
			},
		},
		{
			name: "DisableMic",
			run:  func(v *domain.VoiceSession) error { return v.DisableMic(testNow) },
			allowed: map[string]outcome{
				fxIdle:                {state: domain.VoiceIdle, mic: false},
				fxListening:           {state: domain.VoiceIdle, mic: false, events: []string{"MicDisabled"}},
				fxCapturing:           {state: domain.VoiceIdle, mic: false, events: []string{"MicDisabled"}},
				fxBargeInCapturing:    {state: domain.VoiceSpeaking, mic: false, events: []string{"MicDisabled"}},
				fxTranscribing:        {state: domain.VoiceIdle, mic: false, events: []string{"MicDisabled"}},
				fxBargeInTranscribing: {state: domain.VoiceSpeaking, mic: false, events: []string{"MicDisabled"}},
				fxArbitrating:         {state: domain.VoiceSpeaking, mic: false, events: []string{"MicDisabled"}},
				fxThinkingMicOn:       {state: domain.VoiceThinking, mic: false, events: []string{"MicDisabled"}},
				fxThinkingMicOff:      {state: domain.VoiceThinking, mic: false},
				fxSpeakingMicOn:       {state: domain.VoiceSpeaking, mic: false, events: []string{"MicDisabled"}},
				fxSpeakingMicOff:      {state: domain.VoiceSpeaking, mic: false},
			},
		},
		{
			name: "SpeechStarted",
			run:  func(v *domain.VoiceSession) error { return v.SpeechStarted(testNow) },
			allowed: map[string]outcome{
				fxListening: {state: domain.VoiceCapturing, mic: true, events: []string{"SpeechStarted"}},
			},
		},
		{
			name: "SpeechEnded",
			run: func(v *domain.VoiceSession) error {
				seg, err := domain.NewSpeechSegment(make([]float32, 1600), 16000, 0)
				if err != nil {
					return err
				}
				return v.SpeechEnded(seg, testNow)
			},
			allowed: map[string]outcome{
				fxCapturing:        {state: domain.VoiceTranscribing, mic: true, events: []string{"SpeechSegmentCaptured"}},
				fxBargeInCapturing: {state: domain.VoiceTranscribing, mic: true, events: []string{"SpeechSegmentCaptured"}},
			},
		},
		{
			name: "SpeechDiscarded",
			run:  func(v *domain.VoiceSession) error { return v.SpeechDiscarded(testNow) },
			allowed: map[string]outcome{
				fxCapturing:        {state: domain.VoiceListening, mic: true, events: []string{"SpeechDiscarded"}},
				fxBargeInCapturing: {state: domain.VoiceSpeaking, mic: true, events: []string{"SpeechDiscarded"}},
			},
		},
		{
			name: "AbortPendingSpeech",
			run:  func(v *domain.VoiceSession) error { return v.AbortPendingSpeech(testNow) },
			allowed: map[string]outcome{
				fxCapturing:           {state: domain.VoiceListening, mic: true, events: []string{"SpeechDiscarded"}},
				fxBargeInCapturing:    {state: domain.VoiceListening, mic: true, events: []string{"SpeechDiscarded"}},
				fxTranscribing:        {state: domain.VoiceListening, mic: true, events: []string{"SpeechDiscarded"}},
				fxBargeInTranscribing: {state: domain.VoiceListening, mic: true, events: []string{"SpeechDiscarded"}},
				fxArbitrating:         {state: domain.VoiceListening, mic: true, events: []string{"SpeechDiscarded"}},
			},
		},
		{
			name: "TranscriptReady without arbiter",
			run: func(v *domain.VoiceSession) error {
				tr, err := domain.NewTranscript("hello", "en")
				if err != nil {
					return err
				}
				return v.TranscriptReady(tr, false, testNow)
			},
			allowed: map[string]outcome{
				fxTranscribing:        {state: domain.VoiceThinking, mic: true, events: []string{"TranscriptReady"}},
				fxBargeInTranscribing: {state: domain.VoiceThinking, mic: true, events: []string{"TranscriptReady", "InterruptionDecided"}},
			},
		},
		{
			name: "TranscriptReady with arbiter",
			run: func(v *domain.VoiceSession) error {
				tr, err := domain.NewTranscript("hello", "en")
				if err != nil {
					return err
				}
				return v.TranscriptReady(tr, true, testNow)
			},
			allowed: map[string]outcome{
				fxTranscribing:        {state: domain.VoiceThinking, mic: true, events: []string{"TranscriptReady"}},
				fxBargeInTranscribing: {state: domain.VoiceArbitrating, mic: true, events: []string{"TranscriptReady"}},
			},
		},
		{
			name: "TranscriptionFailed",
			run:  func(v *domain.VoiceSession) error { return v.TranscriptionFailed(testNow) },
			allowed: map[string]outcome{
				fxTranscribing:        {state: domain.VoiceListening, mic: true, events: []string{"TranscriptionFailed"}},
				fxBargeInTranscribing: {state: domain.VoiceSpeaking, mic: true, events: []string{"TranscriptionFailed"}},
			},
		},
		{
			name: "NoSpeechDetected",
			run:  func(v *domain.VoiceSession) error { return v.NoSpeechDetected(testNow) },
			allowed: map[string]outcome{
				fxTranscribing:        {state: domain.VoiceListening, mic: true, events: []string{"NoSpeechDetected"}},
				fxBargeInTranscribing: {state: domain.VoiceSpeaking, mic: true, events: []string{"NoSpeechDetected"}},
			},
		},
		{
			name: "Interrupted",
			run:  func(v *domain.VoiceSession) error { return v.Interrupted(testNow) },
			allowed: map[string]outcome{
				fxSpeakingMicOn: {state: domain.VoiceCapturing, mic: true, events: []string{"BargeInDetected"}},
			},
		},
		{
			name: "InterruptionDecided yield",
			run: func(v *domain.VoiceSession) error {
				return v.InterruptionDecided(domain.InterruptionYield, testNow)
			},
			allowed: map[string]outcome{
				fxArbitrating: {state: domain.VoiceThinking, mic: true, events: []string{"InterruptionDecided"}},
			},
		},
		{
			name: "InterruptionDecided continue",
			run: func(v *domain.VoiceSession) error {
				return v.InterruptionDecided(domain.InterruptionContinue, testNow)
			},
			allowed: map[string]outcome{
				fxArbitrating: {state: domain.VoiceSpeaking, mic: true, events: []string{"InterruptionDecided"}},
			},
		},
		{
			name: "InterruptionDecided retort",
			run: func(v *domain.VoiceSession) error {
				return v.InterruptionDecided(domain.InterruptionRetort, testNow)
			},
			allowed: map[string]outcome{
				fxArbitrating: {state: domain.VoiceThinking, mic: true, events: []string{"InterruptionDecided"}},
			},
		},
		{
			name: "InterruptionDecided silence",
			run: func(v *domain.VoiceSession) error {
				return v.InterruptionDecided(domain.InterruptionSilence, testNow)
			},
			allowed: map[string]outcome{
				fxArbitrating: {state: domain.VoiceThinking, mic: true, events: []string{"InterruptionDecided"}},
			},
		},
		{
			name: "SpeakingStarted",
			run:  func(v *domain.VoiceSession) error { return v.SpeakingStarted(testNow) },
			allowed: map[string]outcome{
				fxThinkingMicOn:  {state: domain.VoiceSpeaking, mic: true, events: []string{"SpeakingStarted"}},
				fxThinkingMicOff: {state: domain.VoiceSpeaking, mic: false, events: []string{"SpeakingStarted"}},
			},
		},
		{
			name: "SpeakingFinished",
			run:  func(v *domain.VoiceSession) error { return v.SpeakingFinished(testNow) },
			allowed: map[string]outcome{
				fxSpeakingMicOn:  {state: domain.VoiceListening, mic: true, events: []string{"SpeakingFinished"}},
				fxSpeakingMicOff: {state: domain.VoiceIdle, mic: false, events: []string{"SpeakingFinished"}},
			},
		},
		{
			name: "SpeakingFailed",
			run:  func(v *domain.VoiceSession) error { return v.SpeakingFailed(testNow) },
			allowed: map[string]outcome{
				fxSpeakingMicOn:  {state: domain.VoiceListening, mic: true, events: []string{"SpeakingFailed"}},
				fxSpeakingMicOff: {state: domain.VoiceIdle, mic: false, events: []string{"SpeakingFailed"}},
			},
		},
		{
			name: "ReplyFailed",
			run:  func(v *domain.VoiceSession) error { return v.ReplyFailed(testNow) },
			allowed: map[string]outcome{
				fxThinkingMicOn:  {state: domain.VoiceListening, mic: true, events: []string{"ReplyFailed"}},
				fxThinkingMicOff: {state: domain.VoiceIdle, mic: false, events: []string{"ReplyFailed"}},
			},
		},
		{
			name: "StartPendingTurn",
			run:  func(v *domain.VoiceSession) error { return v.StartPendingTurn(testNow) },
			allowed: map[string]outcome{
				fxListening: {state: domain.VoiceThinking, mic: true, events: []string{"PendingTurnStarted"}},
			},
		},
		{
			name: "Stop",
			run:  func(v *domain.VoiceSession) error { return v.Stop(testNow) },
			allowed: map[string]outcome{
				fxIdle:                {state: domain.VoiceIdle, mic: false},
				fxListening:           {state: domain.VoiceIdle, mic: false, events: []string{"VoiceSessionStopped"}},
				fxCapturing:           {state: domain.VoiceIdle, mic: false, events: []string{"VoiceSessionStopped"}},
				fxBargeInCapturing:    {state: domain.VoiceIdle, mic: false, events: []string{"VoiceSessionStopped"}},
				fxTranscribing:        {state: domain.VoiceIdle, mic: false, events: []string{"VoiceSessionStopped"}},
				fxBargeInTranscribing: {state: domain.VoiceIdle, mic: false, events: []string{"VoiceSessionStopped"}},
				fxArbitrating:         {state: domain.VoiceIdle, mic: false, events: []string{"VoiceSessionStopped"}},
				fxThinkingMicOn:       {state: domain.VoiceIdle, mic: false, events: []string{"VoiceSessionStopped"}},
				fxThinkingMicOff:      {state: domain.VoiceIdle, mic: false, events: []string{"VoiceSessionStopped"}},
				fxSpeakingMicOn:       {state: domain.VoiceIdle, mic: false, events: []string{"VoiceSessionStopped"}},
				fxSpeakingMicOff:      {state: domain.VoiceIdle, mic: false, events: []string{"VoiceSessionStopped"}},
			},
		},
	}

	for _, f := range fixtures {
		for _, a := range actions {
			t.Run(f.name+"/"+a.name, func(t *testing.T) {
				v := f.build(t)
				v.PullEvents()

				err := a.run(v)
				exp, allowed := a.allowed[f.name]
				if !allowed {
					require.ErrorIs(t, err, domain.ErrInvalidStateTransition)
					require.Equal(t, f.state, v.State())
					require.Equal(t, f.mic, v.MicEnabled())
					require.Empty(t, v.PullEvents())
					return
				}
				require.NoError(t, err)
				require.Equal(t, exp.state, v.State())
				require.Equal(t, exp.mic, v.MicEnabled())
				require.Equal(t, exp.events, eventNames(v.PullEvents()))
			})
		}
	}
}

func TestVoiceSessionSpeechEndedRejectsInvalidSegment(t *testing.T) {
	tests := []struct {
		name    string
		segment domain.SpeechSegment
	}{
		{name: "zero value", segment: domain.SpeechSegment{}},
		{name: "empty samples", segment: domain.SpeechSegment{SampleRate: 16000}},
		{name: "wrong sample rate", segment: domain.SpeechSegment{Samples: []float32{0.1}, SampleRate: 8000}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := capturingSession(t)
			v.PullEvents()

			err := v.SpeechEnded(tc.segment, testNow)
			require.ErrorIs(t, err, domain.ErrInvalidSegment)
			require.Equal(t, domain.VoiceCapturing, v.State())
			require.Empty(t, v.PullEvents())
		})
	}

	t.Run("segment buffer is copied", func(t *testing.T) {
		v := capturingSession(t)
		v.PullEvents()

		samples := []float32{0.25, -0.5}
		seg, err := domain.NewSpeechSegment(samples, 16000, 100*time.Millisecond)
		require.NoError(t, err)
		require.NoError(t, v.SpeechEnded(seg, testNow))
		samples[0] = 0.9

		events := v.PullEvents()
		require.Len(t, events, 1)
		captured, ok := events[0].(domain.SpeechSegmentCaptured)
		require.True(t, ok)
		require.Equal(t, []float32{0.25, -0.5}, captured.Segment.Samples)
		require.Equal(t, 16000, captured.Segment.SampleRate)
		require.Equal(t, 100*time.Millisecond, captured.Segment.StartedAt)
	})
}

func TestVoiceSessionTranscriptReadyRejectsEmptyTranscript(t *testing.T) {
	tests := []struct {
		name       string
		transcript domain.Transcript
	}{
		{name: "empty text", transcript: domain.Transcript{}},
		{name: "blank text", transcript: domain.Transcript{Text: "   ", Language: "en"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := transcribingSession(t)
			v.PullEvents()

			err := v.TranscriptReady(tc.transcript, false, testNow)
			require.ErrorIs(t, err, domain.ErrEmptyTranscript)
			require.Equal(t, domain.VoiceTranscribing, v.State())
			require.Empty(t, v.PullEvents())
		})
	}
}

func TestVoiceSessionInterruptionDecidedRejectsInvalidDecision(t *testing.T) {
	tests := []struct {
		name     string
		decision domain.InterruptionDecision
	}{
		{name: "empty", decision: ""},
		{name: "unknown", decision: "stop"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := arbitratingSession(t)
			v.PullEvents()

			err := v.InterruptionDecided(tc.decision, testNow)
			require.ErrorIs(t, err, domain.ErrInvalidDecision)
			require.Equal(t, domain.VoiceArbitrating, v.State())
			require.Empty(t, v.PullEvents())
		})
	}

	t.Run("invalid decision rejected before the state check", func(t *testing.T) {
		v := newSession(t)
		v.PullEvents()

		err := v.InterruptionDecided(domain.InterruptionDecision("stop"), testNow)
		require.ErrorIs(t, err, domain.ErrInvalidDecision)
		require.Equal(t, domain.VoiceIdle, v.State())
		require.Empty(t, v.PullEvents())
	})
}

func TestVoiceSessionInterruptedRequiresMic(t *testing.T) {
	v := speakingSession(t)
	require.NoError(t, v.DisableMic(testNow))
	v.PullEvents()

	err := v.Interrupted(testNow)
	require.ErrorIs(t, err, domain.ErrInvalidStateTransition)
	require.Equal(t, domain.VoiceSpeaking, v.State())
	require.False(t, v.MicEnabled())
	require.Empty(t, v.PullEvents())
}

func TestVoiceSessionBargeInWithoutArbiter(t *testing.T) {
	v := speakingSession(t)
	v.PullEvents()

	require.NoError(t, v.Interrupted(testNow))
	require.Equal(t, domain.VoiceCapturing, v.State())
	require.Equal(t, []string{"BargeInDetected"}, eventNames(v.PullEvents()))

	require.NoError(t, v.SpeechEnded(testSegment(t), testNow))
	require.Equal(t, domain.VoiceTranscribing, v.State())
	require.Equal(t, []string{"SpeechSegmentCaptured"}, eventNames(v.PullEvents()))

	require.NoError(t, v.TranscriptReady(domain.Transcript{Text: "stop", Language: "en"}, false, testNow))
	require.Equal(t, domain.VoiceThinking, v.State())
	require.True(t, v.MicEnabled())

	events := v.PullEvents()
	require.Equal(t, []string{"TranscriptReady", "InterruptionDecided"}, eventNames(events))
	decided, ok := events[1].(domain.InterruptionDecided)
	require.True(t, ok)
	require.Equal(t, domain.InterruptionYield, decided.Decision)
	require.Equal(t, v.ID(), decided.SessionID)
	require.Equal(t, testNow, decided.OccurredAt)
}

func TestVoiceSessionBargeInWithArbiter(t *testing.T) {
	t.Run("transcript moves to arbitrating", func(t *testing.T) {
		v := bargeInTranscribingSession(t)
		v.PullEvents()

		require.NoError(t, v.TranscriptReady(testTranscript(t), true, testNow))
		require.Equal(t, domain.VoiceArbitrating, v.State())
		require.True(t, v.MicEnabled())
		require.Equal(t, []string{"TranscriptReady"}, eventNames(v.PullEvents()))
	})

	decisions := []struct {
		name      string
		decision  domain.InterruptionDecision
		wantState domain.VoiceState
	}{
		{name: "yield", decision: domain.InterruptionYield, wantState: domain.VoiceThinking},
		{name: "continue", decision: domain.InterruptionContinue, wantState: domain.VoiceSpeaking},
		{name: "retort", decision: domain.InterruptionRetort, wantState: domain.VoiceThinking},
		{name: "silence", decision: domain.InterruptionSilence, wantState: domain.VoiceThinking},
	}
	for _, tc := range decisions {
		t.Run(tc.name, func(t *testing.T) {
			v := arbitratingSession(t)
			v.PullEvents()

			require.NoError(t, v.InterruptionDecided(tc.decision, testNow))
			require.Equal(t, tc.wantState, v.State())
			require.True(t, v.MicEnabled())

			events := v.PullEvents()
			require.Equal(t, []string{"InterruptionDecided"}, eventNames(events))
			decided, ok := events[0].(domain.InterruptionDecided)
			require.True(t, ok)
			require.Equal(t, tc.decision, decided.Decision)
			require.Equal(t, v.ID(), decided.SessionID)
			require.Equal(t, testNow, decided.OccurredAt)
		})
	}
}

func TestVoiceSessionInterruptingClearedAfterDecision(t *testing.T) {
	tests := []struct {
		name     string
		decision domain.InterruptionDecision
	}{
		{name: "yield", decision: domain.InterruptionYield},
		{name: "continue", decision: domain.InterruptionContinue},
		{name: "retort", decision: domain.InterruptionRetort},
		{name: "silence", decision: domain.InterruptionSilence},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := arbitratingSession(t)
			require.NoError(t, v.InterruptionDecided(tc.decision, testNow))

			if tc.decision != domain.InterruptionContinue {
				require.NoError(t, v.SpeakingStarted(testNow))
			}
			require.NoError(t, v.SpeakingFinished(testNow))
			require.Equal(t, domain.VoiceListening, v.State())

			// A new phrase must be a normal capture, not another barge-in.
			require.NoError(t, v.SpeechStarted(testNow))
			require.NoError(t, v.SpeechEnded(testSegment(t), testNow))
			require.NoError(t, v.TranscriptReady(testTranscript(t), false, testNow))
			require.Equal(t, domain.VoiceThinking, v.State())
		})
	}
}

func TestVoiceSessionBargeInAbortClearsInterrupting(t *testing.T) {
	tests := []struct {
		name        string
		build       func(t *testing.T) *domain.VoiceSession
		abort       func(v *domain.VoiceSession) error
		abortEvents []string
	}{
		{
			name: "speech discarded",
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return bargeInCapturingSession(t)
			},
			abort:       func(v *domain.VoiceSession) error { return v.SpeechDiscarded(testNow) },
			abortEvents: []string{"SpeechDiscarded"},
		},
		{
			name: "transcription failed",
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return bargeInTranscribingSession(t)
			},
			abort:       func(v *domain.VoiceSession) error { return v.TranscriptionFailed(testNow) },
			abortEvents: []string{"TranscriptionFailed"},
		},
		{
			name: "no speech detected",
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return bargeInTranscribingSession(t)
			},
			abort:       func(v *domain.VoiceSession) error { return v.NoSpeechDetected(testNow) },
			abortEvents: []string{"NoSpeechDetected"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.build(t)
			v.PullEvents()

			require.NoError(t, tc.abort(v))
			require.Equal(t, domain.VoiceSpeaking, v.State())
			require.True(t, v.MicEnabled())
			require.Equal(t, tc.abortEvents, eventNames(v.PullEvents()))

			require.NoError(t, v.SpeakingFinished(testNow))
			require.Equal(t, domain.VoiceListening, v.State())

			// A new phrase must be a normal capture, not another barge-in.
			require.NoError(t, v.SpeechStarted(testNow))
			require.NoError(t, v.SpeechEnded(testSegment(t), testNow))
			require.NoError(t, v.TranscriptReady(testTranscript(t), false, testNow))
			require.Equal(t, domain.VoiceThinking, v.State())
		})
	}
}

func TestVoiceSessionNoSpeechDetected(t *testing.T) {
	tests := []struct {
		name      string
		build     func(t *testing.T) *domain.VoiceSession
		wantState domain.VoiceState
		wantErr   bool
	}{
		{
			name:      "normal capture returns to listening",
			build:     transcribingSession,
			wantState: domain.VoiceListening,
		},
		{
			name:      "barge-in capture returns to speaking",
			build:     bargeInTranscribingSession,
			wantState: domain.VoiceSpeaking,
		},
		{
			name:    "invalid from idle",
			build:   func(t *testing.T) *domain.VoiceSession { t.Helper(); return newSession(t) },
			wantErr: true,
		},
		{
			name:    "invalid from capturing",
			build:   capturingSession,
			wantErr: true,
		},
		{
			name:    "invalid from listening",
			build:   listeningSession,
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.build(t)
			v.PullEvents()

			err := v.NoSpeechDetected(testNow)
			if tc.wantErr {
				require.ErrorIs(t, err, domain.ErrInvalidStateTransition)
				require.Equal(t, tc.build(t).State(), v.State())
				require.Empty(t, v.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantState, v.State())
			require.Equal(t, []string{"NoSpeechDetected"}, eventNames(v.PullEvents()))
		})
	}

	t.Run("invalid transition target in message", func(t *testing.T) {
		v := listeningSession(t)
		err := v.NoSpeechDetected(testNow)
		require.ErrorIs(t, err, domain.ErrInvalidStateTransition)
		require.Contains(t, err.Error(), "listening -> listening")
	})
}

func TestVoiceSessionDisableMicDuringBargeIn(t *testing.T) {
	tests := []struct {
		name  string
		build func(t *testing.T) *domain.VoiceSession
	}{
		{
			name: "capturing",
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return bargeInCapturingSession(t)
			},
		},
		{
			name: "transcribing",
			build: func(t *testing.T) *domain.VoiceSession {
				t.Helper()
				return bargeInTranscribingSession(t)
			},
		},
		{
			name:  "arbitrating",
			build: arbitratingSession,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.build(t)
			v.PullEvents()

			require.NoError(t, v.DisableMic(testNow))
			require.Equal(t, domain.VoiceSpeaking, v.State())
			require.False(t, v.MicEnabled())
			require.Equal(t, []string{"MicDisabled"}, eventNames(v.PullEvents()))

			require.NoError(t, v.SpeakingFinished(testNow))
			require.Equal(t, domain.VoiceIdle, v.State())
			require.Equal(t, []string{"SpeakingFinished"}, eventNames(v.PullEvents()))

			require.NoError(t, v.EnableMic(testNow))
			require.NoError(t, v.SpeechStarted(testNow))
			require.NoError(t, v.SpeechEnded(testSegment(t), testNow))
			require.NoError(t, v.TranscriptReady(testTranscript(t), false, testNow))
			require.Equal(t, domain.VoiceThinking, v.State())
		})
	}
}

func TestVoiceSessionPendingTurnFlow(t *testing.T) {
	v := arbitratingSession(t)
	require.NoError(t, v.InterruptionDecided(domain.InterruptionContinue, testNow))
	require.Equal(t, domain.VoiceSpeaking, v.State())
	v.PullEvents()

	require.NoError(t, v.SpeakingFinished(testNow))
	require.Equal(t, domain.VoiceListening, v.State())
	require.Equal(t, []string{"SpeakingFinished"}, eventNames(v.PullEvents()))

	require.NoError(t, v.StartPendingTurn(testNow))
	require.Equal(t, domain.VoiceThinking, v.State())
	require.Equal(t, []string{"PendingTurnStarted"}, eventNames(v.PullEvents()))

	require.NoError(t, v.SpeakingStarted(testNow))
	require.Equal(t, domain.VoiceSpeaking, v.State())
	require.NoError(t, v.SpeakingFinished(testNow))
	require.Equal(t, domain.VoiceListening, v.State())
}

func TestVoiceSessionStop(t *testing.T) {
	t.Run("idle stop is a no-op", func(t *testing.T) {
		v := newSession(t)
		v.PullEvents()

		require.NoError(t, v.Stop(testNow))
		require.Equal(t, domain.VoiceIdle, v.State())
		require.False(t, v.MicEnabled())
		require.Empty(t, v.PullEvents())
	})

	tests := []struct {
		name  string
		build func(t *testing.T) *domain.VoiceSession
	}{
		{name: "listening", build: func(t *testing.T) *domain.VoiceSession { t.Helper(); return listeningSession(t) }},
		{name: "capturing", build: func(t *testing.T) *domain.VoiceSession { t.Helper(); return capturingSession(t) }},
		{name: "transcribing", build: func(t *testing.T) *domain.VoiceSession { t.Helper(); return transcribingSession(t) }},
		{name: "arbitrating", build: arbitratingSession},
		{name: "thinking", build: func(t *testing.T) *domain.VoiceSession { t.Helper(); return thinkingSession(t) }},
		{name: "speaking", build: func(t *testing.T) *domain.VoiceSession { t.Helper(); return speakingSession(t) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.build(t)
			v.PullEvents()

			require.NoError(t, v.Stop(testNow))
			require.Equal(t, domain.VoiceIdle, v.State())
			require.False(t, v.MicEnabled())

			events := v.PullEvents()
			require.Len(t, events, 1)
			stopped, ok := events[0].(domain.VoiceSessionStopped)
			require.True(t, ok)
			require.Equal(t, v.ID(), stopped.SessionID)
			require.Equal(t, testNow, stopped.OccurredAt)
		})
	}
}

func TestVoiceSessionPullEvents(t *testing.T) {
	t.Run("events are cleared after pull", func(t *testing.T) {
		v := newSession(t)
		require.Len(t, v.PullEvents(), 1)
		require.Empty(t, v.PullEvents())
	})

	t.Run("accumulates in order and drains", func(t *testing.T) {
		v := newSession(t)
		require.NoError(t, v.EnableMic(testNow))
		require.NoError(t, v.SpeechStarted(testNow))
		require.Equal(
			t,
			[]string{"VoiceSessionStarted", "MicEnabled", "SpeechStarted"},
			eventNames(v.PullEvents()),
		)
		require.Empty(t, v.PullEvents())
	})

	t.Run("failed transition emits no events", func(t *testing.T) {
		v := newSession(t)
		v.PullEvents()

		require.ErrorIs(t, v.SpeechStarted(testNow), domain.ErrInvalidStateTransition)
		require.Empty(t, v.PullEvents())
	})
}

func TestVoiceSessionEventPayloads(t *testing.T) {
	id := mustSessionID(t)
	v, err := domain.NewVoiceSession(id, testNow)
	require.NoError(t, err)

	t1 := testNow.Add(time.Second)
	t2 := testNow.Add(2 * time.Second)
	t3 := testNow.Add(3 * time.Second)
	t4 := testNow.Add(4 * time.Second)
	t5 := testNow.Add(5 * time.Second)
	t6 := testNow.Add(6 * time.Second)

	seg, err := domain.NewSpeechSegment([]float32{0.1, 0.2}, 16000, 100*time.Millisecond)
	require.NoError(t, err)

	require.NoError(t, v.EnableMic(t1))
	require.NoError(t, v.SpeechStarted(t2))
	require.NoError(t, v.SpeechEnded(seg, t3))
	require.NoError(t, v.TranscriptReady(domain.Transcript{Text: "  hello  ", Language: " en "}, false, t4))
	require.NoError(t, v.SpeakingStarted(t5))
	require.NoError(t, v.SpeakingFinished(t6))

	events := v.PullEvents()
	require.Len(t, events, 7)

	started, ok := events[0].(domain.VoiceSessionStarted)
	require.True(t, ok)
	require.Equal(t, id, started.SessionID)
	require.Equal(t, testNow, started.OccurredAt)

	micEnabled, ok := events[1].(domain.MicEnabled)
	require.True(t, ok)
	require.Equal(t, id, micEnabled.SessionID)
	require.Equal(t, t1, micEnabled.OccurredAt)

	speechStarted, ok := events[2].(domain.SpeechStarted)
	require.True(t, ok)
	require.Equal(t, id, speechStarted.SessionID)
	require.Equal(t, t2, speechStarted.OccurredAt)

	captured, ok := events[3].(domain.SpeechSegmentCaptured)
	require.True(t, ok)
	require.Equal(t, id, captured.SessionID)
	require.Equal(t, t3, captured.OccurredAt)
	require.Equal(t, []float32{0.1, 0.2}, captured.Segment.Samples)
	require.Equal(t, 16000, captured.Segment.SampleRate)
	require.Equal(t, 100*time.Millisecond, captured.Segment.StartedAt)

	transcriptReady, ok := events[4].(domain.TranscriptReady)
	require.True(t, ok)
	require.Equal(t, id, transcriptReady.SessionID)
	require.Equal(t, t4, transcriptReady.OccurredAt)
	require.Equal(t, "hello", transcriptReady.Transcript.Text)
	require.Equal(t, "en", transcriptReady.Transcript.Language)

	speakingStarted, ok := events[5].(domain.SpeakingStarted)
	require.True(t, ok)
	require.Equal(t, id, speakingStarted.SessionID)
	require.Equal(t, t5, speakingStarted.OccurredAt)

	speakingFinished, ok := events[6].(domain.SpeakingFinished)
	require.True(t, ok)
	require.Equal(t, id, speakingFinished.SessionID)
	require.Equal(t, t6, speakingFinished.OccurredAt)
}

func TestVoiceSessionPlaybackStoppedAndReplyFinished(t *testing.T) {
	t.Run("playback stopped moves speaking to thinking", func(t *testing.T) {
		v := speakingSession(t)
		v.PullEvents()
		later := testNow.Add(time.Second)
		require.NoError(t, v.PlaybackStopped(later))
		require.Equal(t, domain.VoiceThinking, v.State())
		events := v.PullEvents()
		require.Len(t, events, 1)
		stopped, ok := events[0].(domain.PlaybackStopped)
		require.True(t, ok)
		require.Equal(t, v.ID(), stopped.SessionID)
		require.Equal(t, later, stopped.OccurredAt)
	})

	t.Run("playback stopped requires speaking", func(t *testing.T) {
		v := thinkingSession(t)
		require.ErrorIs(t, v.PlaybackStopped(testNow), domain.ErrInvalidStateTransition)
	})

	t.Run("reply finished returns to mic target", func(t *testing.T) {
		tests := []struct {
			name string
			mic  bool
			want domain.VoiceState
		}{
			{name: "mic on listening", mic: true, want: domain.VoiceListening},
			{name: "mic off idle", mic: false, want: domain.VoiceIdle},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				v := thinkingSession(t)
				if !tc.mic {
					require.NoError(t, v.DisableMic(testNow))
				}
				v.PullEvents()
				later := testNow.Add(time.Second)
				require.NoError(t, v.ReplyFinished(later))
				require.Equal(t, tc.want, v.State())
				events := v.PullEvents()
				require.Len(t, events, 1)
				finished, ok := events[0].(domain.ReplyFinished)
				require.True(t, ok)
				require.Equal(t, v.ID(), finished.SessionID)
				require.Equal(t, later, finished.OccurredAt)
			})
		}
	})

	t.Run("reply finished requires thinking", func(t *testing.T) {
		v := speakingSession(t)
		require.ErrorIs(t, v.ReplyFinished(testNow), domain.ErrInvalidStateTransition)
	})
}

func TestVoiceSessionInvalidTransitionMessage(t *testing.T) {
	v := newSession(t)
	err := v.SpeechStarted(testNow)
	require.ErrorIs(t, err, domain.ErrInvalidStateTransition)
	require.Contains(t, err.Error(), "idle")
	require.Contains(t, err.Error(), "capturing")

	fresh := newSession(t)
	err = fresh.StartPendingTurn(testNow)
	require.ErrorIs(t, err, domain.ErrInvalidStateTransition)
	require.Contains(t, err.Error(), "idle")
	require.Contains(t, err.Error(), "thinking")
}
