//go:build integration

package bootstrap

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	arbiterdecision "github.com/lynvael/Lily/adapters/arbiter/decision"
	"github.com/lynvael/Lily/internal/engines"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

func TestArbiterIntegration(t *testing.T) {
	cfg := loadIntegrationConfig(t)
	decisionProfile := cfg.requireProfile(t, engines.EngineDecision)
	registries := newIntegrationRegistries(t)
	deps := integrationBuildDeps(t, cfg)
	settingsSvc := newIntegrationSettings(t, cfg, registries, integrationSelection{
		Arbiter: decisionProfile.ID,
	})
	db := openIntegrationDB(t)
	conversationID := string(seedIntegrationConversation(t, db, "Integration arbiter"))
	usage := newIntegrationUsage(t, cfg, db, settingsSvc)
	logger := integrationLogger(t, cfg)

	decisionFactory := &registryFactory[voiceports.DecisionModel]{
		registry: registries.decision,
		lookup:   settingsSvc,
		kind:     engines.EngineDecision,
		deps:     deps,
	}
	arbiter, err := arbiterdecision.New(
		decisionFactory,
		arbiterdecision.WithLogger(logger),
		arbiterdecision.WithDecisionTimeout(60*time.Second),
	)
	require.NoError(t, err)

	const bargePhrase = "stop"
	dialogue := newIntgDialogue(conversationID, "Sure thing. This is a long answer that keeps speaking.")
	sttFactory := newIntgSTTFactory("hello", bargePhrase)
	ttsFactory := &intgTTSFactory{}
	vadFactory := newIntgVADFactory(0.02)
	input := newIntgAudioInput(16000, 1)
	output := newIntgAudioOutput(voiceports.PlaybackInfo{SampleRate: 48000, Channels: 2}, true)
	sink := &intgSink{}
	preferences := &intgPreferences{
		sttProfile: "stt-fake",
		ttsProfile: "tts-fake",
		bargeIn:    true,
		arbiterConfig: voiceports.ArbiterConfig{
			DecisionProfileID:    decisionProfile.ID,
			DecisionInstructions: "",
			MainSystemPrompt:     "You are Lily.",
			RetortPrompt:         voiceports.RetortPrompt,
		},
		phraseLimit: 120,
	}

	svc, err := voiceapp.NewService(context.Background(), voiceapp.Dependencies{
		Conversations: dialogue,
		Profiles:      preferences,
		Preferences:   preferences,
		Transcribers:  sttFactory,
		Synthesizers:  ttsFactory,
		VAD:           vadFactory,
		AudioInput:    input,
		AudioOutput:   output,
		Usage:         usage.recorder,
	},
		voiceapp.WithLogger(logger),
		voiceapp.WithEventSink(sink),
		voiceapp.WithArbiter(arbiter),
		voiceapp.WithArbiterTimeout(60*time.Second),
		voiceapp.WithCaptureBufferCapacity(1024),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), integrationCleanupWindow)
		defer cancel()
		if err := svc.Stop(ctx); err != nil {
			t.Errorf("integration: stop voice service: %v", err)
		}
	})

	ctx := context.Background()
	require.NoError(t, svc.EnableMic(ctx, conversationID))
	require.Eventually(t, func() bool {
		return svc.GetVoiceStatus().State == domain.VoiceListening
	}, 5*time.Second, 10*time.Millisecond, "voice listening after enable")
	stream := input.current()
	require.NotNil(t, stream)

	require.True(t, pushIntegrationAudioFrames(ctx, stream, integrationSpeechSamples(16), 16000),
		"feed initial speech frames")
	require.True(t, pushIntegrationSilenceFrames(ctx, stream, 8), "feed initial silence frames")
	require.Eventually(t, func() bool {
		requests, streams := output.requestSnapshot()
		return svc.GetVoiceStatus().State == domain.VoiceSpeaking &&
			len(dialogue.requestSnapshot()) == 1 &&
			len(requests) >= 1 &&
			len(streams) >= 1
	}, 10*time.Second, 10*time.Millisecond, "initial reply speaking with open playback")

	initialRequests := dialogue.requestSnapshot()
	require.Len(t, initialRequests, 1)
	require.Equal(t, []string{"hello"}, initialRequests[0].Texts)
	require.Empty(t, initialRequests[0].Directive)
	replyMessageID := dialogue.messageIDSnapshot()[0]

	require.True(t, pushIntegrationAudioFrames(ctx, stream, integrationSpeechSamples(16), 16000),
		"feed barge-in speech frames")
	require.True(t, pushIntegrationSilenceFrames(ctx, stream, 8), "feed barge-in silence frames")
	var interruption voiceapp.VoiceInterruptionEvent
	require.Eventually(t, func() bool {
		events := sink.interruptions()
		if len(events) == 0 {
			return false
		}
		interruption = events[0]
		return true
	}, 70*time.Second, 20*time.Millisecond, "barge-in interruption event")

	require.Equal(t, bargePhrase, interruption.Transcript)
	decision := interruption.Decision
	require.NoError(t, decision.Validate(), "effective interruption decision")

	require.Eventually(t, func() bool {
		_, ok := sink.firstStateAfterInterruption()
		return ok
	}, 5*time.Second, 5*time.Millisecond, "state event after interruption decision")
	stateAfter, ok := sink.firstStateAfterInterruption()
	require.True(t, ok)
	require.Empty(t, stateAfter.Error)

	records := waitForIntegrationUsage(t, usage.repo, conversationID, 5*time.Second,
		func(records []usagedomain.Record) bool {
			for _, record := range records {
				if record.Kind == usagedomain.KindDecision && record.MessageID == replyMessageID {
					return true
				}
			}
			return false
		})
	var decisionRecord *usagedomain.Record
	for i := range records {
		if records[i].Kind == usagedomain.KindDecision && records[i].MessageID == replyMessageID {
			decisionRecord = &records[i]
			break
		}
	}
	require.NotNil(t, decisionRecord, "decision usage record for the interrupted reply")
	require.Equal(t, conversationID, decisionRecord.ConversationID)
	require.Equal(t, string(decisionProfile.ID), decisionRecord.ProfileID)
	if decisionRecord.TokensKnown {
		require.Positive(t, decisionRecord.Tokens.TotalTokens, "reported decision token usage must be positive")
	}
	require.NotNil(t, decisionRecord.Detail, "decision detail snapshot")
	detail := decisionRecord.Detail
	switch detail.Fallback {
	case "":
		require.Equal(t, usagedomain.OutcomeOK, decisionRecord.Outcome)
	case "low_confidence", "refused":
		require.Equal(t, usagedomain.OutcomeFailed, decisionRecord.Outcome)
		require.Equal(t, string(domain.InterruptionYield), detail.Effective, "fallback must yield")
	default:
		t.Fatalf(
			"configured decision provider call failed: outcome=%q fallback=%q effective=%q",
			decisionRecord.Outcome,
			detail.Fallback,
			detail.Effective,
		)
	}
	require.Equal(t, string(decision), detail.Effective)
	if detail.Fallback == "" && detail.ModelChoice != "" {
		require.Equal(t, detail.ModelChoice, detail.Effective)
	}
	if len(detail.Response) > 0 {
		require.True(t, json.Valid(detail.Response), "decision detail response must be valid JSON")
	}

	switch decision {
	case domain.InterruptionYield:
		require.Equal(t, domain.VoiceThinking, stateAfter.State)
		requests := waitForIntegrationDialogueRequests(t, dialogue, 2, 10*time.Second)
		require.Equal(t, []string{bargePhrase}, requests[1].Texts)
		require.Empty(t, requests[1].Directive)
		require.Eventually(t, func() bool {
			return output.streamClosed(0)
		}, 5*time.Second, 5*time.Millisecond, "interrupted playback cancelled")
	case domain.InterruptionRetort:
		require.Equal(t, domain.VoiceThinking, stateAfter.State)
		requests := waitForIntegrationDialogueRequests(t, dialogue, 2, 10*time.Second)
		require.Equal(t, []string{bargePhrase}, requests[1].Texts)
		require.Equal(t, voiceports.RetortPrompt, requests[1].Directive)
		require.Eventually(t, func() bool {
			return output.streamClosed(0)
		}, 5*time.Second, 5*time.Millisecond, "interrupted playback cancelled")
	case domain.InterruptionContinue:
		require.Equal(t, domain.VoiceSpeaking, stateAfter.State)
		require.Equal(t, domain.VoiceSpeaking, svc.GetVoiceStatus().State)
		require.Never(t, func() bool {
			return len(dialogue.requestSnapshot()) != 1
		}, 150*time.Millisecond, 10*time.Millisecond, "pending phrase waits for the reply to finish")
		output.releaseDrains()
		requests := waitForIntegrationDialogueRequests(t, dialogue, 2, 10*time.Second)
		require.Equal(t, []string{bargePhrase}, requests[1].Texts)
		require.Empty(t, requests[1].Directive)
	default:
		t.Fatalf("unexpected interruption decision %q", decision)
	}
}

func waitForIntegrationDialogueRequests(
	t *testing.T,
	dialogue *intgDialogue,
	count int,
	timeout time.Duration,
) []intgDialogueRequest {
	t.Helper()
	require.Eventually(t, func() bool {
		return len(dialogue.requestSnapshot()) >= count
	}, timeout, 10*time.Millisecond, "dialogue request %d", count)
	return dialogue.requestSnapshot()
}
