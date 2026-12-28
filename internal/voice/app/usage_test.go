package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type recordingVoiceUsage struct {
	mu        sync.Mutex
	speech    []ports.SpeechUsageEntry
	decisions []ports.DecisionUsageEntry
	err       error
	deadlines bool
}

func (r *recordingVoiceUsage) RecordSpeechUsage(ctx context.Context, entry ports.SpeechUsageEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := ctx.Deadline(); ok {
		r.deadlines = true
	}
	r.speech = append(r.speech, entry)
	return r.err
}

func (r *recordingVoiceUsage) RecordDecisionUsage(ctx context.Context, entry ports.DecisionUsageEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := ctx.Deadline(); ok {
		r.deadlines = true
	}
	r.decisions = append(r.decisions, entry)
	return r.err
}

func (r *recordingVoiceUsage) speechSnapshot() []ports.SpeechUsageEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ports.SpeechUsageEntry, len(r.speech))
	copy(out, r.speech)
	return out
}

func (r *recordingVoiceUsage) decisionSnapshot() []ports.DecisionUsageEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ports.DecisionUsageEntry, len(r.decisions))
	copy(out, r.decisions)
	return out
}

func speechEntriesOfKind(entries []ports.SpeechUsageEntry, kind ports.UsageKind) []ports.SpeechUsageEntry {
	out := make([]ports.SpeechUsageEntry, 0)
	for _, entry := range entries {
		if entry.Kind == kind {
			out = append(out, entry)
		}
	}
	return out
}

func TestSTTUsageRecording(t *testing.T) {
	tests := []struct {
		name         string
		script       any
		wantOutcome  ports.UsageOutcome
		wantAttached bool
	}{
		{name: "success", script: "hello", wantOutcome: ports.UsageOutcomeOK, wantAttached: true},
		{name: "empty transcript is ok", script: "   ", wantOutcome: ports.UsageOutcomeOK},
		{name: "transcription failure", script: errors.New("stt down"), wantOutcome: ports.UsageOutcomeFailed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.dialogue.addReply("ok.")
			env.sttFactory.setTranscribeFn(newTranscriptScript(tc.script).fn)
			rec := &recordingVoiceUsage{}
			env.start(WithUsageRecorder(rec))
			env.enableMic()
			env.feedSegment(8)
			env.waitFor("stt usage entry", func() bool {
				return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)) >= 1
			})

			entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
			require.Len(t, entries, 1)
			entry := entries[0]
			require.Equal(t, env.convID, entry.ConversationID)
			require.NotEmpty(t, entry.SessionID)
			require.Equal(t, engines.ProfileID("stt-profile"), entry.ProfileID)
			require.Equal(t, tc.wantOutcome, entry.Outcome)
			require.Greater(t, entry.AudioIn, time.Duration(0))
			require.GreaterOrEqual(t, entry.Duration, time.Duration(0))
			require.Zero(t, entry.CharsIn)
			require.True(t, rec.deadlines)
			if tc.wantAttached {
				messages := env.messages(env.convID)
				require.Len(t, messages, 2)
				require.Equal(t, messages[0].ID, entry.MessageID)
			} else {
				require.Empty(t, entry.MessageID)
			}
		})
	}
}

func TestSTTRecordsConversationCapturedAtCallStart(t *testing.T) {
	env := newTestEnv(t)
	env.dialogue.addReply("ok.")
	started := make(chan struct{})
	release := make(chan struct{})
	env.sttFactory.setTranscribeFn(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		close(started)
		<-release
		return ports.Transcript{Text: "hello"}, nil
	})
	rec := &recordingVoiceUsage{}
	env.start(WithUsageRecorder(rec))
	env.enableMic()
	env.feedSegment(8)
	<-started

	otherID := env.dialogue.createConversation("Other")
	require.NoError(t, env.svc.EnableMic(context.Background(), otherID))
	close(release)

	env.waitFor("stt usage entry", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)) >= 1
	})
	entry := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)[0]
	require.Equal(t, env.convID, entry.ConversationID)
	require.NotEqual(t, otherID, entry.ConversationID)
}

func TestTTSOneShotUsage(t *testing.T) {
	env := newTestEnv(t)
	env.dialogue.addReply("Hello.")
	env.ttsFactory.setSynthFn(func(context.Context, ports.SynthesizeRequest) (ports.AudioClip, error) {
		return ports.AudioClip{
			Samples:    make([]float32, 24000),
			SampleRate: 24000,
			Channels:   1,
		}, nil
	})
	rec := &recordingVoiceUsage{}
	env.start(WithUsageRecorder(rec))
	env.enableMic()
	env.feedSegment(8)
	env.waitReplyState(1, 0, 0)
	env.waitListeningClean(1)
	env.waitFor("tts usage entry", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)) >= 1
	})

	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)
	require.Len(t, entries, 1)
	entry := entries[0]
	messages := env.messages(env.convID)
	require.Len(t, messages, 2)
	require.Equal(t, messages[1].ID, entry.MessageID)
	require.Equal(t, env.convID, entry.ConversationID)
	require.NotEmpty(t, entry.SessionID)
	require.Equal(t, engines.ProfileID("tts-profile"), entry.ProfileID)
	require.Equal(t, ports.UsageOutcomeOK, entry.Outcome)
	require.True(t, entry.TTFTKnown)
	require.Equal(t, entry.Duration, entry.TTFT)
	require.GreaterOrEqual(t, entry.Duration, time.Duration(0))
	require.Equal(t, time.Second, entry.AudioOut)
	requests := env.ttsFactory.requestsSnapshot()
	require.Len(t, requests, 1)
	require.Equal(t, utf8.RuneCountInString(requests[0].Text), entry.CharsIn)
	require.Positive(t, entry.CharsIn)
}

func TestTTSOneShotFailureUsage(t *testing.T) {
	env := newTestEnv(t)
	env.dialogue.addReply("Hello.")
	env.ttsFactory.setSynthFn(func(context.Context, ports.SynthesizeRequest) (ports.AudioClip, error) {
		return ports.AudioClip{}, errors.New("tts failed")
	})
	rec := &recordingVoiceUsage{}
	env.start(WithUsageRecorder(rec))
	env.enableMic()
	env.feedSegment(8)
	env.waitFor("tts usage entry", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)) >= 1
	})
	entry := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)[0]
	require.Equal(t, ports.UsageOutcomeFailed, entry.Outcome)
	require.False(t, entry.TTFTKnown)
	require.Zero(t, entry.AudioOut)
	require.Positive(t, entry.CharsIn)
	require.GreaterOrEqual(t, entry.Duration, time.Duration(0))
}

func TestTTSStreamingUsage(t *testing.T) {
	tests := []struct {
		name        string
		recvErr     error
		wantOutcome ports.UsageOutcome
		wantAudio   time.Duration
	}{
		{name: "success", wantOutcome: ports.UsageOutcomeOK, wantAudio: 300 * time.Millisecond},
		{
			name:        "cancelled stream",
			recvErr:     context.Canceled,
			wantOutcome: ports.UsageOutcomeCancelled,
			wantAudio:   100 * time.Millisecond,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.dialogue.addReply("Hello.")
			env.ttsFactory.enableStreaming(func(ctx context.Context, _ ports.SynthesizeRequest) (ports.AudioClipStream, error) {
				stream := &fakeClipStream{chunks: []ports.AudioChunk{
					{Samples: make([]float32, 2400), SampleRate: 24000},
				}}
				if tc.recvErr != nil {
					stream.chunks = append(stream.chunks, ports.AudioChunk{})
					stream.recvFn = func() (ports.AudioChunk, error) {
						if ctx.Err() != nil {
							return ports.AudioChunk{}, ctx.Err()
						}
						return ports.AudioChunk{}, tc.recvErr
					}
					// Ensure the Recv closure is reached only after the first chunk.
					stream.chunks = stream.chunks[:1]
				} else {
					stream.chunks = append(stream.chunks,
						ports.AudioChunk{Samples: make([]float32, 4800), SampleRate: 24000},
					)
				}
				return stream, nil
			})
			rec := &recordingVoiceUsage{}
			env.start(WithUsageRecorder(rec))
			env.enableMic()
			env.feedSegment(8)
			env.waitFor("tts usage entry", func() bool {
				return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)) >= 1
			})
			entry := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)[0]
			messages := env.messages(env.convID)
			require.Len(t, messages, 2)
			require.Equal(t, messages[1].ID, entry.MessageID)
			require.Equal(t, env.convID, entry.ConversationID)
			require.Equal(t, engines.ProfileID("tts-profile"), entry.ProfileID)
			require.Equal(t, tc.wantOutcome, entry.Outcome)
			require.True(t, entry.TTFTKnown)
			require.Zero(t, entry.Duration, "streaming synthesis duration is not stored")
			require.Equal(t, tc.wantAudio, entry.AudioOut)
			require.Positive(t, entry.CharsIn)
		})
	}
}

func TestNewTTSUsageEntry(t *testing.T) {
	tests := []struct {
		name           string
		conversationID string
		messageID      string
		sessionID      string
		profileID      engines.ProfileID
		expected       ports.SpeechUsageEntry
	}{
		{
			name:           "attributed base record",
			conversationID: "conv_1",
			messageID:      "msg_1",
			sessionID:      "sess_1",
			profileID:      "tts-profile",
			expected: ports.SpeechUsageEntry{
				Kind:           ports.UsageKindTTS,
				ConversationID: "conv_1",
				MessageID:      "msg_1",
				SessionID:      "sess_1",
				ProfileID:      "tts-profile",
			},
		},
		{
			name: "unattributed record without profile",
			expected: ports.SpeechUsageEntry{
				Kind: ports.UsageKindTTS,
			},
		},
		{
			name:           "attributed profile with empty message id",
			conversationID: "conv_1",
			sessionID:      "sess_1",
			profileID:      "tts-profile",
			expected: ports.SpeechUsageEntry{
				Kind:           ports.UsageKindTTS,
				ConversationID: "conv_1",
				SessionID:      "sess_1",
				ProfileID:      "tts-profile",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			entry := newTTSUsageEntry(
				tc.conversationID,
				tc.messageID,
				tc.sessionID,
				tc.profileID,
			)
			require.Equal(t, tc.expected, entry)
		})
	}
}

func TestArbiterDecisionUsage(t *testing.T) {
	usage := &ports.DecisionTokenUsage{
		PromptTokens: 90, CompletionTokens: 3, TotalTokens: 93, CachedPromptTokens: 20,
	}
	tests := []struct {
		name        string
		decideErr   error
		usage       *ports.DecisionTokenUsage
		wantOutcome ports.UsageOutcome
		wantKnown   bool
	}{
		{name: "ok with usage", usage: usage, wantOutcome: ports.UsageOutcomeOK, wantKnown: true},
		{name: "ok without usage", usage: nil, wantOutcome: ports.UsageOutcomeOK, wantKnown: false},
		{name: "failed", decideErr: errors.New("arbiter down"), wantOutcome: ports.UsageOutcomeFailed, wantKnown: false},
		{
			name:        "failed with reported usage",
			decideErr:   errors.New("low confidence"),
			usage:       usage,
			wantOutcome: ports.UsageOutcomeFailed,
			wantKnown:   true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setBargeIn(true)
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
			env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				if tc.decideErr != nil {
					return testArbiterResult{Usage: tc.usage}, tc.decideErr
				}
				return testArbiterResult{Decision: ports.ArbiterYield, Usage: tc.usage}, nil
			})
			release := make(chan struct{})
			defer close(release)
			env.dialogue.addBlockingReply(release, "Long answer.")
			env.dialogue.addReply("After.")
			rec := &recordingVoiceUsage{}
			env.start(WithUsageRecorder(rec), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
			env.enableMic()
			mark := env.stateMark()
			env.feedSegment(8)
			env.waitStateAfter(mark, domain.VoiceSpeaking, "")
			env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
			env.feedSegment(8)
			env.waitInterruptions(1)
			env.waitFor("decision usage", func() bool { return len(rec.decisionSnapshot()) >= 1 })

			entry := rec.decisionSnapshot()[0]
			require.Equal(t, ports.UsageKindDecision, entry.Kind)
			require.Equal(t, env.convID, entry.ConversationID)
			require.NotEmpty(t, entry.SessionID)
			require.Equal(t, engines.ProfileID("decision-1"), entry.ProfileID)
			require.Equal(t, tc.wantOutcome, entry.Outcome)
			require.Equal(t, tc.wantKnown, entry.TokensKnown)
			if tc.wantKnown {
				require.Equal(t, *tc.usage, entry.Tokens)
			}
			require.GreaterOrEqual(t, entry.Duration, time.Duration(0))
		})
	}
}

func ptrFloat(v float64) *float64 { return &v }

func TestInterruptionResultDrivesExecutionAndUsage(t *testing.T) {
	t.Run("custom result drives both", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		env.prefs.setArbiterConfig(testArbiterConfig{
			DecisionProfileID: "decision-1",
			RetortPrompt:      "  snapshot prompt  ",
		})
		env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
		usage := &ports.DecisionTokenUsage{PromptTokens: 12, CompletionTokens: 3, TotalTokens: 15}
		answer := &testDecisionAnswer{
			QuestionKey: "interruption_decision",
			Choice:      "retort",
			Threshold:   ptrFloat(0.5),
		}
		env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
			return testArbiterResult{
				Decision:  ports.ArbiterRetort,
				Directive: "policy directive",
				Usage:     usage,
				Answer:    answer,
			}, nil
		})
		release := make(chan struct{})
		defer close(release)
		env.dialogue.addBlockingReply(release, "Long answer.")
		env.dialogue.addReply("Okay.")
		rec := &recordingVoiceUsage{}
		env.start(
			WithUsageRecorder(rec),
			WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		)
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceSpeaking, "")
		env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

		env.feedSegment(8)
		env.waitInterruptions(1)
		env.waitFor("decision usage", func() bool { return len(rec.decisionSnapshot()) >= 1 })
		env.waitTurnDone(mark, 4, 2)

		configs := env.arbiter.configSnapshot()
		require.Len(t, configs, 1)
		require.Equal(t, "  snapshot prompt  ", configs[0].RetortPrompt)
		inputs := env.arbiter.inputSnapshot()
		require.Len(t, inputs, 1)
		require.Equal(t, "wait", inputs[0].UserPhrase)

		entry := rec.decisionSnapshot()[0]
		require.Equal(t, ports.UsageOutcomeOK, entry.Outcome)
		require.True(t, entry.TokensKnown)
		require.Equal(t, *usage, entry.Tokens)
		require.NotNil(t, entry.Detail)
		require.Equal(t, "retort", entry.Detail.Effective)
		require.Empty(t, entry.Detail.Fallback)
		require.NotNil(t, entry.Detail.Threshold)
		require.Equal(t, 0.5, *entry.Detail.Threshold)

		reqs := env.dialogue.requestSnapshot()
		require.Len(t, reqs, 2)
		require.Equal(t, "policy directive", reqs[1].Directive)
	})

	t.Run("failed result drives usage and execution", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
		answer := &testDecisionAnswer{QuestionKey: "interruption_decision", Choice: "continue"}
		env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
			return testArbiterResult{
				Decision: ports.ArbiterYield,
				Fallback: "low_confidence",
				Failed:   true,
				Answer:   answer,
			}, nil
		})
		release := make(chan struct{})
		defer close(release)
		env.dialogue.addBlockingReply(release, "Long answer.")
		env.dialogue.addReply("After.")
		rec := &recordingVoiceUsage{}
		env.start(
			WithUsageRecorder(rec),
			WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		)
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceSpeaking, "")
		env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

		env.feedSegment(8)
		env.waitInterruptions(1)
		env.waitFor("decision usage", func() bool { return len(rec.decisionSnapshot()) >= 1 })
		env.waitTurnDone(mark, 4, 2)

		entry := rec.decisionSnapshot()[0]
		require.Equal(t, ports.UsageOutcomeFailed, entry.Outcome)
		require.NotNil(t, entry.Detail)
		require.Equal(t, "yield", entry.Detail.Effective)
		require.Equal(t, "low_confidence", entry.Detail.Fallback)

		reqs := env.dialogue.requestSnapshot()
		require.Len(t, reqs, 2)
		require.Empty(t, reqs[1].Directive)
	})
}

func ptrBool(v bool) *bool { return &v }

func TestInterruptionResultWithoutAttemptRecordsNoUsage(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterYield, Attempted: ptrBool(false)}, nil
	})
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("After.")
	rec := &recordingVoiceUsage{}
	env.start(
		WithUsageRecorder(rec),
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
	)
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	require.Equal(t, domain.InterruptionYield, interruptions[0].Decision)
	env.waitTurnDone(mark, 4, 2)
	require.Empty(t, rec.decisionSnapshot())
}

func TestInterruptionUsageRecordedBeforeStaleRejection(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	arbiterStarted := make(chan struct{})
	env.arbiter.setDecideFn(func(ctx context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
		close(arbiterStarted)
		<-ctx.Done()
		return testArbiterResult{}, ctx.Err()
	})
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("After.")
	rec := &recordingVoiceUsage{}
	env.start(
		WithUsageRecorder(rec),
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
	)
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	select {
	case <-arbiterStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("arbiter did not start")
	}
	env.disableMic()
	env.waitFor("speaking with mic off", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceSpeaking && !ev.MicEnabled
	})
	env.waitFor("decision usage recorded", func() bool { return len(rec.decisionSnapshot()) >= 1 })
	entry := rec.decisionSnapshot()[0]
	require.Equal(t, env.convID, entry.ConversationID)
	require.Equal(t, ports.UsageOutcomeFailed, entry.Outcome)
	require.NotNil(t, entry.Detail)
	require.Equal(t, "cancelled", entry.Detail.Fallback)
	require.Empty(t, env.sink.interruptionsSnapshot())
}

func TestVoiceUsageRecorderErrorDoesNotBreakPipeline(t *testing.T) {
	env := newTestEnv(t)
	env.dialogue.addReply("Hello.")
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	rec := &recordingVoiceUsage{err: errors.New("ledger down")}
	env.start(WithUsageRecorder(rec))
	env.enableMic()
	env.feedSegment(8)
	env.waitReplyState(1, 0, 0)
	env.waitListeningClean(1)
	env.waitFor("usage recorded", func() bool { return len(rec.speechSnapshot()) > 0 })
}

type blockingUsageRecorder struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once

	mu      sync.Mutex
	entries []ports.SpeechUsageEntry
}

func (r *blockingUsageRecorder) RecordSpeechUsage(ctx context.Context, entry ports.SpeechUsageEntry) error {
	r.once.Do(func() { close(r.started) })
	select {
	case <-r.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	r.mu.Lock()
	r.entries = append(r.entries, entry)
	r.mu.Unlock()
	return nil
}

func (r *blockingUsageRecorder) RecordDecisionUsage(context.Context, ports.DecisionUsageEntry) error {
	return nil
}

func TestStopFlushesPendingUsageRecords(t *testing.T) {
	env := newTestEnv(t)
	rec := &blockingUsageRecorder{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	env.start(WithUsageRecorder(rec))
	env.enableMic()
	env.feedSegment(8)

	select {
	case <-rec.started:
	case <-time.After(time.Second):
		t.Fatal("usage recorder was not called")
	}

	stopDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stopDone <- env.svc.Stop(ctx)
	}()

	select {
	case err := <-stopDone:
		t.Fatalf("Stop returned before the pending usage record was flushed: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	close(rec.release)
	select {
	case err := <-stopDone:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("Stop did not return after the recorder was released")
	}

	rec.mu.Lock()
	entries := append([]ports.SpeechUsageEntry(nil), rec.entries...)
	rec.mu.Unlock()
	require.Len(t, entries, 1)
	require.Equal(t, ports.UsageKindSTT, entries[0].Kind)
	require.Equal(t, env.convID, entries[0].ConversationID)
	require.Empty(t, entries[0].MessageID, "unsent transcript usage is unattributed")
}

func TestSTTUsageBindTurnAlignment(t *testing.T) {
	rec := &recordingVoiceUsage{}
	svc := &Service{deps: Dependencies{Usage: rec}, logger: slog.Default()}
	turn := &turnState{heldUsage: []pendingUtterance{
		{text: "first", usage: newSTTUsageHold(ports.SpeechUsageEntry{
			Kind: ports.UsageKindSTT, ProfileID: "stt-first", Outcome: ports.UsageOutcomeOK,
		})},
		{text: "second", usage: newSTTUsageHold(ports.SpeechUsageEntry{
			Kind: ports.UsageKindSTT, ProfileID: "stt-second", Outcome: ports.UsageOutcomeOK,
		})},
	}}
	// Only the first sent text has a user message id; the second must fall
	// back to unattributed instead of borrowing a wrong id.
	svc.bindTurnUsage(turn, []string{"msg_user_1"})
	svc.wg.Wait()
	require.Nil(t, turn.heldUsage)

	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	require.Len(t, entries, 2)
	byProfile := map[engines.ProfileID]ports.SpeechUsageEntry{}
	for _, entry := range entries {
		byProfile[entry.ProfileID] = entry
	}
	require.Equal(t, "msg_user_1", byProfile["stt-first"].MessageID)
	require.Empty(t, byProfile["stt-second"].MessageID)

	// A second bind or flush after release must not duplicate records.
	svc.bindTurnUsage(turn, []string{"msg_other"})
	svc.flushTurnUsage(turn)
	svc.wg.Wait()
	require.Len(t, speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT), 2)
}

func TestPendingSTTUsageQueueOverflowDropsUnattributed(t *testing.T) {
	rec := &recordingVoiceUsage{}
	svc := &Service{deps: Dependencies{Usage: rec}, logger: slog.New(slog.DiscardHandler)}
	for i := range maxPendingUtterances {
		profileID := engines.ProfileID(fmt.Sprintf("pending-%d", i))
		svc.queuePending(pendingUtterance{
			text: fmt.Sprintf("text-%d", i),
			usage: newSTTUsageHold(ports.SpeechUsageEntry{
				Kind: ports.UsageKindSTT, ProfileID: profileID, Outcome: ports.UsageOutcomeOK,
			}),
		})
	}
	require.Len(t, svc.pending, maxPendingUtterances)
	require.Empty(t, speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT))

	svc.queuePending(pendingUtterance{
		text: "overflow",
		usage: newSTTUsageHold(ports.SpeechUsageEntry{
			Kind: ports.UsageKindSTT, ProfileID: "overflow", Outcome: ports.UsageOutcomeOK,
		}),
	})
	require.Len(t, svc.pending, maxPendingUtterances)
	svc.wg.Wait()
	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	require.Len(t, entries, 1)
	require.Equal(t, engines.ProfileID("overflow"), entries[0].ProfileID)
	require.Empty(t, entries[0].MessageID)

	svc.flushPendingUsages(svc.pending)
	svc.pending = nil
	svc.wg.Wait()
	require.Len(t, speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT), maxPendingUtterances+1)
}

func TestArbiterDecisionUsageDetailAndAttribution(t *testing.T) {
	confidence := 0.82
	threshold := 0.5
	rawAnswer := `{"id":"resp_1","model":"jev-1","provider":"TypeSafe","answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.82}}}`
	answer := func() *testDecisionAnswer {
		c := confidence
		t := threshold
		return &testDecisionAnswer{
			QuestionKey:   "interruption_decision",
			Choice:        "yield",
			Confidence:    &c,
			Threshold:     &t,
			Probabilities: map[string]float64{"yield": 0.82, "continue": 0.1, "retort": 0.08},
			ResponseID:    "resp_1",
			Model:         "jev-1",
			Provider:      "TypeSafe",
			RawResponse:   json.RawMessage(rawAnswer),
		}
	}
	usage := &ports.DecisionTokenUsage{
		PromptTokens: 90, CompletionTokens: 3, TotalTokens: 93, CachedPromptTokens: 20,
	}

	tests := []struct {
		name         string
		timeout      time.Duration
		decide       func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error)
		wantOutcome  ports.UsageOutcome
		wantFallback string
		wantAnswer   bool
		wantKnown    bool
	}{
		{
			name: "applied decision with answer",
			decide: func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{Decision: ports.ArbiterYield, Usage: usage, Answer: answer()}, nil
			},
			wantOutcome:  ports.UsageOutcomeOK,
			wantFallback: "",
			wantAnswer:   true,
			wantKnown:    true,
		},
		{
			name: "low confidence keeps answer",
			decide: func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{
					Decision: ports.ArbiterYield,
					Usage:    usage,
					Answer:   answer(),
					Fallback: "low_confidence",
					Failed:   true,
				}, nil
			},
			wantOutcome:  ports.UsageOutcomeFailed,
			wantFallback: "low_confidence",
			wantAnswer:   true,
			wantKnown:    true,
		},
		{
			name: "refusal keeps answer",
			decide: func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{
					Decision: ports.ArbiterYield,
					Answer:   answer(),
					Fallback: "refused",
					Failed:   true,
				}, nil
			},
			wantOutcome:  ports.UsageOutcomeFailed,
			wantFallback: "refused",
			wantAnswer:   true,
		},
		{
			name: "invalid response keeps answer",
			decide: func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{
					Decision: ports.ArbiterYield,
					Answer:   answer(),
					Fallback: "invalid_response",
					Failed:   true,
				}, nil
			},
			wantOutcome:  ports.UsageOutcomeFailed,
			wantFallback: "invalid_response",
			wantAnswer:   true,
		},
		{
			name: "unknown choice falls back invalid response",
			decide: func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{Decision: "dance", Answer: answer()}, nil
			},
			wantOutcome:  ports.UsageOutcomeFailed,
			wantFallback: "invalid_response",
			wantAnswer:   true,
		},
		{
			name:    "timeout without answer",
			timeout: 20 * time.Millisecond,
			decide: func(ctx context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
				<-ctx.Done()
				return testArbiterResult{}, ctx.Err()
			},
			wantOutcome:  ports.UsageOutcomeFailed,
			wantFallback: "timeout",
		},
		{
			name: "provider error without answer",
			decide: func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{}, fmt.Errorf("provider: %w", ports.ErrProviderUnavailable)
			},
			wantOutcome:  ports.UsageOutcomeFailed,
			wantFallback: "provider_error",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setBargeIn(true)
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
			env.arbiter.setDecideFn(tc.decide)
			release := make(chan struct{})
			defer close(release)
			env.dialogue.addBlockingReply(release, "Long answer.")
			env.dialogue.addReply("After.")
			rec := &recordingVoiceUsage{}
			opts := []Option{
				WithUsageRecorder(rec),
				WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
			}
			if tc.timeout > 0 {
				opts = append(opts, WithArbiterTimeout(tc.timeout))
			}
			env.start(opts...)
			env.enableMic()
			mark := env.stateMark()
			env.feedSegment(8)
			env.waitStateAfter(mark, domain.VoiceSpeaking, "")
			env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
			firstReplyID := env.messages(env.convID)[1].ID

			env.feedSegment(8)
			env.waitInterruptions(1)
			env.waitFor("decision usage", func() bool { return len(rec.decisionSnapshot()) >= 1 })
			entry := rec.decisionSnapshot()[0]
			require.Equal(t, ports.UsageKindDecision, entry.Kind)
			require.Equal(t, env.convID, entry.ConversationID)
			require.Equal(t, firstReplyID, entry.MessageID)
			require.Equal(t, engines.ProfileID("decision-1"), entry.ProfileID)
			require.Equal(t, tc.wantOutcome, entry.Outcome)
			require.Equal(t, tc.wantKnown, entry.TokensKnown)
			require.GreaterOrEqual(t, entry.Duration, time.Duration(0))
			require.NotNil(t, entry.Detail)
			require.Equal(t, "yield", entry.Detail.Effective)
			require.Equal(t, tc.wantFallback, entry.Detail.Fallback)
			if tc.wantAnswer {
				require.Equal(t, "interruption_decision", entry.Detail.QuestionKey)
				require.Equal(t, "yield", entry.Detail.ModelChoice)
				require.NotNil(t, entry.Detail.Confidence)
				require.Equal(t, 0.82, *entry.Detail.Confidence)
				require.NotNil(t, entry.Detail.Threshold)
				require.Equal(t, 0.5, *entry.Detail.Threshold)
				require.Equal(t, map[string]float64{"yield": 0.82, "continue": 0.1, "retort": 0.08}, entry.Detail.Probabilities)
				require.Empty(t, entry.Detail.Refusal)
				require.Equal(t, "resp_1", entry.Detail.ResponseID)
				require.Equal(t, "jev-1", entry.Detail.Model)
				require.Equal(t, "TypeSafe", entry.Detail.Provider)
				require.JSONEq(t, rawAnswer, string(entry.Detail.Response))
			} else {
				require.Empty(t, entry.Detail.QuestionKey)
				require.Empty(t, entry.Detail.ModelChoice)
				require.Nil(t, entry.Detail.Confidence)
				require.Nil(t, entry.Detail.Threshold)
				require.Nil(t, entry.Detail.Probabilities)
				require.Empty(t, entry.Detail.ResponseID)
				require.Empty(t, entry.Detail.Model)
				require.Empty(t, entry.Detail.Provider)
				require.Nil(t, entry.Detail.Response)
			}
		})
	}
}

func TestPendingSTTUsageFlushedUnattributedOnDisableMicAndStop(t *testing.T) {
	tests := []struct {
		name string
		stop func(t *testing.T, env *testEnv, release chan struct{})
	}{
		{
			name: "disable mic",
			stop: func(t *testing.T, env *testEnv, release chan struct{}) {
				t.Helper()
				require.NoError(t, env.svc.DisableMic(context.Background()))
				close(release)
				require.NoError(t, env.svc.Stop(context.Background()))
			},
		},
		{
			name: "service stop",
			stop: func(t *testing.T, env *testEnv, release chan struct{}) {
				t.Helper()
				require.NoError(t, env.svc.Stop(context.Background()))
				close(release)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setBargeIn(true)
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
			env.arbiter.setDecideFn(sequenceDecisions("continue"))
			release := make(chan struct{})
			env.dialogue.addBlockingReply(release, "Long answer.")
			env.dialogue.addReply("After.")
			rec := &recordingVoiceUsage{}
			env.start(
				WithUsageRecorder(rec),
				WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
			)
			env.enableMic()
			mark := env.stateMark()
			env.feedSegment(8)
			env.waitStateAfter(mark, domain.VoiceSpeaking, "")
			env.waitFor("first chat stream", func() bool {
				return len(env.dialogue.requestSnapshot()) == 1
			})
			userID := env.messages(env.convID)[0].ID
			env.waitFor("hello stt attributed", func() bool {
				entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
				return len(entries) == 1 && entries[0].MessageID == userID
			})

			env.feedSegment(8)
			env.waitInterruptions(1)
			env.waitFor("pending phrase", func() bool { return len(env.pendingTexts()) == 1 })
			require.Len(
				t,
				speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT),
				1,
				"queued phrase usage stays held while pending",
			)

			tc.stop(t, env, release)
			entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
			require.Len(t, entries, 2)
			unattributed := 0
			for _, entry := range entries {
				if entry.MessageID == "" {
					unattributed++
					require.Equal(t, ports.UsageOutcomeOK, entry.Outcome)
					continue
				}
				require.Equal(t, userID, entry.MessageID)
			}
			require.Equal(t, 1, unattributed)
		})
	}
}

func TestSTTUsageFlushedUnattributedOnSendError(t *testing.T) {
	env := newTestEnv(t)
	env.dialogue.sendErr = errors.New("send failed")
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	rec := &recordingVoiceUsage{}
	env.start(WithUsageRecorder(rec))
	env.enableMic()
	env.feedSegment(8)
	env.waitFor("stt usage recorded", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)) == 1
	})
	entry := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)[0]
	require.Empty(t, entry.MessageID)
	require.Equal(t, ports.UsageOutcomeOK, entry.Outcome)

	require.NoError(t, env.svc.Stop(context.Background()))
	require.Len(t, speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT), 1)
}

func TestSTTUsageFlushedUnattributedWhenTurnCanceledBeforeStarted(t *testing.T) {
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	env.dialogue.addScript(func(ctx context.Context, _ *fakeDialogue, run *replyRun) {
		<-ctx.Done()
		run.cancelled()
	})
	rec := &recordingVoiceUsage{}
	env.start(WithUsageRecorder(rec))
	env.enableMic()
	env.feedSegment(8)
	env.waitFor("send requested", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	env.waitFor("turn pending without started event", func() bool {
		var pending bool
		ok := env.svc.postWait(context.Background(), func() {
			pending = env.svc.turn != nil && env.svc.turn.messageID == ""
		})
		return ok && pending
	})
	require.Empty(t, speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT))

	require.NoError(t, env.svc.Stop(context.Background()))
	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	require.Len(t, entries, 1)
	require.Empty(t, entries[0].MessageID)
	require.Equal(t, ports.UsageOutcomeOK, entries[0].Outcome)
}

func TestDeferredSendAbortedOnStopRecordsPendingSTTOnce(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterYield}, nil
	})
	release := make(chan struct{})
	env.dialogue.addScript(func(_ context.Context, _ *fakeDialogue, run *replyRun) {
		run.start()
		run.delta("Long answer.")
		<-release
		run.cancelled()
	})
	env.dialogue.addReply("After.")
	rec := &recordingVoiceUsage{}
	env.start(
		WithUsageRecorder(rec),
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
	)
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	userID := env.messages(env.convID)[0].ID
	env.waitFor("hello stt attributed", func() bool {
		entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
		return len(entries) == 1 && entries[0].MessageID == userID
	})

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitFor("deferred send queued", func() bool {
		var pending int
		ok := env.svc.postWait(context.Background(), func() {
			pending = len(env.svc.pendingSends)
		})
		return ok && pending == 1
	})
	require.Len(
		t,
		speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT),
		1,
		"yielded transcript usage stays held until its send",
	)

	stopDone := make(chan error, 1)
	go func() { stopDone <- env.svc.Stop(context.Background()) }()
	env.waitFor("deferred send recorded unattributed on stop", func() bool {
		entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
		if len(entries) != 2 {
			return false
		}
		for _, entry := range entries {
			if entry.MessageID == "" {
				return true
			}
		}
		return false
	})
	select {
	case err := <-stopDone:
		t.Fatalf("Stop returned before the blocking reply stream was released: %v", err)
	default:
	}

	close(release)
	select {
	case err := <-stopDone:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("Stop did not return after the stale stream was released")
	}

	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	require.Len(t, entries, 2)
	attributed := 0
	unattributed := 0
	for _, entry := range entries {
		if entry.MessageID == "" {
			unattributed++
			require.Equal(t, ports.UsageOutcomeOK, entry.Outcome)
			continue
		}
		attributed++
		require.Equal(t, userID, entry.MessageID)
	}
	require.Equal(t, 1, attributed)
	require.Equal(t, 1, unattributed)
}

func TestBargeInContinueBatchAttributesPendingSTTUsage(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "first", "second").fn)
	env.arbiter.setDecideFn(sequenceDecisions(
		"continue",
		"continue",
	))
	release := make(chan struct{})
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("Batch answer.")
	rec := &recordingVoiceUsage{}
	env.start(
		WithUsageRecorder(rec),
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
	)
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitFor("first pending phrase", func() bool { return len(env.pendingTexts()) == 1 })
	env.feedSegment(8)
	env.waitInterruptions(2)
	env.waitFor("two pending phrases", func() bool { return len(env.pendingTexts()) == 2 })
	close(release)
	env.waitTurnDone(mark, 5, 2)

	env.waitFor("all stt usage recorded", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)) == 3
	})
	messages := env.messages(env.convID)
	require.Len(t, messages, 5)
	userIDs := map[string]bool{
		messages[0].ID: true,
		messages[2].ID: true,
		messages[3].ID: true,
	}
	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	require.Len(t, entries, 3)
	seen := map[string]int{}
	for _, entry := range entries {
		require.Contains(t, userIDs, entry.MessageID)
		seen[entry.MessageID]++
	}
	require.Len(t, seen, 3)
	for id, count := range seen {
		require.Equal(t, 1, count, "user message %s attributed once", id)
	}

	replyIDs := map[string]bool{
		messages[1].ID: true,
		messages[4].ID: true,
	}
	env.waitFor("tts usage recorded", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)) >= 2
	})
	for _, entry := range speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS) {
		require.Contains(t, replyIDs, entry.MessageID)
	}
}
