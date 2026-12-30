//go:build integration && cgo

package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/vad/sileroonnx"
	audioprefs "github.com/lynvael/Lily/internal/bootstrap/internal/audioprefs"
	dialogueadapter "github.com/lynvael/Lily/internal/bootstrap/internal/dialogue"
	enginefactory "github.com/lynvael/Lily/internal/bootstrap/internal/enginefactory"
	lilyadapter "github.com/lynvael/Lily/internal/bootstrap/internal/lily"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/ui"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

const (
	integrationVoiceTurnTimeout = 120 * time.Second
	integrationORTSearchDepth   = 8
)

func TestVoicePipelineIntegration(t *testing.T) {
	cfg := loadIntegrationConfig(t)
	llmProfile := cfg.requireProfile(t, engines.EngineLLM)
	sttProfile := cfg.requireProfile(t, engines.EngineSTT)
	ttsProfile := cfg.requireProfile(t, engines.EngineTTS)
	speech := cfg.requireSpeechSamples(t, 16000)
	var svc *voiceapp.Service
	closeORT := initializeIntegrationORT(t, cfg)
	t.Cleanup(func() {
		if svc != nil {
			return
		}
		if err := closeORT(); err != nil {
			t.Errorf(
				"integration: close onnxruntime environment: %s",
				integrationSafeError(cfg, err),
			)
		}
	})

	registries := newIntegrationRegistries(t)
	deps := integrationBuildDeps(t, cfg)
	settingsSvc := newIntegrationSettings(t, cfg, registries, integrationSelection{
		LLM: llmProfile.ID,
		STT: sttProfile.ID,
		TTS: ttsProfile.ID,
	})
	db := openIntegrationDB(t)
	usage := newIntegrationUsage(t, cfg, db, settingsSvc)
	chatSvc, lilySvc, convRepo := newIntegrationConversation(t, cfg, registries, settingsSvc, deps, db, usage.adapter)

	vadFactory, err := sileroonnx.NewFactory()
	requireIntegrationNoError(t, cfg, err, "build silero vad factory")
	profiles := audioprefs.New(settingsSvc)
	sttFactory := &integrationDeadlineTranscriberFactory{
		inner: enginefactory.New[voiceports.Transcriber](
			registries.stt, settingsSvc, engines.EngineSTT, deps,
		),
		timeout: integrationProviderTimeout,
	}
	ttsFactory := &integrationDeadlineSynthesizerFactory{
		inner: enginefactory.New[voiceports.Synthesizer](
			registries.tts, settingsSvc, engines.EngineTTS, deps,
		),
		timeout: integrationProviderTimeout,
	}
	input := newIntgAudioInput(16000, 1)
	output := newIntgAudioOutput(voiceports.PlaybackInfo{SampleRate: 48000, Channels: 2}, false)
	sink := &intgSink{}
	emitter := &integrationEmitter{}
	logger := integrationLogger(t, cfg)
	coordinator := newTurnCoordinator(chatSvc, lilySvc, ui.NewReplyEventSink(emitter, nil), logger)
	dialogue := dialogueadapter.New(coordinator)

	created, err := voiceapp.NewService(context.Background(), voiceapp.Dependencies{
		Conversations: dialogue,
		Profiles:      profiles,
		Preferences:   profiles,
		Interruptions: lilyadapter.NewInterruption(lilySvc),
		Transcribers:  sttFactory,
		Synthesizers:  ttsFactory,
		VAD:           vadFactory,
		AudioInput:    input,
		AudioOutput:   output,
		Usage:         usage.adapter,
	},
		voiceapp.WithLogger(logger),
		voiceapp.WithEventSink(sink),
		voiceapp.WithCaptureBufferCapacity(4096),
	)
	if err != nil {
		t.Fatalf("build voice service: %s", integrationSafeError(cfg, err))
	}
	svc = created
	coordinator.setVoice(svc)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), integrationCleanupWindow)
		defer cancel()
		if err := svc.Stop(ctx); err != nil {
			t.Errorf(
				"integration: voice stop did not complete; leaving onnxruntime environment open: %s",
				integrationSafeError(cfg, err),
			)
			return
		}
		if err := closeORT(); err != nil {
			t.Errorf(
				"integration: close onnxruntime environment: %s",
				integrationSafeError(cfg, err),
			)
		}
	})

	turnCtx, cancelTurn := context.WithTimeout(context.Background(), integrationVoiceTurnTimeout)
	defer cancelTurn()
	if err := svc.EnableMic(turnCtx); err != nil {
		t.Fatalf("enable microphone: %s", integrationSafeError(cfg, err))
	}
	require.Eventually(t, func() bool {
		return svc.GetVoiceStatus().State == domain.VoiceListening
	}, 5*time.Second, 10*time.Millisecond, "voice listening after enable")
	stream := input.current()
	require.NotNil(t, stream)

	if !pushIntegrationAudioFrames(turnCtx, stream, speech, 16000) {
		if turnCtx.Err() != nil {
			t.Fatalf("voice turn deadline exceeded while feeding speech fixture: %v", turnCtx.Err())
		}
		t.Fatal("capture stream closed while feeding speech fixture")
	}
	if !pushIntegrationSilenceFrames(turnCtx, stream, 60) {
		if turnCtx.Err() != nil {
			t.Fatalf("voice turn deadline exceeded while feeding silence fixture: %v", turnCtx.Err())
		}
		t.Fatal("capture stream closed while feeding silence fixture")
	}

	wantStates := []domain.VoiceState{
		domain.VoiceListening,
		domain.VoiceCapturing,
		domain.VoiceTranscribing,
		domain.VoiceThinking,
		domain.VoiceSpeaking,
		domain.VoiceListening,
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		states := sink.stateSequence()
		if len(sink.stateErrors()) > 0 {
			t.Fatalf(
				"voice pipeline reported a state error (states=%v)",
				states,
			)
		}
		done, invalid := integrationValidateSingleTurnStates(states, wantStates)
		if invalid != "" {
			t.Fatalf(
				"voice pipeline state progression: %s (states=%v)",
				integrationRedactSecrets(cfg, invalid),
				states,
			)
		}
		if done {
			break
		}
		select {
		case <-turnCtx.Done():
			t.Fatalf(
				"voice pipeline turn timed out after %s: states=%v transcript_count=%d",
				integrationVoiceTurnTimeout,
				states,
				len(sink.transcripts()),
			)
		case <-ticker.C:
		}
	}

	transcripts := sink.transcripts()
	if len(transcripts) == 0 {
		t.Fatal("voice pipeline: missing transcript event")
	}
	var transcript string
	for _, event := range transcripts {
		if text := strings.TrimSpace(event.Text); text != "" {
			transcript = text
			break
		}
	}
	if transcript == "" {
		t.Fatal("voice pipeline: transcript event text is empty")
	}

	history := integrationHistoryMessages(t, convRepo)
	userMessage := requireMessageByRole(t, history, convdomain.RoleUser)
	if strings.TrimSpace(userMessage.Text()) != transcript {
		t.Fatal("voice pipeline: persisted user message does not match transcript event")
	}
	assistantMessage := requireMessageByRole(t, history, convdomain.RoleAssistant)
	require.Equal(t, convdomain.MessageCompleted, assistantMessage.Status())
	if strings.TrimSpace(assistantMessage.Text()) == "" {
		t.Fatal("voice pipeline: persisted assistant reply is empty")
	}
	if output.totalWrittenSamples() <= 0 {
		t.Fatal("voice pipeline: no audio was written to the fake output")
	}

	records := waitForIntegrationUsage(t, usage.repo, 10*time.Second,
		func(records []usagedomain.Record) bool {
			var stt, llm, tts int
			for _, record := range records {
				switch record.Kind {
				case usagedomain.KindSTT:
					stt++
				case usagedomain.KindLLM:
					llm++
				case usagedomain.KindTTS:
					tts++
				case usagedomain.KindTool, usagedomain.KindDecision:
				}
			}
			return stt > 0 && llm > 0 && tts > 0
		})

	var (
		sttRecord *usagedomain.Record
		llmRecord *usagedomain.Record
		ttsRecord *usagedomain.Record
		ttsCount  int
	)
	for i := range records {
		record := &records[i]
		switch record.Kind {
		case usagedomain.KindSTT:
			if record.MessageID == string(userMessage.ID()) {
				sttRecord = record
			}
		case usagedomain.KindLLM:
			if record.MessageID == string(assistantMessage.ID()) {
				llmRecord = record
			}
		case usagedomain.KindTTS:
			if record.MessageID == string(assistantMessage.ID()) {
				ttsCount++
				if ttsRecord == nil {
					ttsRecord = record
				}
			}
		case usagedomain.KindTool, usagedomain.KindDecision:
		}
	}
	require.NotNil(t, sttRecord, "stt usage record attributed to the user message")
	requireIntegrationValueEqual(t, cfg, sttRecord.ProfileID, string(sttProfile.ID), "stt record profile id")
	require.Equal(t, usagedomain.OutcomeOK, sttRecord.Outcome)
	if sttRecord.AudioInMs <= 0 {
		t.Fatal("voice pipeline: stt audio input duration must be positive")
	}

	require.NotNil(t, llmRecord, "llm usage record attributed to the assistant message")
	requireIntegrationValueEqual(t, cfg, llmRecord.ProfileID, string(llmProfile.ID), "llm record profile id")
	require.Equal(t, usagedomain.OutcomeOK, llmRecord.Outcome)
	if llmRecord.TokensKnown && llmRecord.Tokens.TotalTokens <= 0 {
		t.Fatal("voice pipeline: reported llm token usage total must be positive")
	}

	if ttsCount < 1 {
		t.Fatal("voice pipeline: missing tts phrase usage record")
	}
	require.NotNil(t, ttsRecord, "tts usage record attributed to the assistant message")
	requireIntegrationValueEqual(t, cfg, ttsRecord.ProfileID, string(ttsProfile.ID), "tts record profile id")
	require.Equal(t, usagedomain.OutcomeOK, ttsRecord.Outcome)
	if ttsRecord.CharsIn <= 0 {
		t.Fatal("voice pipeline: tts input character count must be positive")
	}
	if ttsRecord.AudioOutMs <= 0 {
		t.Fatal("voice pipeline: tts output audio duration must be positive")
	}
}

func integrationValidateSingleTurnStates(states, want []domain.VoiceState) (bool, string) {
	progress := -1
	for index, state := range states {
		if progress+1 < len(want) && state == want[progress+1] {
			progress++
			continue
		}
		if progress >= 0 && state == want[progress] {
			continue
		}
		return false, fmt.Sprintf("unexpected state %q at position %d", state, index)
	}
	return progress == len(want)-1, ""
}

func initializeIntegrationORT(t *testing.T, cfg *integrationConfig) func() error {
	t.Helper()
	path, ok := findIntegrationORTLibrary()
	if !ok {
		message := fmt.Sprintf(
			"onnxruntime shared library not found: set %s to the absolute path of %s or run "+
				"scripts/fetch-onnxruntime.ps1 (expected third_party/onnxruntime/win-x64/%s)",
			sileroonnx.EnvironmentPathEnv,
			integrationORTLibraryName(),
			integrationORTLibraryName(),
		)
		t.Skip(integrationRedactSecrets(cfg, message))
	}
	if err := sileroonnx.Initialize(path); err != nil {
		if errors.Is(err, sileroonnx.ErrLibraryNotFound) {
			message := fmt.Sprintf(
				"onnxruntime shared library not found at %s: set %s or run scripts/fetch-onnxruntime.ps1",
				path,
				sileroonnx.EnvironmentPathEnv,
			)
			t.Skip(integrationRedactSecrets(cfg, message))
		}
		message := fmt.Sprintf("integration: initialize onnxruntime (%s): %v", path, err)
		t.Fatal(integrationRedactSecrets(cfg, message))
	}
	return sileroonnx.CloseEnvironment
}

func findIntegrationORTLibrary() (string, bool) {
	library := integrationORTLibraryName()
	if env := strings.TrimSpace(os.Getenv(sileroonnx.EnvironmentPathEnv)); env != "" {
		if info, err := os.Stat(env); err == nil && !info.IsDir() {
			return env, true
		}
		return "", false
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", false
	}
	relativeCandidates := []string{
		filepath.Join("third_party", "onnxruntime", "win-x64", library),
		library,
	}
	dir := wd
	for range integrationORTSearchDepth {
		for _, relative := range relativeCandidates {
			candidate := filepath.Join(dir, relative)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", false
}

func integrationORTLibraryName() string {
	switch runtime.GOOS {
	case "windows":
		return "onnxruntime.dll"
	case "darwin":
		return "libonnxruntime.dylib"
	default:
		return "libonnxruntime.so"
	}
}
