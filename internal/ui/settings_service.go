package ui

import (
	"context"
	"fmt"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

// SettingsBackend is the settings app API consumed by SettingsService.
type SettingsBackend interface {
	Get(ctx context.Context) (settingsdomain.Settings, error)
	UpdateDefaultModel(ctx context.Context, p convdomain.ModelProfile) error
	SelectSTTProfile(ctx context.Context, id engines.ProfileID) error
	SelectTTSProfile(ctx context.Context, id engines.ProfileID) error
	UpdatePlaybackVolume(ctx context.Context, volume float64) error
	UpdateTTSVoice(ctx context.Context, voice string) error
	UpdateBargeIn(ctx context.Context, enabled bool) error
}

// LLMProfileSource lists configured LLM profiles for the settings screen.
type LLMProfileSource func(ctx context.Context) ([]engines.Profile, error)

// AudioProfileSource lists configured STT/TTS profiles for the settings screen.
type AudioProfileSource func(ctx context.Context) ([]engines.Profile, error)

// SettingsOption configures optional SettingsService dependencies.
type SettingsOption func(*SettingsService)

// WithSTTProfileSource supplies the configured STT profiles for GetSettings.
func WithSTTProfileSource(source AudioProfileSource) SettingsOption {
	return func(s *SettingsService) { s.sttProfiles = source }
}

// WithTTSProfileSource supplies the configured TTS profiles for GetSettings.
func WithTTSProfileSource(source AudioProfileSource) SettingsOption {
	return func(s *SettingsService) { s.ttsProfiles = source }
}

// SettingsService binds settings use cases to the frontend.
type SettingsService struct {
	settings    SettingsBackend
	llmProfiles LLMProfileSource
	sttProfiles AudioProfileSource
	ttsProfiles AudioProfileSource
}

func NewSettingsService(settings SettingsBackend, llmProfiles LLMProfileSource, opts ...SettingsOption) *SettingsService {
	svc := &SettingsService{settings: settings, llmProfiles: llmProfiles}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

// GetSettings returns the current settings plus the available LLM, STT and
// TTS profiles (IDs, models, endpoints — never secrets).
func (s *SettingsService) GetSettings() (Settings, error) {
	current, err := s.settings.Get(context.Background())
	if err != nil {
		return Settings{}, fmt.Errorf("ui: get settings: %w", err)
	}

	profiles := []LLMProfile{}
	if s.llmProfiles != nil {
		configured, err := s.llmProfiles(context.Background())
		if err != nil {
			return Settings{}, fmt.Errorf("ui: list llm profiles: %w", err)
		}
		for _, p := range configured {
			if p.Type != engines.EngineLLM {
				continue
			}
			profiles = append(profiles, LLMProfile{
				ID:       string(p.ID),
				Model:    p.Model,
				Endpoint: p.Endpoint,
			})
		}
	}

	sttProfiles, err := listAudioProfiles(context.Background(), s.sttProfiles, engines.EngineSTT)
	if err != nil {
		return Settings{}, fmt.Errorf("ui: list stt profiles: %w", err)
	}
	ttsProfiles, err := listAudioProfiles(context.Background(), s.ttsProfiles, engines.EngineTTS)
	if err != nil {
		return Settings{}, fmt.Errorf("ui: list tts profiles: %w", err)
	}

	return Settings{
		DefaultModel: ModelProfile{
			LLMProfileID: string(current.DefaultModel().LLMProfile),
			SystemPrompt: current.DefaultModel().SystemPrompt,
			Params:       toParamsDTO(current.DefaultModel().Params),
		},
		STTProfile:     string(current.STTProfile()),
		TTSProfile:     string(current.TTSProfile()),
		PlaybackVolume: current.PlaybackVolume(),
		TTSVoice:       current.TTSVoice(),
		BargeIn:        current.BargeIn(),
		LLMProfiles:    profiles,
		STTProfiles:    sttProfiles,
		TTSProfiles:    ttsProfiles,
	}, nil
}

func listAudioProfiles(ctx context.Context, source AudioProfileSource, kind engines.EngineType) ([]AudioProfile, error) {
	out := []AudioProfile{}
	if source == nil {
		return out, nil
	}
	configured, err := source(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range configured {
		if p.Type != kind {
			continue
		}
		out = append(out, AudioProfile{
			ID:       string(p.ID),
			Model:    p.Model,
			Endpoint: p.Endpoint,
		})
	}
	return out, nil
}

func (s *SettingsService) UpdateDefaultModel(args UpdateDefaultModelArgs) error {
	profile := convdomain.ModelProfile{
		LLMProfile:   engines.ProfileID(args.LLMProfileID),
		SystemPrompt: args.SystemPrompt,
		Params:       mergeUpdateParams(convdomain.DefaultGenerationParams(), args.Params),
	}
	if err := s.settings.UpdateDefaultModel(context.Background(), profile); err != nil {
		return fmt.Errorf("ui: update default model: %w", err)
	}
	return nil
}

func (s *SettingsService) SelectSTTProfile(id string) error {
	if err := s.settings.SelectSTTProfile(context.Background(), engines.ProfileID(id)); err != nil {
		return fmt.Errorf("ui: select stt profile: %w", err)
	}
	return nil
}

func (s *SettingsService) SelectTTSProfile(id string) error {
	if err := s.settings.SelectTTSProfile(context.Background(), engines.ProfileID(id)); err != nil {
		return fmt.Errorf("ui: select tts profile: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdatePlaybackVolume(volume float64) error {
	if err := s.settings.UpdatePlaybackVolume(context.Background(), volume); err != nil {
		return fmt.Errorf("ui: update playback volume: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateTTSVoice(voice string) error {
	if err := s.settings.UpdateTTSVoice(context.Background(), voice); err != nil {
		return fmt.Errorf("ui: update tts voice: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateBargeIn(enabled bool) error {
	if err := s.settings.UpdateBargeIn(context.Background(), enabled); err != nil {
		return fmt.Errorf("ui: update barge in: %w", err)
	}
	return nil
}

// mergeUpdateParams applies only the explicitly provided fields on top of base.
func mergeUpdateParams(base convdomain.GenerationParams, p UpdateParams) convdomain.GenerationParams {
	out := base
	if p.Temperature != nil {
		out.Temperature = *p.Temperature
	}
	if p.TopP != nil {
		out.TopP = *p.TopP
	}
	if p.TopK != nil {
		out.TopK = *p.TopK
	}
	if p.MaxTokens != nil {
		out.MaxTokens = *p.MaxTokens
	}
	if p.PresencePenalty != nil {
		out.PresencePenalty = *p.PresencePenalty
	}
	if p.FrequencyPenalty != nil {
		out.FrequencyPenalty = *p.FrequencyPenalty
	}
	if p.Stop != nil {
		out.Stop = p.Stop
	}
	if p.Seed != nil {
		out.Seed = p.Seed
	}
	return out
}

func toParamsDTO(p convdomain.GenerationParams) GenerationParams {
	return GenerationParams{
		Temperature:      p.Temperature,
		TopP:             p.TopP,
		TopK:             p.TopK,
		MaxTokens:        p.MaxTokens,
		PresencePenalty:  p.PresencePenalty,
		FrequencyPenalty: p.FrequencyPenalty,
		Stop:             p.Stop,
		Seed:             p.Seed,
	}
}
