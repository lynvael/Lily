package bootstrap

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sqliteadapter "github.com/lynvael/Lily/adapters/persistence/sqlite"
	"github.com/lynvael/Lily/internal/audio"
	dialogueadapter "github.com/lynvael/Lily/internal/bootstrap/internal/dialogue"
	toolsexecutor "github.com/lynvael/Lily/internal/bootstrap/internal/toolsexecutor"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type silenceScriptedInterruption struct {
	mu        sync.Mutex
	decisions []voiceports.ArbiterDecision
}

func (i *silenceScriptedInterruption) Prepare(
	context.Context,
) (voiceports.InterruptionPreparation, error) {
	return silenceConfiguredPreparation{}, nil
}

func (i *silenceScriptedInterruption) Resolve(
	_ context.Context,
	_ voiceports.InterruptionPreparation,
	_ voiceports.InterruptionInput,
) voiceports.InterruptionResult {
	i.mu.Lock()
	decision := voiceports.ArbiterYield
	if len(i.decisions) > 0 {
		decision = i.decisions[0]
		i.decisions = i.decisions[1:]
	}
	i.mu.Unlock()
	return voiceports.InterruptionResult{
		Decision:  decision,
		Attempted: true,
		Detail: &voiceports.DecisionDetail{
			Effective: string(decision),
		},
	}
}

type silenceConfiguredPreparation struct{}

func (silenceConfiguredPreparation) Configured() bool { return true }

func silencePushSpeech(t *testing.T, input *sqliteE2EInput) {
	t.Helper()
	capture := input.current()
	require.NotNil(t, capture)
	for range 10 {
		samples := make([]float32, audio.FrameSize)
		for j := range samples {
			samples[j] = 0.3
		}
		require.True(t, capture.push(context.Background(), voiceports.AudioFrame{
			Samples: samples, SampleRate: 16000, Channels: 1,
		}))
	}
	for range 8 {
		require.True(t, capture.push(context.Background(), voiceports.AudioFrame{
			Samples: make([]float32, audio.FrameSize), SampleRate: 16000, Channels: 1,
		}))
	}
}

func silenceEventCount(emitter *speechFlowEmitter, name string, decision string) int {
	count := 0
	for _, ev := range emitter.snapshot() {
		if ev.name != name {
			continue
		}
		payload, ok := ev.data.(ui.VoiceInterruptionPayload)
		if ok && payload.Decision == decision {
			count++
		}
	}
	return count
}

func TestVoiceSilenceSavesBatchThroughCoordinatorSQLite(t *testing.T) {
	ctx := context.Background()
	db := openTempDialogueDB(t)
	repo := sqliteadapter.NewDialogueRepository(db)
	model := &sqliteTestModel{script: []func(context.Context) (convports.ChatStream, error){
		func(ctx context.Context) (convports.ChatStream, error) {
			return &sqliteCancelStream{
				ctx:    ctx,
				chunks: []convports.ChatChunk{{TextDelta: "Long answer."}},
			}, nil
		},
	}}
	convSvc := conversationapp.NewService(
		repo,
		sqliteTestFactory{model: model},
		sqliteE2EProfiles{},
		toolsexecutor.NewExecutor(nil),
		conversationapp.WithLogger(discardLogger()),
	)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, convSvc.Shutdown(stopCtx))
	})
	settingsSvc := newTestSettingsService(t, &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())})
	require.NoError(t, settingsSvc.Load(ctx))
	lilySvc := newLilyTestService(t, convSvc, settingsSvc, newTestDecisionFactory())
	emitter := &speechFlowEmitter{}
	coord := newTurnCoordinator(convSvc, lilySvc, ui.NewReplyEventSink(emitter, nil), discardLogger())

	output := &sqliteBlockingOutput{}
	tts := &sqliteE2ETTSFactory{}
	input := newSQLiteE2EInput()
	interruptions := &silenceScriptedInterruption{
		decisions: []voiceports.ArbiterDecision{
			voiceports.ArbiterContinue,
			voiceports.ArbiterSilence,
		},
	}
	voiceSvc, err := voiceapp.NewService(ctx, voiceapp.Dependencies{
		Conversations: dialogueadapter.New(coord),
		Profiles:      sqliteE2EProfiles{},
		Preferences:   &sqliteE2EPrefs{lilyVoice: true},
		Interruptions: interruptions,
		Transcribers:  newSQLiteE2ESTTFactory("hello", "first", "be quiet"),
		Synthesizers:  tts,
		VAD:           newSQLiteE2EVADFactory(0.01),
		AudioInput:    input,
		AudioOutput:   output,
	},
		voiceapp.WithLogger(discardLogger()),
		voiceapp.WithEventSink(ui.NewVoiceEventSink(emitter)),
		voiceapp.WithSentenceSplitterConfig(voiceapp.SentenceSplitterConfig{SoftLimitRunes: 5}),
		voiceapp.WithCaptureBufferCapacity(64),
	)
	require.NoError(t, err)
	coord.setVoice(voiceSvc)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, voiceSvc.Stop(stopCtx))
	})
	require.NoError(t, voiceSvc.EnableMic(ctx))
	waitSQLiteFor(t, "voice listening", func() bool {
		return voiceSvc.GetVoiceStatus().State == domain.VoiceListening
	})

	silencePushSpeech(t, input)
	waitSQLiteFor(t, "first reply playback opened", func() bool {
		streams, _ := output.snapshot()
		return len(streams) == 1
	})
	waitSQLiteFor(t, "voice speaking", func() bool {
		return voiceSvc.GetVoiceStatus().State == domain.VoiceSpeaking
	})

	silencePushSpeech(t, input)
	waitSQLiteFor(t, "continue interruption event", func() bool {
		return silenceEventCount(emitter, ui.EventVoiceInterruption, "continue") == 1
	})
	waitSQLiteFor(t, "voice speaking after continue", func() bool {
		return voiceSvc.GetVoiceStatus().State == domain.VoiceSpeaking
	})

	silencePushSpeech(t, input)
	waitSQLiteFor(t, "silence interruption event", func() bool {
		return silenceEventCount(emitter, ui.EventVoiceInterruption, "silence") == 1
	})
	waitSQLiteFor(t, "voice listening after silence", func() bool {
		if voiceSvc.GetVoiceStatus().State != domain.VoiceListening {
			return false
		}
		for _, ev := range emitter.snapshot() {
			if ev.name != ui.EventVoiceState {
				continue
			}
			payload, ok := ev.data.(ui.VoiceStatePayload)
			if ok && payload.State == string(domain.VoiceListening) {
				return payload.Error == ""
			}
		}
		return false
	})

	events := emitter.snapshot()
	require.Equal(t, 1, countEvents(emitter, ui.EventReplyStarted), "no reply may start for the silence batch")
	require.Equal(t, 0, countEvents(emitter, ui.EventReplyDone), "old reply must be cancelled, not completed")
	require.Equal(t, 1, countEvents(emitter, ui.EventReplyCancelled), "old reply is cancelled once")
	require.Equal(t, 1, silenceEventCount(emitter, ui.EventVoiceInterruption, "continue"))
	require.Equal(t, 1, silenceEventCount(emitter, ui.EventVoiceInterruption, "silence"))
	for _, ev := range events {
		if ev.name != ui.EventVoiceInterruption {
			continue
		}
		payload, ok := ev.data.(ui.VoiceInterruptionPayload)
		if ok && payload.Decision == "silence" {
			require.Equal(t, "be quiet", payload.Transcript)
		}
	}

	messages := sqliteHistoryMessages(t, &sqliteE2EEnv{convSvc: convSvc})
	require.Len(t, messages, 4)
	require.Equal(t, convdomain.RoleUser, messages[0].Role())
	require.Equal(t, "hello", messages[0].Text())
	require.Equal(t, convdomain.RoleAssistant, messages[1].Role())
	require.Equal(t, "Long answer.", messages[1].Text())
	require.Equal(t, convdomain.MessageCancelled, messages[1].Status())
	require.Equal(t, convdomain.RoleUser, messages[2].Role())
	require.Equal(t, "first", messages[2].Text())
	require.Equal(t, convdomain.RoleUser, messages[3].Role())
	require.Equal(t, "be quiet", messages[3].Text())

	model.mu.Lock()
	calls := model.calls
	model.mu.Unlock()
	require.Equal(t, 1, calls, "silence must not call the main model")
	require.Equal(t, []string{"Long answer."}, tts.texts(), "silence must not synthesize a reply")
	streams, _ := output.snapshot()
	require.Len(t, streams, 1, "silence must not open new playback")

	contextPage, err := repo.ContextGroups(ctx, convports.ContextQuery{
		PreserveThinking: true,
		Limit:            10,
	})
	require.NoError(t, err)
	var contexts []string
	for _, group := range contextPage.Groups {
		for _, message := range group.Messages {
			contexts = append(contexts, string(message.Role)+":"+message.Text)
		}
	}
	require.Contains(t, contexts, "user:first")
	require.Contains(t, contexts, "user:be quiet")
}
