// Package domain holds the Settings aggregate (the default model profile,
// active STT/TTS/arbiter engine profiles, arbiter prompt and voice
// preferences) and the engine profile catalog.
package domain

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
)

const (
	// MaxTTSVoiceLength bounds the free-form TTS voice name in runes.
	MaxTTSVoiceLength = 100
	// MaxArbiterPromptChars bounds each arbiter prompt in runes.
	MaxArbiterPromptChars = 8000
	// MaxAudioDeviceLength bounds an opaque audio device ID in runes.
	MaxAudioDeviceLength = 256
	// DefaultBargeIn enables voice barge-in during speaking.
	DefaultBargeIn = true
	// DefaultPlaybackVolume is the default playback volume in [0,1].
	DefaultPlaybackVolume = 1.0
	// DefaultNoiseSuppression is the default noise suppression toggle.
	DefaultNoiseSuppression = true
	// DefaultNoiseSuppressionDb is the default noise suppression ceiling in dB.
	DefaultNoiseSuppressionDb = 15
	// MinNoiseSuppressionDb and MaxNoiseSuppressionDb bound the ceiling in dB.
	MinNoiseSuppressionDb = 0
	MaxNoiseSuppressionDb = 40
	// DefaultMicSensitivityDb is the default speech-start sensitivity in dBFS.
	DefaultMicSensitivityDb = -50
	// MinMicSensitivityDb and MaxMicSensitivityDb bound the sensitivity in dBFS.
	MinMicSensitivityDb = -80
	MaxMicSensitivityDb = 0
	// DefaultFragmentSilenceMs is the default silence after speech before a
	// dictation fragment is queued for recognition.
	DefaultFragmentSilenceMs = 200
	// MinFragmentSilenceMs and MaxFragmentSilenceMs bound the fragment pause.
	MinFragmentSilenceMs = 1
	MaxFragmentSilenceMs = 10000
	// DefaultSendSilenceMs is the default silence after speech before the whole
	// continuous draft is sent automatically.
	DefaultSendSilenceMs = 2500
	// MinSendSilenceMs and MaxSendSilenceMs bound the automatic send pause.
	MinSendSilenceMs = 1
	MaxSendSilenceMs = 60000
	// DefaultTTSPhraseLimitRunes is the default TTS phrase split soft limit.
	DefaultTTSPhraseLimitRunes = 120
	// MinTTSPhraseLimitRunes and MaxTTSPhraseLimitRunes bound the phrase limit.
	MinTTSPhraseLimitRunes = 20
	MaxTTSPhraseLimitRunes = 1000
	// DefaultPreserveThinking replays stored assistant reasoning to the model.
	DefaultPreserveThinking = true
	// DefaultMicrophoneEnabled enables microphone capture.
	DefaultMicrophoneEnabled = true
	// DefaultLilyVoiceEnabled enables Lily's spoken replies.
	DefaultLilyVoiceEnabled = true
)

// Field names used in SettingsUpdated events.
const (
	FieldDefaultModel        = "defaultModel"
	FieldSTTProfile          = "sttProfile"
	FieldTTSProfile          = "ttsProfile"
	FieldArbiterProfile      = "arbiterProfileId"
	FieldArbiterSystemPrompt = "arbiterSystemPrompt"
	FieldArbiterRetortPrompt = "arbiterRetortPrompt"
	FieldPlaybackVolume      = "playbackVolume"
	FieldTTSVoice            = "ttsVoice"
	FieldBargeIn             = "bargeIn"
	FieldNoiseSuppression    = "noiseSuppression"
	FieldNoiseSuppressionDb  = "noiseSuppressionDb"
	FieldMicSensitivityDb    = "micSensitivityDb"
	FieldFragmentSilenceMs   = "fragmentSilenceMs"
	FieldSendSilenceMs       = "sendSilenceMs"
	FieldTTSPhraseLimitRunes = "ttsPhraseLimitRunes"
	FieldPreserveThinking    = "preserveThinking"
	FieldAudioInputDevice    = "audioInputDevice"
	FieldAudioOutputDevice   = "audioOutputDevice"
	FieldMicrophoneEnabled   = "microphoneEnabled"
	FieldLilyVoiceEnabled    = "lilyVoiceEnabled"
)

// Event is a settings domain fact.
type Event interface {
	isSettingsEvent()
}

// SettingsUpdated records which settings field changed.
type SettingsUpdated struct {
	Field      string
	OccurredAt time.Time
}

func (SettingsUpdated) isSettingsEvent() {}

// Settings is the application settings aggregate.
type Settings struct {
	defaultModel        convdomain.ModelProfile
	sttProfile          engines.ProfileID
	ttsProfile          engines.ProfileID
	arbiterProfileID    engines.ProfileID
	arbiterSystemPrompt string
	arbiterRetortPrompt string
	playbackVolume      float64
	ttsVoice            string
	bargeIn             bool
	noiseSuppression    bool
	noiseSuppressionDb  int
	micSensitivityDb    int
	fragmentSilenceMs   int
	sendSilenceMs       int
	ttsPhraseLimitRunes int
	preserveThinking    bool
	audioInputDevice    string
	audioOutputDevice   string
	microphoneEnabled   bool
	lilyVoiceEnabled    bool
	toolsEnabled        bool
	mcpServers          map[string]bool
	mcpTools            map[string]bool
	mcpTrust            map[string]string
	instructions        []Instruction
	updatedAt           time.Time
	events              []Event
}

// NewSettings creates empty settings: no model profile, no audio profiles,
// default generation params, full playback volume, default voice, barge-in
// enabled, noise suppression enabled at 15 dB, speech-start sensitivity at
// -50 dBFS, the default TTS phrase limit, stored reasoning replayed to the
// model, microphone capture and Lily's voice enabled and the system default
// audio devices.
func NewSettings(now time.Time) Settings {
	return Settings{
		defaultModel:        convdomain.ModelProfile{Params: convdomain.DefaultGenerationParams()},
		playbackVolume:      DefaultPlaybackVolume,
		bargeIn:             DefaultBargeIn,
		noiseSuppression:    DefaultNoiseSuppression,
		noiseSuppressionDb:  DefaultNoiseSuppressionDb,
		micSensitivityDb:    DefaultMicSensitivityDb,
		fragmentSilenceMs:   DefaultFragmentSilenceMs,
		sendSilenceMs:       DefaultSendSilenceMs,
		ttsPhraseLimitRunes: DefaultTTSPhraseLimitRunes,
		preserveThinking:    DefaultPreserveThinking,
		microphoneEnabled:   DefaultMicrophoneEnabled,
		lilyVoiceEnabled:    DefaultLilyVoiceEnabled,
		toolsEnabled:        DefaultToolsEnabled,
		mcpServers:          map[string]bool{},
		mcpTools:            map[string]bool{},
		mcpTrust:            map[string]string{},
		instructions:        []Instruction{},
		updatedAt:           now,
	}
}

// RestoreSettingsParams carries persisted settings into RestoreSettings.
type RestoreSettingsParams struct {
	DefaultModel        convdomain.ModelProfile
	STTProfile          engines.ProfileID
	TTSProfile          engines.ProfileID
	ArbiterProfileID    engines.ProfileID
	ArbiterSystemPrompt string
	ArbiterRetortPrompt string
	PlaybackVolume      float64
	TTSVoice            string
	BargeIn             bool
	MicrophoneEnabled   bool
	LilyVoiceEnabled    bool
	NoiseSuppression    bool
	NoiseSuppressionDb  int
	MicSensitivityDb    int
	FragmentSilenceMs   int
	SendSilenceMs       int
	TTSPhraseLimitRunes int
	PreserveThinking    bool
	AudioInputDevice    string
	AudioOutputDevice   string
	UpdatedAt           time.Time
}

// RestoreSettings rebuilds settings from persistence without producing events.
// An empty LLM profile with zero params (older files) gets default generation
// params; non-zero params and non-empty profiles are validated.
func RestoreSettings(params RestoreSettingsParams) (Settings, error) {
	defaultModel := params.DefaultModel
	if defaultModel.LLMProfile != "" {
		if err := defaultModel.Validate(); err != nil {
			return Settings{}, err
		}
	} else if isZeroParams(defaultModel.Params) {
		defaultModel.Params = convdomain.DefaultGenerationParams()
	} else if err := defaultModel.Params.Validate(); err != nil {
		return Settings{}, err
	}
	prompt, err := normalizeArbiterPrompt(params.ArbiterSystemPrompt)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	retortPrompt, err := normalizeArbiterPrompt(params.ArbiterRetortPrompt)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	if err := validatePlaybackVolume(params.PlaybackVolume); err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	voice, err := normalizeTTSVoice(params.TTSVoice)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	if err := validateNoiseSuppressionDb(params.NoiseSuppressionDb); err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	if err := validateMicSensitivityDb(params.MicSensitivityDb); err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	if err := validateDictationDelays(params.FragmentSilenceMs, params.SendSilenceMs); err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	if err := validateTTSPhraseLimitRunes(params.TTSPhraseLimitRunes); err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	inputDevice, err := normalizeAudioDevice(params.AudioInputDevice)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	outputDevice, err := normalizeAudioDevice(params.AudioOutputDevice)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	return Settings{
		defaultModel:        defaultModel,
		sttProfile:          params.STTProfile,
		ttsProfile:          params.TTSProfile,
		arbiterProfileID:    params.ArbiterProfileID,
		arbiterSystemPrompt: prompt,
		arbiterRetortPrompt: retortPrompt,
		playbackVolume:      params.PlaybackVolume,
		ttsVoice:            voice,
		bargeIn:             params.BargeIn,
		microphoneEnabled:   params.MicrophoneEnabled,
		lilyVoiceEnabled:    params.LilyVoiceEnabled,
		noiseSuppression:    params.NoiseSuppression,
		noiseSuppressionDb:  params.NoiseSuppressionDb,
		micSensitivityDb:    params.MicSensitivityDb,
		fragmentSilenceMs:   params.FragmentSilenceMs,
		sendSilenceMs:       params.SendSilenceMs,
		ttsPhraseLimitRunes: params.TTSPhraseLimitRunes,
		preserveThinking:    params.PreserveThinking,
		audioInputDevice:    inputDevice,
		audioOutputDevice:   outputDevice,
		updatedAt:           params.UpdatedAt,
	}, nil
}

func (s *Settings) DefaultModel() convdomain.ModelProfile { return s.defaultModel }
func (s *Settings) STTProfile() engines.ProfileID         { return s.sttProfile }
func (s *Settings) TTSProfile() engines.ProfileID         { return s.ttsProfile }
func (s *Settings) ArbiterProfile() engines.ProfileID     { return s.arbiterProfileID }
func (s *Settings) ArbiterSystemPrompt() string           { return s.arbiterSystemPrompt }
func (s *Settings) ArbiterRetortPrompt() string           { return s.arbiterRetortPrompt }
func (s *Settings) PlaybackVolume() float64               { return s.playbackVolume }
func (s *Settings) TTSVoice() string                      { return s.ttsVoice }
func (s *Settings) BargeIn() bool                         { return s.bargeIn }
func (s *Settings) NoiseSuppression() bool                { return s.noiseSuppression }
func (s *Settings) NoiseSuppressionDb() int               { return s.noiseSuppressionDb }
func (s *Settings) MicSensitivityDb() int                 { return s.micSensitivityDb }
func (s *Settings) FragmentSilenceMs() int                { return s.fragmentSilenceMs }
func (s *Settings) SendSilenceMs() int                    { return s.sendSilenceMs }
func (s *Settings) TTSPhraseLimitRunes() int              { return s.ttsPhraseLimitRunes }
func (s *Settings) PreserveThinking() bool                { return s.preserveThinking }
func (s *Settings) AudioInputDevice() string              { return s.audioInputDevice }
func (s *Settings) AudioOutputDevice() string             { return s.audioOutputDevice }
func (s *Settings) MicrophoneEnabled() bool               { return s.microphoneEnabled }
func (s *Settings) LilyVoiceEnabled() bool                { return s.lilyVoiceEnabled }
func (s *Settings) UpdatedAt() time.Time                  { return s.updatedAt }

// UpdateDefaultModel validates and replaces the default model profile.
func (s *Settings) UpdateDefaultModel(p convdomain.ModelProfile, now time.Time) error {
	if err := p.Validate(); err != nil {
		return fmt.Errorf("settings: update default model: %w", err)
	}
	s.defaultModel = p
	s.touch(FieldDefaultModel, now)
	return nil
}

// SelectSTTProfile selects the active STT profile; an empty ID disables it.
// Profile existence is checked by the application layer against the config.
func (s *Settings) SelectSTTProfile(id engines.ProfileID, now time.Time) error {
	s.sttProfile = id
	s.touch(FieldSTTProfile, now)
	return nil
}

// SelectTTSProfile selects the active TTS profile; an empty ID disables it.
func (s *Settings) SelectTTSProfile(id engines.ProfileID, now time.Time) error {
	s.ttsProfile = id
	s.touch(FieldTTSProfile, now)
	return nil
}

// UpdatePlaybackVolume sets the playback volume in [0,1].
func (s *Settings) UpdatePlaybackVolume(volume float64, now time.Time) error {
	if err := validatePlaybackVolume(volume); err != nil {
		return fmt.Errorf("settings: update playback volume: %w", err)
	}
	s.playbackVolume = volume
	s.touch(FieldPlaybackVolume, now)
	return nil
}

// SelectArbiterProfile selects the arbiter decision profile; an empty ID disables it.
// Profile existence is checked by the application layer against the catalog.
func (s *Settings) SelectArbiterProfile(id engines.ProfileID, now time.Time) error {
	s.arbiterProfileID = id
	s.touch(FieldArbiterProfile, now)
	return nil
}

// UpdateArbiterSystemPrompt stores the trimmed arbiter system prompt; empty
// means the adapter's built-in prompt.
func (s *Settings) UpdateArbiterSystemPrompt(prompt string, now time.Time) error {
	normalized, err := normalizeArbiterPrompt(prompt)
	if err != nil {
		return fmt.Errorf("settings: update arbiter system prompt: %w", err)
	}
	s.arbiterSystemPrompt = normalized
	s.touch(FieldArbiterSystemPrompt, now)
	return nil
}

// UpdateArbiterRetortPrompt stores the trimmed custom retort prompt; empty
// uses the adapter's built-in retort prompt.
func (s *Settings) UpdateArbiterRetortPrompt(prompt string, now time.Time) error {
	normalized, err := normalizeArbiterPrompt(prompt)
	if err != nil {
		return fmt.Errorf("settings: update arbiter retort prompt: %w", err)
	}
	s.arbiterRetortPrompt = normalized
	s.touch(FieldArbiterRetortPrompt, now)
	return nil
}

// UpdateTTSVoice stores the trimmed free-form voice; empty means engine default.
func (s *Settings) UpdateTTSVoice(voice string, now time.Time) error {
	normalized, err := normalizeTTSVoice(voice)
	if err != nil {
		return fmt.Errorf("settings: update tts voice: %w", err)
	}
	s.ttsVoice = normalized
	s.touch(FieldTTSVoice, now)
	return nil
}

// UpdateBargeIn toggles voice barge-in during speaking.
func (s *Settings) UpdateBargeIn(enabled bool, now time.Time) error {
	s.bargeIn = enabled
	s.touch(FieldBargeIn, now)
	return nil
}

// UpdateNoiseSuppression toggles the Speex preprocessor noise and residual
// echo suppression; off leaves linear echo cancellation active.
func (s *Settings) UpdateNoiseSuppression(enabled bool, now time.Time) error {
	s.noiseSuppression = enabled
	s.touch(FieldNoiseSuppression, now)
	return nil
}

// UpdateNoiseSuppressionDb sets the maximum suppression ceiling in dB.
func (s *Settings) UpdateNoiseSuppressionDb(db int, now time.Time) error {
	if err := validateNoiseSuppressionDb(db); err != nil {
		return fmt.Errorf("settings: update noise suppression db: %w", err)
	}
	s.noiseSuppressionDb = db
	s.touch(FieldNoiseSuppressionDb, now)
	return nil
}

// UpdateMicSensitivityDb sets the speech-start sensitivity threshold in dBFS.
func (s *Settings) UpdateMicSensitivityDb(db int, now time.Time) error {
	if err := validateMicSensitivityDb(db); err != nil {
		return fmt.Errorf("settings: update microphone sensitivity db: %w", err)
	}
	s.micSensitivityDb = db
	s.touch(FieldMicSensitivityDb, now)
	return nil
}

// UpdateFragmentSilenceMs sets the silence after speech before a fragment is
// queued for recognition; it must not exceed the send silence.
func (s *Settings) UpdateFragmentSilenceMs(ms int, now time.Time) error {
	if err := validateFragmentSilenceMs(ms); err != nil {
		return fmt.Errorf("settings: update fragment silence ms: %w", err)
	}
	if ms > s.sendSilenceMs {
		return fmt.Errorf(
			"settings: update fragment silence ms: %w: %d exceeds send silence %d",
			ErrInvalidFragmentSilenceMs,
			ms,
			s.sendSilenceMs,
		)
	}
	s.fragmentSilenceMs = ms
	s.touch(FieldFragmentSilenceMs, now)
	return nil
}

// UpdateSendSilenceMs sets the silence after speech before the combined draft
// is sent automatically; it must be at least the fragment silence.
func (s *Settings) UpdateSendSilenceMs(ms int, now time.Time) error {
	if err := validateSendSilenceMs(ms); err != nil {
		return fmt.Errorf("settings: update send silence ms: %w", err)
	}
	if ms < s.fragmentSilenceMs {
		return fmt.Errorf(
			"settings: update send silence ms: %w: %d below fragment silence %d",
			ErrInvalidSendSilenceMs,
			ms,
			s.fragmentSilenceMs,
		)
	}
	s.sendSilenceMs = ms
	s.touch(FieldSendSilenceMs, now)
	return nil
}

// UpdateTTSPhraseLimitRunes sets the TTS phrase split soft limit in runes.
func (s *Settings) UpdateTTSPhraseLimitRunes(runes int, now time.Time) error {
	if err := validateTTSPhraseLimitRunes(runes); err != nil {
		return fmt.Errorf("settings: update tts phrase limit runes: %w", err)
	}
	s.ttsPhraseLimitRunes = runes
	s.touch(FieldTTSPhraseLimitRunes, now)
	return nil
}

// UpdatePreserveThinking toggles replaying stored assistant reasoning to the
// model in conversation history; within a turn's tool loop it is always replayed.
func (s *Settings) UpdatePreserveThinking(enabled bool, now time.Time) error {
	s.preserveThinking = enabled
	s.touch(FieldPreserveThinking, now)
	return nil
}

// SelectAudioInputDevice stores the trimmed opaque capture device ID; empty
// selects the system default.
func (s *Settings) SelectAudioInputDevice(id string, now time.Time) error {
	normalized, err := normalizeAudioDevice(id)
	if err != nil {
		return fmt.Errorf("settings: select audio input device: %w", err)
	}
	s.audioInputDevice = normalized
	s.touch(FieldAudioInputDevice, now)
	return nil
}

// SelectAudioOutputDevice stores the trimmed opaque playback device ID; empty
// selects the system default.
func (s *Settings) SelectAudioOutputDevice(id string, now time.Time) error {
	normalized, err := normalizeAudioDevice(id)
	if err != nil {
		return fmt.Errorf("settings: select audio output device: %w", err)
	}
	s.audioOutputDevice = normalized
	s.touch(FieldAudioOutputDevice, now)
	return nil
}

// UpdateMicrophoneEnabled toggles microphone capture.
func (s *Settings) UpdateMicrophoneEnabled(enabled bool, now time.Time) error {
	s.microphoneEnabled = enabled
	s.touch(FieldMicrophoneEnabled, now)
	return nil
}

// UpdateLilyVoiceEnabled toggles Lily's spoken replies.
func (s *Settings) UpdateLilyVoiceEnabled(enabled bool, now time.Time) error {
	s.lilyVoiceEnabled = enabled
	s.touch(FieldLilyVoiceEnabled, now)
	return nil
}

// PullEvents returns accumulated events and clears them.
func (s *Settings) PullEvents() []Event {
	if len(s.events) == 0 {
		return nil
	}
	out := s.events
	s.events = nil
	return out
}

func (s *Settings) touch(field string, now time.Time) {
	s.updatedAt = now
	s.events = append(s.events, SettingsUpdated{Field: field, OccurredAt: now})
}

func isZeroParams(p convdomain.GenerationParams) bool {
	return p.Temperature == 0 &&
		p.TopP == 0 &&
		p.TopK == 0 &&
		p.MaxTokens == 0 &&
		p.PresencePenalty == 0 &&
		p.FrequencyPenalty == 0 &&
		len(p.Stop) == 0 &&
		p.Seed == nil
}

func validatePlaybackVolume(volume float64) error {
	if math.IsNaN(volume) || math.IsInf(volume, 0) || volume < 0 || volume > 1 {
		return fmt.Errorf("%w: %v", ErrInvalidPlaybackVolume, volume)
	}
	return nil
}

func validateNoiseSuppressionDb(db int) error {
	if db < MinNoiseSuppressionDb || db > MaxNoiseSuppressionDb {
		return fmt.Errorf(
			"%w: %d out of [%d,%d]",
			ErrInvalidNoiseSuppressionDb,
			db,
			MinNoiseSuppressionDb,
			MaxNoiseSuppressionDb,
		)
	}
	return nil
}

func validateMicSensitivityDb(db int) error {
	if db < MinMicSensitivityDb || db > MaxMicSensitivityDb {
		return fmt.Errorf(
			"%w: %d out of [%d,%d]",
			ErrInvalidMicSensitivityDb,
			db,
			MinMicSensitivityDb,
			MaxMicSensitivityDb,
		)
	}
	return nil
}

func validateFragmentSilenceMs(ms int) error {
	if ms < MinFragmentSilenceMs || ms > MaxFragmentSilenceMs {
		return fmt.Errorf(
			"%w: %d out of [%d,%d]",
			ErrInvalidFragmentSilenceMs,
			ms,
			MinFragmentSilenceMs,
			MaxFragmentSilenceMs,
		)
	}
	return nil
}

func validateSendSilenceMs(ms int) error {
	if ms < MinSendSilenceMs || ms > MaxSendSilenceMs {
		return fmt.Errorf(
			"%w: %d out of [%d,%d]",
			ErrInvalidSendSilenceMs,
			ms,
			MinSendSilenceMs,
			MaxSendSilenceMs,
		)
	}
	return nil
}

func validateDictationDelays(fragmentMs, sendMs int) error {
	if err := validateFragmentSilenceMs(fragmentMs); err != nil {
		return err
	}
	if err := validateSendSilenceMs(sendMs); err != nil {
		return err
	}
	if sendMs < fragmentMs {
		return fmt.Errorf(
			"%w: send silence %d is below fragment silence %d",
			ErrInvalidSendSilenceMs,
			sendMs,
			fragmentMs,
		)
	}
	return nil
}

func validateTTSPhraseLimitRunes(runes int) error {
	if runes < MinTTSPhraseLimitRunes || runes > MaxTTSPhraseLimitRunes {
		return fmt.Errorf(
			"%w: %d out of [%d,%d]",
			ErrInvalidTTSPhraseLimitRunes,
			runes,
			MinTTSPhraseLimitRunes,
			MaxTTSPhraseLimitRunes,
		)
	}
	return nil
}

func normalizeArbiterPrompt(prompt string) (string, error) {
	trimmed := strings.TrimSpace(prompt)
	if utf8.RuneCountInString(trimmed) > MaxArbiterPromptChars {
		return "", fmt.Errorf(
			"%w: longer than %d characters",
			ErrInvalidArbiterPrompt,
			MaxArbiterPromptChars,
		)
	}
	return trimmed, nil
}

func normalizeTTSVoice(voice string) (string, error) {
	trimmed := strings.TrimSpace(voice)
	if utf8.RuneCountInString(trimmed) > MaxTTSVoiceLength {
		return "", fmt.Errorf("%w: longer than %d characters", ErrInvalidTTSVoice, MaxTTSVoiceLength)
	}
	return trimmed, nil
}

// normalizeAudioDevice trims an opaque device ID; the domain does not parse or
// validate its format.
func normalizeAudioDevice(id string) (string, error) {
	trimmed := strings.TrimSpace(id)
	if utf8.RuneCountInString(trimmed) > MaxAudioDeviceLength {
		return "", fmt.Errorf("%w: longer than %d characters", ErrInvalidAudioDevice, MaxAudioDeviceLength)
	}
	return trimmed, nil
}
