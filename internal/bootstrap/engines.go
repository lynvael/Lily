package bootstrap

import (
	"context"
	"fmt"

	"github.com/lynvael/Lily/adapters/decision/decisions"
	"github.com/lynvael/Lily/adapters/llm/openai"
	sttopenai "github.com/lynvael/Lily/adapters/stt/openai"
	ttsomnivoice "github.com/lynvael/Lily/adapters/tts/omnivoice"
	ttsopenai "github.com/lynvael/Lily/adapters/tts/openai"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	"github.com/lynvael/Lily/internal/settings/domain"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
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

type engineCatalog struct {
	llm      *engines.Registry[convports.ChatModel]
	stt      *engines.Registry[voiceports.Transcriber]
	tts      *engines.Registry[voiceports.Synthesizer]
	decision *engines.Registry[lilyports.DecisionModel]
}

var _ settingsports.EngineCatalog = (*engineCatalog)(nil)

func (c *engineCatalog) List(
	_ context.Context,
	kind engines.EngineType,
) ([]engines.Descriptor, error) {
	switch kind {
	case engines.EngineLLM:
		return c.llm.List(), nil
	case engines.EngineSTT:
		return c.stt.List(), nil
	case engines.EngineTTS:
		return c.tts.List(), nil
	case engines.EngineDecision:
		return c.decision.List(), nil
	default:
		return nil, fmt.Errorf("%w: %q", engines.ErrKindMismatch, kind)
	}
}

func (c *engineCatalog) ValidateProfile(_ context.Context, p engines.Profile) error {
	switch p.Type {
	case engines.EngineLLM:
		return c.llm.ValidateProfile(p)
	case engines.EngineSTT:
		return c.stt.ValidateProfile(p)
	case engines.EngineTTS:
		return c.tts.ValidateProfile(p)
	case engines.EngineDecision:
		return c.decision.ValidateProfile(p)
	default:
		return p.Type.Validate()
	}
}

type profileLookup interface {
	GetProfile(
		ctx context.Context,
		kind engines.EngineType,
		id engines.ProfileID,
	) (engines.Profile, error)
}

// registryFactory resolves the profile from the catalog on each Build and
// delegates to the engine registry for that kind.
type registryFactory[T any] struct {
	registry *engines.Registry[T]
	lookup   profileLookup
	kind     engines.EngineType
	deps     engines.BuildDeps
}

func (f *registryFactory[T]) Build(ctx context.Context, profileID engines.ProfileID) (T, error) {
	var zero T
	if f.lookup == nil {
		return zero, fmt.Errorf(
			"bootstrap: resolve %s profile %q: %w",
			f.kind,
			profileID,
			domain.ErrProfileNotFound,
		)
	}
	profile, err := f.lookup.GetProfile(ctx, f.kind, profileID)
	if err != nil {
		return zero, fmt.Errorf("bootstrap: resolve %s profile %q: %w", f.kind, profileID, err)
	}
	built, err := f.registry.Build(ctx, profile, f.deps)
	if err != nil {
		return zero, err
	}
	return built, nil
}
