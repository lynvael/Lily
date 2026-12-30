// Package app implements settings use cases: load, validate, update and save
// settings, the engine profile catalog and secret references.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/settings/ports"
)

// ProfileUsage identifies a settings field that references a profile.
type ProfileUsage string

const (
	UsageDefaultModel   ProfileUsage = "defaultModel"
	UsageSTTProfile     ProfileUsage = "sttProfile"
	UsageTTSProfile     ProfileUsage = "ttsProfile"
	UsageArbiterProfile ProfileUsage = "arbiterProfileId"
)

const secretCleanupTimeout = 2 * time.Second

var (
	ErrProfileInUse = errors.New("settings: profile in use")
	// ErrNotLoaded reports a committed settings snapshot read before Load.
	ErrNotLoaded = errors.New("settings: not loaded")
)

// ProfileInUseError reports a delete attempt on a profile referenced by
// current settings.
type ProfileInUseError struct {
	Kind   engines.EngineType
	ID     engines.ProfileID
	UsedBy []ProfileUsage
}

func (e *ProfileInUseError) Error() string {
	usages := make([]string, len(e.UsedBy))
	for i, usage := range e.UsedBy {
		usages[i] = string(usage)
	}
	return fmt.Sprintf(
		"settings: %s profile %q is in use by %s",
		e.Kind,
		e.ID,
		strings.Join(usages, ", "),
	)
}

func (e *ProfileInUseError) Unwrap() error { return ErrProfileInUse }

// Option configures a Service.
type Option func(*Service)

func WithLogger(logger *slog.Logger) Option {
	return func(s *Service) {
		if logger != nil {
			s.logger = logger
		}
	}
}

func WithClock(clock func() time.Time) Option {
	return func(s *Service) {
		if clock != nil {
			s.clock = clock
		}
	}
}

// preferenceSnapshot is the immutable lock-free view of settings preferences
// consumed by concurrent readers such as reply building.
type preferenceSnapshot struct {
	preserveThinking  bool
	microphoneEnabled bool
	lilyVoiceEnabled  bool
	bargeIn           bool
	micSensitivityDb  int
	fragmentSilenceMs int
	sendSilenceMs     int
	toolsAccess       domain.ToolsAccess
	mcp               domain.MCPPreferences
	instructions      []domain.Instruction
}

// Service loads settings and the profile catalog lazily, validates changes
// against the engine catalog and persists them.
type Service struct {
	mu              sync.Mutex
	store           ports.SettingsStore
	profiles        ports.ProfileStore
	engines         ports.EngineCatalog
	secrets         ports.SecretStore
	logger          *slog.Logger
	clock           func() time.Time
	loaded          bool
	current         *domain.Settings
	catalog         domain.ProfileCatalog
	toolsGeneration uint64
	preferences     atomic.Pointer[preferenceSnapshot]
}

func New(
	settings ports.SettingsStore,
	profiles ports.ProfileStore,
	engines ports.EngineCatalog,
	secrets ports.SecretStore,
	opts ...Option,
) *Service {
	s := &Service{
		store:    settings,
		profiles: profiles,
		engines:  engines,
		secrets:  secrets,
		logger:   slog.Default(),
		clock:    time.Now,
		catalog:  domain.NewProfileCatalog(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Load reads settings and the profile catalog, clears references to missing
// profiles with a warning and best-effort saves the cleaned settings.
func (s *Service) Load(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked(ctx)
}

func (s *Service) loadLocked(ctx context.Context) error {
	loadedSettings, err := s.store.Load(ctx)
	if err != nil {
		return fmt.Errorf("settings: load: %w", err)
	}
	loadedCatalog, err := s.profiles.Load(ctx)
	if err != nil {
		return fmt.Errorf("settings: load profiles: %w", err)
	}
	cleaned, changed, err := cleanupMissingReferences(s.logger, loadedCatalog, loadedSettings)
	if err != nil {
		return fmt.Errorf("settings: clean profile references: %w", err)
	}
	if changed {
		if err := s.store.Save(ctx, cleaned); err != nil {
			s.logger.Warn("settings: save cleaned profile references", "error", err)
		}
	}
	previous := s.preferences.Load()
	if previous != nil && previous.toolsAccess.Enabled != cleaned.ToolsEnabled() {
		s.toolsGeneration++
	}
	s.current = &cleaned
	s.catalog = loadedCatalog
	s.loaded = true
	s.publishPreferencesLocked()
	return nil
}

func (s *Service) publishPreferencesLocked() {
	if s.current == nil {
		return
	}
	s.preferences.Store(&preferenceSnapshot{
		preserveThinking:  s.current.PreserveThinking(),
		microphoneEnabled: s.current.MicrophoneEnabled(),
		lilyVoiceEnabled:  s.current.LilyVoiceEnabled(),
		bargeIn:           s.current.BargeIn(),
		micSensitivityDb:  s.current.MicSensitivityDb(),
		fragmentSilenceMs: s.current.FragmentSilenceMs(),
		sendSilenceMs:     s.current.SendSilenceMs(),
		toolsAccess: domain.ToolsAccess{
			Enabled:    s.current.ToolsEnabled(),
			Generation: s.toolsGeneration,
		},
		mcp:          s.current.MCPPreferences(),
		instructions: s.current.Instructions(),
	})
}

// ToolsAccessSnapshot returns the committed neutral tool switch and its
// process-local generation without taking the writer lock; ok is false before
// settings are loaded.
func (s *Service) ToolsAccessSnapshot() (domain.ToolsAccess, bool) {
	snapshot := s.preferences.Load()
	if snapshot == nil {
		return domain.ToolsAccess{}, false
	}
	return snapshot.toolsAccess, true
}

// MCPPreferencesSnapshot returns the committed MCP switches and trust without
// taking the writer lock; ok is false before settings are loaded.
func (s *Service) MCPPreferencesSnapshot() (domain.MCPPreferences, bool) {
	snapshot := s.preferences.Load()
	if snapshot == nil {
		return domain.MCPPreferences{}, false
	}
	return cloneMCPPreferences(snapshot.mcp), true
}

// InstructionsSnapshot returns the committed ordered instructions without
// taking the writer lock; ok is false before settings are loaded.
func (s *Service) InstructionsSnapshot() ([]domain.Instruction, bool) {
	snapshot := s.preferences.Load()
	if snapshot == nil {
		return nil, false
	}
	out := make([]domain.Instruction, len(snapshot.instructions))
	copy(out, snapshot.instructions)
	return out, true
}

func cloneMCPPreferences(prefs domain.MCPPreferences) domain.MCPPreferences {
	return domain.MCPPreferences{
		Servers: cloneBoolMap(prefs.Servers),
		Tools:   cloneBoolMap(prefs.Tools),
		Trust:   cloneStringMap(prefs.Trust),
	}
}

func cloneBoolMap(values map[string]bool) map[string]bool {
	out := make(map[string]bool, len(values))
	maps.Copy(out, values)
	return out
}

func cloneStringMap(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	maps.Copy(out, values)
	return out
}

// PreserveThinkingSnapshot returns the committed preserve-thinking preference
// without taking the writer lock; ok is false before settings are loaded.
func (s *Service) PreserveThinkingSnapshot() (bool, bool) {
	snapshot := s.preferences.Load()
	if snapshot == nil {
		return false, false
	}
	return snapshot.preserveThinking, true
}

// VoiceCapabilitiesSnapshot returns the committed microphone and Lily-voice
// preferences without taking the writer lock; ok is false before settings are
// loaded.
func (s *Service) VoiceCapabilitiesSnapshot() (microphoneEnabled, lilyVoiceEnabled, ok bool) {
	snapshot := s.preferences.Load()
	if snapshot == nil {
		return false, false, false
	}
	return snapshot.microphoneEnabled, snapshot.lilyVoiceEnabled, true
}

// CapturePreferencesSnapshot returns the committed per-frame capture gate
// preferences without taking the writer lock; ok is false before settings are
// loaded.
func (s *Service) CapturePreferencesSnapshot() (bargeIn bool, micSensitivityDb int, ok bool) {
	snapshot := s.preferences.Load()
	if snapshot == nil {
		return false, 0, false
	}
	return snapshot.bargeIn, snapshot.micSensitivityDb, true
}

// DictationSilenceSnapshot returns the committed fragment and send silence
// preferences without taking the writer lock; ok is false before settings are
// loaded.
func (s *Service) DictationSilenceSnapshot() (fragmentSilenceMs, sendSilenceMs int, ok bool) {
	snapshot := s.preferences.Load()
	if snapshot == nil {
		return 0, 0, false
	}
	return snapshot.fragmentSilenceMs, snapshot.sendSilenceMs, true
}

func (s *Service) ensureLoadedLocked(ctx context.Context) error {
	if s.loaded {
		return nil
	}
	return s.loadLocked(ctx)
}

func cleanupMissingReferences(
	logger *slog.Logger,
	catalog domain.ProfileCatalog,
	current domain.Settings,
) (domain.Settings, bool, error) {
	changed := false
	defaultModel := current.DefaultModel()
	if id := defaultModel.LLMProfile; id != "" {
		if _, ok := catalog.Get(engines.EngineLLM, id); !ok {
			logger.Warn("settings: clearing missing profile reference", "field", UsageDefaultModel, "profile", id)
			defaultModel.LLMProfile = ""
			changed = true
		}
	}
	stt := current.STTProfile()
	if stt != "" {
		if _, ok := catalog.Get(engines.EngineSTT, stt); !ok {
			logger.Warn("settings: clearing missing profile reference", "field", UsageSTTProfile, "profile", stt)
			stt = ""
			changed = true
		}
	}
	tts := current.TTSProfile()
	if tts != "" {
		if _, ok := catalog.Get(engines.EngineTTS, tts); !ok {
			logger.Warn("settings: clearing missing profile reference", "field", UsageTTSProfile, "profile", tts)
			tts = ""
			changed = true
		}
	}
	arbiter := current.ArbiterProfile()
	if arbiter != "" {
		if _, ok := catalog.Get(engines.EngineDecision, arbiter); !ok {
			logger.Warn("settings: clearing missing profile reference", "field", UsageArbiterProfile, "profile", arbiter)
			arbiter = ""
			changed = true
		}
	}
	if !changed {
		return current, false, nil
	}
	cleaned, err := domain.RestoreSettings(domain.RestoreSettingsParams{
		DefaultModel:        defaultModel,
		STTProfile:          stt,
		TTSProfile:          tts,
		ArbiterProfileID:    arbiter,
		ArbiterSystemPrompt: current.ArbiterSystemPrompt(),
		ArbiterRetortPrompt: current.ArbiterRetortPrompt(),
		PlaybackVolume:      current.PlaybackVolume(),
		TTSVoice:            current.TTSVoice(),
		BargeIn:             current.BargeIn(),
		MicrophoneEnabled:   current.MicrophoneEnabled(),
		LilyVoiceEnabled:    current.LilyVoiceEnabled(),
		NoiseSuppression:    current.NoiseSuppression(),
		NoiseSuppressionDb:  current.NoiseSuppressionDb(),
		MicSensitivityDb:    current.MicSensitivityDb(),
		FragmentSilenceMs:   current.FragmentSilenceMs(),
		SendSilenceMs:       current.SendSilenceMs(),
		TTSPhraseLimitRunes: current.TTSPhraseLimitRunes(),
		PreserveThinking:    current.PreserveThinking(),
		AudioInputDevice:    current.AudioInputDevice(),
		AudioOutputDevice:   current.AudioOutputDevice(),
		UpdatedAt:           current.UpdatedAt(),
	})
	if err != nil {
		return domain.Settings{}, false, err
	}
	cleaned, err = domain.RestoreAgentConfig(cleaned, current.AgentConfig())
	if err != nil {
		return domain.Settings{}, false, err
	}
	return cleaned, true, nil
}

// Get returns the current settings, loading them from the store on first use.
func (s *Service) Get(ctx context.Context) (domain.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return domain.Settings{}, err
	}
	return *s.current, nil
}

func (s *Service) UpdateDefaultModel(ctx context.Context, p convdomain.ModelProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(ctx); err != nil {
		return err
	}
	if p.LLMProfile != "" {
		if err := s.requireProfileLocked(engines.EngineLLM, p.LLMProfile); err != nil {
			return err
		}
	}
	updated := *s.current
	if err := updated.UpdateDefaultModel(p, s.clock()); err != nil {
		return err
	}
	return s.commitSettingsLocked(ctx, "default model", updated)
}

func (s *Service) SelectSTTProfile(ctx context.Context, id engines.ProfileID) error {
	return s.selectAudioProfile(ctx, engines.EngineSTT, id)
}

func (s *Service) SelectTTSProfile(ctx context.Context, id engines.ProfileID) error {
	return s.selectAudioProfile(ctx, engines.EngineTTS, id)
}

func (s *Service) selectAudioProfile(ctx context.Context, kind engines.EngineType, id engines.ProfileID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(ctx); err != nil {
		return err
	}
	if id != "" {
		if err := s.requireProfileLocked(kind, id); err != nil {
			return err
		}
	}
	updated := *s.current
	now := s.clock()
	switch kind {
	case engines.EngineSTT:
		if err := updated.SelectSTTProfile(id, now); err != nil {
			return err
		}
	case engines.EngineTTS:
		if err := updated.SelectTTSProfile(id, now); err != nil {
			return err
		}
	default:
	}
	return s.commitSettingsLocked(ctx, fmt.Sprintf("%s profile", kind), updated)
}

// SelectArbiterProfile selects the arbiter decision profile; an empty ID
// disables interruption arbitration. A non-empty ID must exist as a decision
// profile in the catalog.
func (s *Service) SelectArbiterProfile(ctx context.Context, id engines.ProfileID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(ctx); err != nil {
		return err
	}
	if id != "" {
		if err := s.requireProfileLocked(engines.EngineDecision, id); err != nil {
			return err
		}
	}
	updated := *s.current
	if err := updated.SelectArbiterProfile(id, s.clock()); err != nil {
		return err
	}
	return s.commitSettingsLocked(ctx, "arbiter profile", updated)
}

// UpdateArbiterSystemPrompt stores the trimmed custom arbiter prompt; empty
// restores the built-in prompt.
func (s *Service) UpdateArbiterSystemPrompt(ctx context.Context, prompt string) error {
	return s.updateSetting(ctx, "arbiter system prompt", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateArbiterSystemPrompt(prompt, now)
	})
}

// UpdateArbiterRetortPrompt stores the trimmed custom retort prompt; empty
// restores the built-in retort prompt.
func (s *Service) UpdateArbiterRetortPrompt(ctx context.Context, prompt string) error {
	return s.updateSetting(ctx, "arbiter retort prompt", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateArbiterRetortPrompt(prompt, now)
	})
}

// UpdatePlaybackVolume sets and persists the playback volume in [0,1].
func (s *Service) UpdatePlaybackVolume(ctx context.Context, volume float64) error {
	return s.updateSetting(ctx, "playback volume", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdatePlaybackVolume(volume, now)
	})
}

// UpdateTTSVoice sets and persists the trimmed TTS voice (empty = default).
func (s *Service) UpdateTTSVoice(ctx context.Context, voice string) error {
	return s.updateSetting(ctx, "tts voice", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateTTSVoice(voice, now)
	})
}

// UpdateBargeIn enables or disables voice barge-in during speaking.
func (s *Service) UpdateBargeIn(ctx context.Context, enabled bool) error {
	return s.updateSetting(ctx, "barge in", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateBargeIn(enabled, now)
	})
}

// UpdateNoiseSuppression enables or disables the preprocessor suppression.
func (s *Service) UpdateNoiseSuppression(ctx context.Context, enabled bool) error {
	return s.updateSetting(ctx, "noise suppression", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateNoiseSuppression(enabled, now)
	})
}

// UpdateNoiseSuppressionDb sets the suppression ceiling in dB (0..40).
func (s *Service) UpdateNoiseSuppressionDb(ctx context.Context, db int) error {
	return s.updateSetting(ctx, "noise suppression db", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateNoiseSuppressionDb(db, now)
	})
}

// UpdateMicSensitivityDb sets the speech-start sensitivity threshold in dBFS
// (-80..0).
func (s *Service) UpdateMicSensitivityDb(ctx context.Context, db int) error {
	return s.updateSetting(ctx, "microphone sensitivity db", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateMicSensitivityDb(db, now)
	})
}

// UpdateFragmentSilenceMs sets the silence before fragment recognition.
func (s *Service) UpdateFragmentSilenceMs(ctx context.Context, ms int) error {
	return s.updateSetting(ctx, "fragment silence ms", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateFragmentSilenceMs(ms, now)
	})
}

// UpdateSendSilenceMs sets the silence before automatic draft submission.
func (s *Service) UpdateSendSilenceMs(ctx context.Context, ms int) error {
	return s.updateSetting(ctx, "send silence ms", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateSendSilenceMs(ms, now)
	})
}

// UpdateTTSPhraseLimitRunes sets the TTS phrase split soft limit in runes (20..1000).
func (s *Service) UpdateTTSPhraseLimitRunes(ctx context.Context, runes int) error {
	return s.updateSetting(ctx, "tts phrase limit runes", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateTTSPhraseLimitRunes(runes, now)
	})
}

// UpdatePreserveThinking toggles replaying stored assistant reasoning to the
// model in conversation history.
func (s *Service) UpdatePreserveThinking(ctx context.Context, enabled bool) error {
	return s.updateSetting(ctx, "preserve thinking", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdatePreserveThinking(enabled, now)
	})
}

// UpdateMicrophoneEnabled toggles microphone capture.
func (s *Service) UpdateMicrophoneEnabled(ctx context.Context, enabled bool) error {
	return s.updateSetting(ctx, "microphone enabled", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateMicrophoneEnabled(enabled, now)
	})
}

// UpdateLilyVoiceEnabled toggles Lily's spoken replies.
func (s *Service) UpdateLilyVoiceEnabled(ctx context.Context, enabled bool) error {
	return s.updateSetting(ctx, "lily voice enabled", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateLilyVoiceEnabled(enabled, now)
	})
}

// UpdateAudioInputDevice sets and persists the capture device ID (empty =
// system default).
func (s *Service) UpdateAudioInputDevice(ctx context.Context, id string) error {
	return s.updateSetting(ctx, "audio input device", func(settings *domain.Settings, now time.Time) error {
		return settings.SelectAudioInputDevice(id, now)
	})
}

// UpdateAudioOutputDevice sets and persists the playback device ID (empty =
// system default).
func (s *Service) UpdateAudioOutputDevice(ctx context.Context, id string) error {
	return s.updateSetting(ctx, "audio output device", func(settings *domain.Settings, now time.Time) error {
		return settings.SelectAudioOutputDevice(id, now)
	})
}

// UpdateToolsEnabled toggles all offered tools globally.
func (s *Service) UpdateToolsEnabled(ctx context.Context, enabled bool) error {
	return s.updateSetting(ctx, "tools enabled", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateToolsEnabled(enabled, now)
	})
}

// SetMCPServerEnabled toggles one configured MCP server.
func (s *Service) SetMCPServerEnabled(ctx context.Context, id string, enabled bool) error {
	return s.updateSetting(ctx, "mcp server enabled", func(settings *domain.Settings, now time.Time) error {
		return settings.SetMCPServerEnabled(id, enabled, now)
	})
}

// SetMCPToolEnabled toggles one MCP tool by its unique tool id.
func (s *Service) SetMCPToolEnabled(ctx context.Context, toolID string, enabled bool) error {
	return s.updateSetting(ctx, "mcp tool enabled", func(settings *domain.Settings, now time.Time) error {
		return settings.SetMCPToolEnabled(toolID, enabled, now)
	})
}

// SetMCPTrust records the confirmed configuration fingerprint for a server.
func (s *Service) SetMCPTrust(ctx context.Context, id, fingerprint string) error {
	return s.updateSetting(ctx, "mcp trust", func(settings *domain.Settings, now time.Time) error {
		return settings.SetMCPTrust(id, fingerprint, now)
	})
}

// DeleteMCPTrust revokes stored trust for a server.
func (s *Service) DeleteMCPTrust(ctx context.Context, id string) error {
	return s.updateSetting(ctx, "mcp trust", func(settings *domain.Settings, now time.Time) error {
		return settings.DeleteMCPTrust(id, now)
	})
}

// ListInstructions returns the ordered instructions.
func (s *Service) ListInstructions(ctx context.Context) ([]domain.Instruction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return nil, err
	}
	return s.current.Instructions(), nil
}

// CreateInstruction appends one instruction and returns it.
func (s *Service) CreateInstruction(
	ctx context.Context,
	name, content string,
	enabled bool,
) (domain.Instruction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return domain.Instruction{}, err
	}
	id, err := newInstructionID()
	if err != nil {
		return domain.Instruction{}, err
	}
	updated := *s.current
	created, err := updated.CreateInstruction(id, name, content, enabled, s.clock())
	if err != nil {
		return domain.Instruction{}, err
	}
	if err := s.commitSettingsLocked(ctx, "create instruction", updated); err != nil {
		return domain.Instruction{}, err
	}
	return created, nil
}

// UpdateInstruction replaces an instruction by id.
func (s *Service) UpdateInstruction(
	ctx context.Context,
	id, name, content string,
	enabled bool,
) error {
	return s.updateSetting(ctx, "update instruction", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateInstruction(id, name, content, enabled, now)
	})
}

// DeleteInstruction removes an instruction by id.
func (s *Service) DeleteInstruction(ctx context.Context, id string) error {
	return s.updateSetting(ctx, "delete instruction", func(settings *domain.Settings, now time.Time) error {
		return settings.DeleteInstruction(id, now)
	})
}

// ReorderInstructions applies an exact permutation of instruction ids.
func (s *Service) ReorderInstructions(ctx context.Context, ids []string) error {
	return s.updateSetting(ctx, "reorder instructions", func(settings *domain.Settings, now time.Time) error {
		return settings.ReorderInstructions(ids, now)
	})
}

func newInstructionID() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("settings: new instruction id: %w", err)
	}
	return "ins_" + id.String(), nil
}

func (s *Service) updateSetting(
	ctx context.Context,
	name string,
	update func(settings *domain.Settings, now time.Time) error,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(ctx); err != nil {
		return err
	}
	updated := *s.current
	if err := update(&updated, s.clock()); err != nil {
		return err
	}
	return s.commitSettingsLocked(ctx, name, updated)
}

// commitSettingsLocked persists a copy and only then publishes it.
func (s *Service) commitSettingsLocked(ctx context.Context, name string, updated domain.Settings) error {
	if err := s.store.Save(ctx, updated); err != nil {
		return fmt.Errorf("settings: save %s: %w", name, err)
	}
	if s.current == nil || s.current.ToolsEnabled() != updated.ToolsEnabled() {
		s.toolsGeneration++
	}
	s.current = &updated
	s.drainEvents(s.current)
	s.publishPreferencesLocked()
	return nil
}

func (s *Service) requireProfileLocked(kind engines.EngineType, id engines.ProfileID) error {
	if _, ok := s.catalog.Get(kind, id); !ok {
		return fmt.Errorf("settings: %s profile %q: %w", kind, id, domain.ErrProfileNotFound)
	}
	return nil
}

// GetProfile returns the profile with the given type and id.
func (s *Service) GetProfile(
	ctx context.Context,
	kind engines.EngineType,
	id engines.ProfileID,
) (engines.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return engines.Profile{}, err
	}
	profile, ok := s.catalog.Get(kind, id)
	if !ok {
		return engines.Profile{}, fmt.Errorf("settings: %s profile %q: %w", kind, id, domain.ErrProfileNotFound)
	}
	return profile, nil
}

// ListProfiles returns copies of all configured profiles sorted by type and id.
func (s *Service) ListProfiles(ctx context.Context) ([]engines.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return nil, err
	}
	return s.catalog.Profiles(), nil
}

// ListEngines returns the registered engine descriptors for one kind.
func (s *Service) ListEngines(ctx context.Context, kind engines.EngineType) ([]engines.Descriptor, error) {
	if s.engines == nil {
		return []engines.Descriptor{}, nil
	}
	descriptors, err := s.engines.List(ctx, kind)
	if err != nil {
		return nil, fmt.Errorf("settings: list %s engines: %w", kind, err)
	}
	return descriptors, nil
}

// CreateProfile validates and adds a profile to the catalog.
func (s *Service) CreateProfile(ctx context.Context, p engines.Profile) (engines.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return engines.Profile{}, err
	}
	next := s.catalog.Clone()
	created, err := next.Add(p)
	if err != nil {
		return engines.Profile{}, fmt.Errorf("settings: create profile: %w", err)
	}
	if s.engines != nil {
		if err := s.engines.ValidateProfile(ctx, created); err != nil {
			return engines.Profile{}, fmt.Errorf("settings: create profile %q: %w", created.ID, err)
		}
	}
	if err := s.commitCatalogLocked(ctx, "create profile", next); err != nil {
		return engines.Profile{}, err
	}
	return created, nil
}

// UpdateProfile validates and replaces an existing profile by (type, id).
func (s *Service) UpdateProfile(ctx context.Context, p engines.Profile) (engines.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return engines.Profile{}, err
	}
	next := s.catalog.Clone()
	updated, err := next.Update(p)
	if err != nil {
		return engines.Profile{}, fmt.Errorf("settings: update profile: %w", err)
	}
	if s.engines != nil {
		if err := s.engines.ValidateProfile(ctx, updated); err != nil {
			return engines.Profile{}, fmt.Errorf("settings: update profile %q: %w", updated.ID, err)
		}
	}
	if err := s.commitCatalogLocked(ctx, "update profile", next); err != nil {
		return engines.Profile{}, err
	}
	return updated, nil
}

// DeleteProfile removes a profile unless current settings reference it.
func (s *Service) DeleteProfile(ctx context.Context, kind engines.EngineType, id engines.ProfileID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return err
	}
	if usages := s.profileUsagesLocked(kind, id); len(usages) > 0 {
		return &ProfileInUseError{Kind: kind, ID: id, UsedBy: usages}
	}
	next := s.catalog.Clone()
	if _, err := next.Delete(kind, id); err != nil {
		return fmt.Errorf("settings: delete profile: %w", err)
	}
	if err := s.commitCatalogLocked(ctx, "delete profile", next); err != nil {
		return err
	}
	// The detached 2 s keyring cleanup runs under s.mu on purpose: it keeps
	// delete before recreate of the same profile ordered, and is bounded.
	s.deleteProfileSecret(ctx, kind, id)
	return nil
}

func (s *Service) deleteProfileSecret(ctx context.Context, kind engines.EngineType, id engines.ProfileID) {
	if s.secrets == nil {
		return
	}
	ref := engines.SecretRefFor(kind, id)
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), secretCleanupTimeout)
	defer cancel()
	if err := s.secrets.Delete(cleanupCtx, ref); err != nil {
		s.logger.Warn(
			"settings: delete profile secret",
			"kind", kind,
			"profile", id,
			"ref", ref,
			"error", err,
		)
	}
}

func (s *Service) profileUsagesLocked(kind engines.EngineType, id engines.ProfileID) []ProfileUsage {
	usages := []ProfileUsage{}
	if id == "" {
		return usages
	}
	current := s.current
	switch kind {
	case engines.EngineLLM:
		if current.DefaultModel().LLMProfile == id {
			usages = append(usages, UsageDefaultModel)
		}
	case engines.EngineSTT:
		if current.STTProfile() == id {
			usages = append(usages, UsageSTTProfile)
		}
	case engines.EngineTTS:
		if current.TTSProfile() == id {
			usages = append(usages, UsageTTSProfile)
		}
	case engines.EngineDecision:
		if current.ArbiterProfile() == id {
			usages = append(usages, UsageArbiterProfile)
		}
	}
	return usages
}

func (s *Service) commitCatalogLocked(ctx context.Context, name string, next domain.ProfileCatalog) error {
	if err := s.profiles.Save(ctx, next); err != nil {
		return fmt.Errorf("settings: save %s: %w", name, err)
	}
	s.catalog = next
	return nil
}

// KeyringAvailable reports whether the keyring backend is reachable,
// independently of any profile or secret reference.
func (s *Service) KeyringAvailable(ctx context.Context) bool {
	if s.secrets == nil {
		return false
	}
	return s.secrets.KeyringAvailable(ctx)
}

// SecretStatus reports whether a secret reference resolves and from where,
// without exposing its value.
func (s *Service) SecretStatus(ctx context.Context, ref string) (ports.SecretStatus, error) {
	if s.secrets == nil {
		return ports.SecretStatus{}, fmt.Errorf("settings: secret status: %w", ports.ErrSecretStoreUnavailable)
	}
	status, err := s.secrets.Status(ctx, ref)
	if err != nil {
		return ports.SecretStatus{}, fmt.Errorf("settings: secret status %q: %w", ref, err)
	}
	return status, nil
}

// SetSecret stores a secret value in the keyring and returns its fresh status.
func (s *Service) SetSecret(ctx context.Context, ref, value string) (ports.SecretStatus, error) {
	if err := validateSecretRef(ref); err != nil {
		return ports.SecretStatus{}, fmt.Errorf("settings: set secret: %w", err)
	}
	if s.secrets == nil {
		return ports.SecretStatus{}, fmt.Errorf("settings: set secret %q: %w", ref, ports.ErrSecretStoreUnavailable)
	}
	if err := s.secrets.Set(ctx, ref, value); err != nil {
		return ports.SecretStatus{}, fmt.Errorf("settings: set secret %q: %w", ref, err)
	}
	return s.SecretStatus(ctx, ref)
}

// ClearSecret deletes a stored secret value and returns its fresh status.
func (s *Service) ClearSecret(ctx context.Context, ref string) (ports.SecretStatus, error) {
	if err := validateSecretRef(ref); err != nil {
		return ports.SecretStatus{}, fmt.Errorf("settings: clear secret: %w", err)
	}
	if s.secrets == nil {
		return ports.SecretStatus{}, fmt.Errorf("settings: clear secret %q: %w", ref, ports.ErrSecretStoreUnavailable)
	}
	if err := s.secrets.Delete(ctx, ref); err != nil {
		return ports.SecretStatus{}, fmt.Errorf("settings: clear secret %q: %w", ref, err)
	}
	return s.SecretStatus(ctx, ref)
}

func validateSecretRef(ref string) error {
	if strings.TrimSpace(ref) == "" {
		return fmt.Errorf("%w: empty ref", domain.ErrInvalidSecretRef)
	}
	return nil
}

func (s *Service) drainEvents(settings *domain.Settings) {
	for range settings.PullEvents() {
	}
}
