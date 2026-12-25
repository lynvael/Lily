package app

import (
	"context"
	"errors"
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
		name        string
		script      any
		wantOutcome ports.UsageOutcome
	}{
		{name: "success", script: "hello", wantOutcome: ports.UsageOutcomeOK},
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
	require.Greater(t, entry.CharsIn, 0)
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
	require.Greater(t, entry.CharsIn, 0)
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
			require.Equal(t, env.convID, entry.ConversationID)
			require.Equal(t, engines.ProfileID("tts-profile"), entry.ProfileID)
			require.Equal(t, tc.wantOutcome, entry.Outcome)
			require.True(t, entry.TTFTKnown)
			require.Zero(t, entry.Duration, "streaming synthesis duration is not stored")
			require.Equal(t, tc.wantAudio, entry.AudioOut)
			require.Greater(t, entry.CharsIn, 0)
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
			env.arbiter.setDecideFn(func(context.Context, ports.ArbiterConfig, ports.ArbiterInput) (ports.ArbiterResult, error) {
				if tc.decideErr != nil {
					return ports.ArbiterResult{Usage: tc.usage}, tc.decideErr
				}
				return ports.ArbiterResult{Decision: ports.ArbiterYield, Usage: tc.usage}, nil
			})
			release := make(chan struct{})
			defer close(release)
			env.dialogue.addBlockingReply(release, "Long answer.")
			env.dialogue.addReply("After.")
			rec := &recordingVoiceUsage{}
			env.start(WithArbiter(env.arbiter), WithUsageRecorder(rec), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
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
}
