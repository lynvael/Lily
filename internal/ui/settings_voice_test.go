package ui_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/ui"
)

type recordingVoicePreferenceWriter struct {
	microphone []bool
	lilyVoice  []bool
	err        error
}

func (w *recordingVoicePreferenceWriter) UpdateMicrophoneEnabled(
	_ context.Context,
	enabled bool,
) error {
	if w.err != nil {
		return w.err
	}
	w.microphone = append(w.microphone, enabled)
	return nil
}

func (w *recordingVoicePreferenceWriter) UpdateLilyVoiceEnabled(
	_ context.Context,
	enabled bool,
) error {
	if w.err != nil {
		return w.err
	}
	w.lilyVoice = append(w.lilyVoice, enabled)
	return nil
}

func TestVoiceSettingsDecoratorDelegatesTwoWritesToWriter(t *testing.T) {
	base := &fakeSettingsBackend{}
	writer := &recordingVoicePreferenceWriter{}
	wrapped := ui.WithVoicePreferenceWriter(base, writer)

	require.NoError(t, wrapped.UpdateMicrophoneEnabled(context.Background(), false))
	require.NoError(t, wrapped.UpdateLilyVoiceEnabled(context.Background(), true))
	require.Equal(t, []bool{false}, writer.microphone)
	require.Equal(t, []bool{true}, writer.lilyVoice)
	require.Empty(t, base.microphones)
	require.Empty(t, base.lilyVoices)

	require.NoError(t, wrapped.UpdateBargeIn(context.Background(), false))
	require.Equal(t, []bool{false}, base.bargeIns)
	_, err := wrapped.Get(context.Background())
	require.NoError(t, err)
}

func TestVoiceSettingsDecoratorReturnsWriteErrorsAndLeavesOtherMethods(t *testing.T) {
	boom := errors.New("write failed")
	base := &fakeSettingsBackend{}
	writer := &recordingVoicePreferenceWriter{err: boom}
	wrapped := ui.WithVoicePreferenceWriter(base, writer)

	require.ErrorIs(t, wrapped.UpdateMicrophoneEnabled(context.Background(), true), boom)
	require.ErrorIs(t, wrapped.UpdateLilyVoiceEnabled(context.Background(), true), boom)

	require.Equal(t, base, ui.WithVoicePreferenceWriter(base, nil))
}
