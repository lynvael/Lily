package domain_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

func TestSettingsDictationDelaysDefaultsLegacyAndValidation(t *testing.T) {
	fresh := settingsdomain.NewSettings(testNow)
	require.Equal(t, 200, fresh.FragmentSilenceMs())
	require.Equal(t, 2500, fresh.SendSilenceMs())

	now := testNow
	require.NoError(t, fresh.UpdateFragmentSilenceMs(150, now))
	require.NoError(t, fresh.UpdateSendSilenceMs(1500, now))
	require.Equal(t, 150, fresh.FragmentSilenceMs())
	require.Equal(t, 1500, fresh.SendSilenceMs())

	restored, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel:        validProfile(),
		PlaybackVolume:      1,
		BargeIn:             true,
		MicrophoneEnabled:   true,
		LilyVoiceEnabled:    true,
		NoiseSuppression:    true,
		NoiseSuppressionDb:  15,
		MicSensitivityDb:    -50,
		FragmentSilenceMs:   150,
		SendSilenceMs:       1500,
		TTSPhraseLimitRunes: 120,
		PreserveThinking:    true,
		UpdatedAt:           now,
	})
	require.NoError(t, err)
	require.Equal(t, 150, restored.FragmentSilenceMs())
	require.Equal(t, 1500, restored.SendSilenceMs())

	tests := []struct {
		name    string
		update  func(*settingsdomain.Settings) error
		wantErr error
	}{
		{
			name: "fragment zero",
			update: func(s *settingsdomain.Settings) error {
				return s.UpdateFragmentSilenceMs(0, now)
			},
			wantErr: settingsdomain.ErrInvalidFragmentSilenceMs,
		},
		{
			name: "fragment above max",
			update: func(s *settingsdomain.Settings) error {
				return s.UpdateFragmentSilenceMs(settingsdomain.MaxFragmentSilenceMs+1, now)
			},
			wantErr: settingsdomain.ErrInvalidFragmentSilenceMs,
		},
		{
			name: "fragment above current send",
			update: func(s *settingsdomain.Settings) error {
				return s.UpdateFragmentSilenceMs(3000, now)
			},
			wantErr: settingsdomain.ErrInvalidFragmentSilenceMs,
		},
		{
			name: "send zero",
			update: func(s *settingsdomain.Settings) error {
				return s.UpdateSendSilenceMs(0, now)
			},
			wantErr: settingsdomain.ErrInvalidSendSilenceMs,
		},
		{
			name: "send above max",
			update: func(s *settingsdomain.Settings) error {
				return s.UpdateSendSilenceMs(settingsdomain.MaxSendSilenceMs+1, now)
			},
			wantErr: settingsdomain.ErrInvalidSendSilenceMs,
		},
		{
			name: "send below current fragment",
			update: func(s *settingsdomain.Settings) error {
				return s.UpdateSendSilenceMs(100, now)
			},
			wantErr: settingsdomain.ErrInvalidSendSilenceMs,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			current := settingsdomain.NewSettings(testNow)
			err := tc.update(&current)
			require.ErrorIs(t, err, tc.wantErr)
			require.Equal(t, 200, current.FragmentSilenceMs())
			require.Equal(t, 2500, current.SendSilenceMs())
		})
	}

	t.Run("restore rejects send below fragment", func(t *testing.T) {
		_, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
			DefaultModel:        validProfile(),
			PlaybackVolume:      1,
			BargeIn:             true,
			MicrophoneEnabled:   true,
			LilyVoiceEnabled:    true,
			NoiseSuppression:    true,
			NoiseSuppressionDb:  15,
			MicSensitivityDb:    -50,
			FragmentSilenceMs:   500,
			SendSilenceMs:       400,
			TTSPhraseLimitRunes: 120,
			PreserveThinking:    true,
			UpdatedAt:           now,
		})
		require.ErrorIs(t, err, settingsdomain.ErrInvalidSendSilenceMs)
	})
}
