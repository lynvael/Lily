package ui

import "context"

// VoicePreferenceWriter is the structural writer for the two voice capability
// switches.
type VoicePreferenceWriter interface {
	UpdateMicrophoneEnabled(ctx context.Context, enabled bool) error
	UpdateLilyVoiceEnabled(ctx context.Context, enabled bool) error
}

type voiceSettingsBackend struct {
	SettingsBackend
	writer VoicePreferenceWriter
}

// WithVoicePreferenceWriter wraps base SettingsBackend so only the two voice
// capability writes delegate to writer; all other methods stay on base.
func WithVoicePreferenceWriter(
	base SettingsBackend,
	writer VoicePreferenceWriter,
) SettingsBackend {
	if writer == nil {
		return base
	}
	return &voiceSettingsBackend{SettingsBackend: base, writer: writer}
}

func (b *voiceSettingsBackend) UpdateMicrophoneEnabled(ctx context.Context, enabled bool) error {
	return b.writer.UpdateMicrophoneEnabled(ctx, enabled)
}

func (b *voiceSettingsBackend) UpdateLilyVoiceEnabled(ctx context.Context, enabled bool) error {
	return b.writer.UpdateLilyVoiceEnabled(ctx, enabled)
}
