package app

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const preferenceReadTimeout = 2 * time.Second

func (s *Service) readMicrophoneEnabled() (bool, error) {
	readCtx, cancel := context.WithTimeout(s.ctx, preferenceReadTimeout)
	defer cancel()
	enabled, err := s.deps.Preferences.MicrophoneEnabled(readCtx)
	if err != nil {
		return false, err
	}
	return enabled, nil
}

func (s *Service) readLilyVoiceEnabled() (bool, error) {
	readCtx, cancel := context.WithTimeout(s.ctx, preferenceReadTimeout)
	defer cancel()
	enabled, err := s.deps.Preferences.LilyVoiceEnabled(readCtx)
	if err != nil {
		return false, err
	}
	return enabled, nil
}

func (s *Service) requireMicrophoneEnabled() error {
	enabled, err := s.readMicrophoneEnabled()
	if err != nil {
		s.logger.Warn("voice: read microphone preference, failing closed", "error", err)
		return fmt.Errorf("%w: %w", ErrMicrophoneDisabled, err)
	}
	if !enabled {
		return ErrMicrophoneDisabled
	}
	return nil
}

func (s *Service) lilyVoiceEnabled() bool {
	enabled, err := s.readLilyVoiceEnabled()
	if err != nil {
		s.logger.Warn("voice: read lily voice preference, suppressing speech", "error", err)
		return false
	}
	return enabled
}

// ApplyVoicePreferences reconciles the committed settings capability switches
// at runtime. Both preferences are read; read errors fail closed while the
// reconciliation error is still returned.
func (s *Service) ApplyVoicePreferences(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	result := make(chan error, 1)
	if !s.post(ctx, func() { result <- s.applyVoicePreferencesLocked() }) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return ErrStopped
	}
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-s.stopped:
		return ErrStopped
	}
}

func (s *Service) applyVoicePreferencesLocked() error {
	if s.stopping {
		return ErrStopped
	}
	var errs []error
	microphoneEnabled, micErr := s.readMicrophoneEnabled()
	if micErr != nil {
		errs = append(errs, fmt.Errorf("voice: reconcile microphone preference: %w", micErr))
	}
	if micErr != nil || !microphoneEnabled {
		s.reconcileMicrophoneDisabled()
	}
	lilyVoiceEnabled, lilyErr := s.readLilyVoiceEnabled()
	if lilyErr != nil {
		errs = append(errs, fmt.Errorf("voice: reconcile lily voice preference: %w", lilyErr))
	}
	if lilyErr != nil || !lilyVoiceEnabled {
		if s.turn != nil && !s.turn.speechSuppressed {
			s.suppressTurnPlayback(s.turn)
		}
	}
	return errors.Join(errs...)
}

func (s *Service) reconcileMicrophoneDisabled() {
	s.intentSeq++
	s.supersedePendingOpen()
	if s.monitor != nil {
		s.stopMonitor(true)
	}
	if s.session.MicEnabled() || s.capture != nil {
		s.disableMic("")
	}
}
