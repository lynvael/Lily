package ui

import (
	"context"
	"fmt"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

// SettingsBackend is the settings app API consumed by SettingsService.
type SettingsBackend interface {
	Get(ctx context.Context) (settingsdomain.Settings, error)
	UpdateDefaultModelPatch(ctx context.Context, patch settingsapp.DefaultModelPatch) error
	SelectSTTProfile(ctx context.Context, id engines.ProfileID) error
	SelectTTSProfile(ctx context.Context, id engines.ProfileID) error
	SelectArbiterProfile(ctx context.Context, id engines.ProfileID) error
	UpdateArbiterSystemPrompt(ctx context.Context, prompt string) error
	UpdateArbiterRetortPrompt(ctx context.Context, prompt string) error
	UpdatePlaybackVolume(ctx context.Context, volume float64) error
	UpdateTTSVoice(ctx context.Context, voice string) error
	UpdateBargeIn(ctx context.Context, enabled bool) error
	UpdateMicrophoneEnabled(ctx context.Context, enabled bool) error
	UpdateLilyVoiceEnabled(ctx context.Context, enabled bool) error
	UpdateNoiseSuppression(ctx context.Context, enabled bool) error
	UpdateNoiseSuppressionDb(ctx context.Context, db int) error
	UpdateMicSensitivityDb(ctx context.Context, db int) error
	UpdateFragmentSilenceMs(ctx context.Context, ms int) error
	UpdateSendSilenceMs(ctx context.Context, ms int) error
	UpdateTTSPhraseLimitRunes(ctx context.Context, runes int) error
	UpdatePreserveThinking(ctx context.Context, enabled bool) error
	UpdateAudioInputDevice(ctx context.Context, id string) error
	UpdateAudioOutputDevice(ctx context.Context, id string) error
}

// SettingsOption configures optional SettingsService dependencies.
type SettingsOption func(*SettingsService)

// WithArbiterDefaultPrompt supplies the built-in arbiter prompt shown by the UI.
func WithArbiterDefaultPrompt(prompt string) SettingsOption {
	return func(s *SettingsService) { s.arbiterDefaultPrompt = prompt }
}

// WithArbiterRetortDefaultPrompt supplies the built-in retort prompt shown by the UI.
func WithArbiterRetortDefaultPrompt(prompt string) SettingsOption {
	return func(s *SettingsService) { s.arbiterRetortDefaultPrompt = prompt }
}

// SettingsService binds settings use cases to the frontend.
type SettingsService struct {
	settings                   SettingsBackend
	arbiterDefaultPrompt       string
	arbiterRetortDefaultPrompt string
}

func NewSettingsService(settings SettingsBackend, opts ...SettingsOption) *SettingsService {
	svc := &SettingsService{settings: settings}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

// GetSettings returns the current settings without any secret values.
func (s *SettingsService) GetSettings() (Settings, error) {
	current, err := s.settings.Get(context.Background())
	if err != nil {
		return Settings{}, fmt.Errorf("ui: get settings: %w", err)
	}
	return Settings{
		DefaultModel: ModelProfile{
			LLMProfileID: string(current.DefaultModel().LLMProfile),
			SystemPrompt: current.DefaultModel().SystemPrompt,
			Params:       toParamsDTO(current.DefaultModel().Params),
		},
		STTProfile:                 string(current.STTProfile()),
		TTSProfile:                 string(current.TTSProfile()),
		ArbiterProfileID:           string(current.ArbiterProfile()),
		ArbiterSystemPrompt:        current.ArbiterSystemPrompt(),
		ArbiterDefaultPrompt:       s.arbiterDefaultPrompt,
		ArbiterRetortPrompt:        current.ArbiterRetortPrompt(),
		ArbiterRetortDefaultPrompt: s.arbiterRetortDefaultPrompt,
		PlaybackVolume:             current.PlaybackVolume(),
		TTSVoice:                   current.TTSVoice(),
		BargeIn:                    current.BargeIn(),
		MicrophoneEnabled:          current.MicrophoneEnabled(),
		LilyVoiceEnabled:           current.LilyVoiceEnabled(),
		NoiseSuppression:           current.NoiseSuppression(),
		NoiseSuppressionDb:         current.NoiseSuppressionDb(),
		MicSensitivityDb:           current.MicSensitivityDb(),
		FragmentSilenceMs:          current.FragmentSilenceMs(),
		SendSilenceMs:              current.SendSilenceMs(),
		TTSPhraseLimitRunes:        current.TTSPhraseLimitRunes(),
		PreserveThinking:           current.PreserveThinking(),
		AudioInputDevice:           current.AudioInputDevice(),
		AudioOutputDevice:          current.AudioOutputDevice(),
	}, nil
}

func (s *SettingsService) UpdateDefaultModel(args UpdateDefaultModelArgs) error {
	patch := settingsapp.DefaultModelPatch{
		LLMProfile:   engines.ProfileID(args.LLMProfileID),
		SystemPrompt: args.SystemPrompt,
		Params: settingsapp.GenerationParamsPatch{
			Temperature:      args.Params.Temperature,
			TopP:             args.Params.TopP,
			TopK:             args.Params.TopK,
			MaxTokens:        args.Params.MaxTokens,
			PresencePenalty:  args.Params.PresencePenalty,
			FrequencyPenalty: args.Params.FrequencyPenalty,
			Stop:             args.Params.Stop,
			Seed:             args.Params.Seed,
		},
	}
	if err := s.settings.UpdateDefaultModelPatch(context.Background(), patch); err != nil {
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

func (s *SettingsService) SelectArbiterProfile(id string) error {
	if err := s.settings.SelectArbiterProfile(context.Background(), engines.ProfileID(id)); err != nil {
		return fmt.Errorf("ui: select arbiter profile: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateArbiterSystemPrompt(prompt string) error {
	if err := s.settings.UpdateArbiterSystemPrompt(context.Background(), prompt); err != nil {
		return fmt.Errorf("ui: update arbiter system prompt: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateArbiterRetortPrompt(prompt string) error {
	if err := s.settings.UpdateArbiterRetortPrompt(context.Background(), prompt); err != nil {
		return fmt.Errorf("ui: update arbiter retort prompt: %w", err)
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

func (s *SettingsService) UpdateMicrophoneEnabled(enabled bool) error {
	if err := s.settings.UpdateMicrophoneEnabled(context.Background(), enabled); err != nil {
		return fmt.Errorf("ui: update microphone enabled: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateLilyVoiceEnabled(enabled bool) error {
	if err := s.settings.UpdateLilyVoiceEnabled(context.Background(), enabled); err != nil {
		return fmt.Errorf("ui: update lily voice enabled: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateNoiseSuppression(enabled bool) error {
	if err := s.settings.UpdateNoiseSuppression(context.Background(), enabled); err != nil {
		return fmt.Errorf("ui: update noise suppression: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateNoiseSuppressionDb(db int) error {
	if err := s.settings.UpdateNoiseSuppressionDb(context.Background(), db); err != nil {
		return fmt.Errorf("ui: update noise suppression db: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateMicSensitivityDb(db int) error {
	if err := s.settings.UpdateMicSensitivityDb(context.Background(), db); err != nil {
		return fmt.Errorf("ui: update microphone sensitivity db: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateFragmentSilenceMs(ms int) error {
	if err := s.settings.UpdateFragmentSilenceMs(context.Background(), ms); err != nil {
		return fmt.Errorf("ui: update fragment silence ms: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateSendSilenceMs(ms int) error {
	if err := s.settings.UpdateSendSilenceMs(context.Background(), ms); err != nil {
		return fmt.Errorf("ui: update send silence ms: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdateTTSPhraseLimitRunes(runes int) error {
	if err := s.settings.UpdateTTSPhraseLimitRunes(context.Background(), runes); err != nil {
		return fmt.Errorf("ui: update tts phrase limit runes: %w", err)
	}
	return nil
}

func (s *SettingsService) UpdatePreserveThinking(enabled bool) error {
	if err := s.settings.UpdatePreserveThinking(context.Background(), enabled); err != nil {
		return fmt.Errorf("ui: update preserve thinking: %w", err)
	}
	return nil
}

// SelectAudioInputDevice selects the capture device ID; empty selects the
// system default.
func (s *SettingsService) SelectAudioInputDevice(id string) error {
	if err := s.settings.UpdateAudioInputDevice(context.Background(), id); err != nil {
		return fmt.Errorf("ui: select audio input device: %w", err)
	}
	return nil
}

// SelectAudioOutputDevice selects the playback device ID; empty selects the
// system default.
func (s *SettingsService) SelectAudioOutputDevice(id string) error {
	if err := s.settings.UpdateAudioOutputDevice(context.Background(), id); err != nil {
		return fmt.Errorf("ui: select audio output device: %w", err)
	}
	return nil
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
