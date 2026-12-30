package bootstrap

import (
	"fmt"

	"github.com/lynvael/Lily/adapters/decision/decisions"
	"github.com/lynvael/Lily/adapters/llm/openai"
	sttopenai "github.com/lynvael/Lily/adapters/stt/openai"
	ttsomnivoice "github.com/lynvael/Lily/adapters/tts/omnivoice"
	ttsopenai "github.com/lynvael/Lily/adapters/tts/openai"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

func newLLMRegistry() (*engines.Registry[convports.ChatModel], error) {
	registry := engines.NewRegistry[convports.ChatModel](engines.EngineLLM)
	if err := registry.Register(
		openai.LLMDescriptor(),
		openai.NewChatModel,
		engines.WithProfileValidator(openai.ValidateLLMProfileRules),
	); err != nil {
		return nil, fmt.Errorf("bootstrap: register openai llm: %w", err)
	}
	return registry, nil
}

func newSTTRegistry() (*engines.Registry[voiceports.Transcriber], error) {
	registry := engines.NewRegistry[voiceports.Transcriber](engines.EngineSTT)
	if err := registry.Register(
		sttopenai.STTDescriptor(),
		sttopenai.NewTranscriber,
		engines.WithProfileValidator(sttopenai.ValidateSTTProfileRules),
	); err != nil {
		return nil, fmt.Errorf("bootstrap: register openai stt: %w", err)
	}
	return registry, nil
}

func newTTSRegistry() (*engines.Registry[voiceports.Synthesizer], error) {
	registry := engines.NewRegistry[voiceports.Synthesizer](engines.EngineTTS)
	if err := registry.Register(
		ttsopenai.TTSDescriptor(),
		ttsopenai.NewSynthesizer,
		engines.WithProfileValidator(ttsopenai.ValidateTTSProfileRules),
	); err != nil {
		return nil, fmt.Errorf("bootstrap: register openai tts: %w", err)
	}
	if err := registry.Register(
		ttsomnivoice.TTSDescriptor(),
		ttsomnivoice.NewSynthesizer,
		engines.WithProfileValidator(ttsomnivoice.ValidateProfileRules),
	); err != nil {
		return nil, fmt.Errorf("bootstrap: register omnivoice tts: %w", err)
	}
	return registry, nil
}

func newDecisionRegistry() (*engines.Registry[lilyports.DecisionModel], error) {
	registry := engines.NewRegistry[lilyports.DecisionModel](engines.EngineDecision)
	if err := registry.Register(
		decisions.DecisionDescriptor(),
		decisions.NewDecisionModel,
		engines.WithProfileValidator(decisions.ValidateDecisionProfileRules),
	); err != nil {
		return nil, fmt.Errorf("bootstrap: register decisions engine: %w", err)
	}
	return registry, nil
}
