// Package voiceprefs coordinates committed voice capability writes with
// runtime reconciliation.
package voiceprefs

import (
	"context"
	"log/slog"
)

// Writer is the narrow settings write surface for the two voice capability
// switches.
type Writer interface {
	UpdateMicrophoneEnabled(ctx context.Context, enabled bool) error
	UpdateLilyVoiceEnabled(ctx context.Context, enabled bool) error
}

// Reconciler applies committed voice preferences at runtime.
type Reconciler interface {
	ApplyVoicePreferences(ctx context.Context) error
}

// Coordinator reconciles voice preferences synchronously after a successful
// capability write.
type Coordinator struct {
	writer     Writer
	reconciler Reconciler
	logger     *slog.Logger
}

// New creates the voice preference coordinator. A nil reconciler disables
// reconciliation.
func New(writer Writer, reconciler Reconciler, logger *slog.Logger) *Coordinator {
	if logger == nil {
		logger = slog.Default()
	}
	return &Coordinator{writer: writer, reconciler: reconciler, logger: logger}
}

func (c *Coordinator) UpdateMicrophoneEnabled(ctx context.Context, enabled bool) error {
	if err := c.writer.UpdateMicrophoneEnabled(ctx, enabled); err != nil {
		return err
	}
	c.reconcile(ctx, "microphoneEnabled")
	return nil
}

func (c *Coordinator) UpdateLilyVoiceEnabled(ctx context.Context, enabled bool) error {
	if err := c.writer.UpdateLilyVoiceEnabled(ctx, enabled); err != nil {
		return err
	}
	c.reconcile(ctx, "lilyVoiceEnabled")
	return nil
}

func (c *Coordinator) reconcile(ctx context.Context, field string) {
	if c.reconciler == nil {
		return
	}
	if err := c.reconciler.ApplyVoicePreferences(ctx); err != nil {
		c.logger.Warn("bootstrap: reconcile voice preferences", "field", field, "error", err)
	}
}
