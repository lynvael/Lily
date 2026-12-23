// Package app implements settings use cases: load, validate, update and save.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/settings/ports"
)

// ProfileLookup verifies that an engine profile exists in the configuration.
// A nil lookup disables the existence check.
type ProfileLookup func(ctx context.Context, kind engines.EngineType, id engines.ProfileID) error

// Option configures a Service.
type Option func(*Service)

func WithLogger(logger *slog.Logger) Option {
	return func(s *Service) { s.logger = logger }
}

func WithProfileLookup(lookup ProfileLookup) Option {
	return func(s *Service) { s.lookup = lookup }
}

// Service loads settings lazily, validates changes and persists them.
type Service struct {
	mu       sync.Mutex
	store    ports.SettingsStore
	logger   *slog.Logger
	lookup   ProfileLookup
	settings *domain.Settings
}

func New(store ports.SettingsStore, opts ...Option) *Service {
	s := &Service{store: store, logger: slog.Default()}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Get returns the current settings, loading them from the store on first use.
func (s *Service) Get(ctx context.Context) (domain.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settings != nil {
		return *s.settings, nil
	}
	loaded, err := s.store.Load(ctx)
	if err != nil {
		return domain.Settings{}, fmt.Errorf("settings: load: %w", err)
	}
	s.settings = &loaded
	return loaded, nil
}

func (s *Service) UpdateDefaultModel(ctx context.Context, p convdomain.ModelProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	settings, err := s.ensureLoaded(ctx)
	if err != nil {
		return err
	}
	if err := s.checkProfile(ctx, engines.EngineLLM, p.LLMProfile); err != nil {
		return err
	}
	updated := *settings
	if err := updated.UpdateDefaultModel(p, time.Now()); err != nil {
		return err
	}
	return s.commit(ctx, "default model", updated)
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

	settings, err := s.ensureLoaded(ctx)
	if err != nil {
		return err
	}
	if err := s.checkProfile(ctx, kind, id); err != nil {
		return err
	}
	updated := *settings
	switch kind {
	case engines.EngineSTT:
		if err := updated.SelectSTTProfile(id, time.Now()); err != nil {
			return err
		}
	case engines.EngineTTS:
		if err := updated.SelectTTSProfile(id, time.Now()); err != nil {
			return err
		}
	}
	return s.commit(ctx, fmt.Sprintf("%s profile", kind), updated)
}

// UpdatePlaybackVolume sets and persists the playback volume in [0,1].
func (s *Service) UpdatePlaybackVolume(ctx context.Context, volume float64) error {
	return s.updateVoiceSetting(ctx, "playback volume", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdatePlaybackVolume(volume, now)
	})
}

// UpdateTTSVoice sets and persists the trimmed TTS voice (empty = default).
func (s *Service) UpdateTTSVoice(ctx context.Context, voice string) error {
	return s.updateVoiceSetting(ctx, "tts voice", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateTTSVoice(voice, now)
	})
}

// UpdateBargeIn enables or disables voice barge-in during speaking.
func (s *Service) UpdateBargeIn(ctx context.Context, enabled bool) error {
	return s.updateVoiceSetting(ctx, "barge in", func(settings *domain.Settings, now time.Time) error {
		return settings.UpdateBargeIn(enabled, now)
	})
}

func (s *Service) updateVoiceSetting(
	ctx context.Context,
	name string,
	update func(settings *domain.Settings, now time.Time) error,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	settings, err := s.ensureLoaded(ctx)
	if err != nil {
		return err
	}
	updated := *settings
	if err := update(&updated, time.Now()); err != nil {
		return err
	}
	return s.commit(ctx, name, updated)
}

// commit persists a copy and only then publishes it as the service state.
func (s *Service) commit(ctx context.Context, name string, updated domain.Settings) error {
	if err := s.store.Save(ctx, updated); err != nil {
		return fmt.Errorf("settings: save %s: %w", name, err)
	}
	*s.settings = updated
	s.drainEvents(s.settings)
	return nil
}

func (s *Service) ensureLoaded(ctx context.Context) (*domain.Settings, error) {
	if s.settings != nil {
		return s.settings, nil
	}
	loaded, err := s.store.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("settings: load: %w", err)
	}
	s.settings = &loaded
	return s.settings, nil
}

func (s *Service) checkProfile(ctx context.Context, kind engines.EngineType, id engines.ProfileID) error {
	if s.lookup == nil || id == "" {
		return nil
	}
	if err := s.lookup(ctx, kind, id); err != nil {
		return fmt.Errorf("settings: profile %q: %w", id, err)
	}
	return nil
}

func (s *Service) drainEvents(settings *domain.Settings) {
	for range settings.PullEvents() {
	}
}
