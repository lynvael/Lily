package domain_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
)

func TestDraftConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     domain.DraftConfig
		wantErr bool
	}{
		{name: "valid", cfg: domain.DraftConfig{FragmentSilenceMs: 200, SendSilenceMs: 2500}},
		{name: "fragment zero", cfg: domain.DraftConfig{FragmentSilenceMs: 0, SendSilenceMs: 2500}, wantErr: true},
		{name: "send zero", cfg: domain.DraftConfig{FragmentSilenceMs: 200, SendSilenceMs: 0}, wantErr: true},
		{name: "send below fragment", cfg: domain.DraftConfig{FragmentSilenceMs: 500, SendSilenceMs: 400}, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.wantErr {
				require.ErrorIs(t, err, domain.ErrInvalidDraftConfig)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestDraftLifecycleCountdownAndStatus(t *testing.T) {
	var d domain.Draft
	require.Equal(t, domain.DraftIdle, d.Snapshot().Status)
	require.False(t, d.Active())

	cfg := domain.DraftConfig{FragmentSilenceMs: 200, SendSilenceMs: 2500}
	d.StartSpeech(cfg)
	snap := d.Snapshot()
	require.Equal(t, domain.DraftCapturing, snap.Status)
	require.Equal(t, int64(2500), snap.CountdownMs)
	require.True(t, snap.AutoSend)
	require.True(t, d.Active())
	initialVersion := snap.Version

	// Continued speech at zero quiet time does not emit a new version.
	d.SpeechFrame()
	require.Equal(t, initialVersion, d.Version())

	// A new config does not change an active draft's frozen delays.
	d.StartSpeech(domain.DraftConfig{FragmentSilenceMs: 100, SendSilenceMs: 500})
	require.Equal(t, int64(2500), d.Snapshot().CountdownMs)

	// 78 full 32 ms frames = 2496 ms: still capturing with 4 ms remaining.
	for range 78 {
		require.False(t, d.SilenceFrame(512))
	}
	snap = d.Snapshot()
	require.Equal(t, domain.DraftCapturing, snap.Status)
	require.Equal(t, int64(4), snap.CountdownMs)
	require.Equal(t, domain.DraftCapturing, snap.Status)
	require.NotEqual(t, int64(0), snap.CountdownMs)

	// The next frame crosses the deadline: transcribing with countdown 0, even
	// before any fragment is queued.
	require.True(t, d.SilenceFrame(512))
	snap = d.Snapshot()
	require.Equal(t, domain.DraftTranscribing, snap.Status)
	require.Zero(t, snap.CountdownMs)
	require.True(t, snap.AutoSend)
	require.Zero(t, snap.PendingFragments)

	// Silence after the deadline does not churn the version.
	version := d.Version()
	require.False(t, d.SilenceFrame(512))
	require.Equal(t, version, d.Version())

	// Renewed speech resets the deadline and revision while preserving text.
	require.True(t, d.QueueFragment())
	d.CompleteFragment("  hello  ")
	require.Equal(t, "hello", d.Text())
	require.True(t, d.QueueFragment())
	d.CompleteFragment("world")
	require.Equal(t, "hello world", d.Text())
	revision := d.Revision()
	d.StartSpeech(cfg)
	require.Greater(t, d.Revision(), revision)
	snap = d.Snapshot()
	require.Equal(t, domain.DraftCapturing, snap.Status)
	require.Equal(t, int64(2500), snap.CountdownMs)
	require.Equal(t, "hello world", snap.Text)
	require.Zero(t, snap.PendingFragments)
}

func TestDraftRecoveryDrainAndDismiss(t *testing.T) {
	var d domain.Draft
	cfg := domain.DraftConfig{FragmentSilenceMs: 200, SendSilenceMs: 2500}
	d.StartSpeech(cfg)
	require.True(t, d.QueueFragment())
	require.True(t, d.QueueFragment())
	require.Equal(t, 2, d.Snapshot().PendingFragments)

	// Active drafts reject dismissal.
	_, err := d.DismissRecoverable()
	require.ErrorIs(t, err, domain.ErrDraftActive)

	d.FailFragment("transcription failed")
	snap := d.Snapshot()
	require.Equal(t, domain.DraftRecoverable, snap.Status)
	require.True(t, snap.Recoverable)
	require.False(t, snap.AutoSend)
	require.Equal(t, 1, snap.PendingFragments)
	require.Equal(t, "transcription failed", snap.Error)

	// A draining recoverable draft rejects early dismissal.
	_, err = d.DismissRecoverable()
	require.ErrorIs(t, err, domain.ErrDraftDraining)
	require.Equal(t, domain.DraftRecoverable, d.Snapshot().Status)

	d.CompleteFragment("kept")
	snap = d.Snapshot()
	require.Zero(t, snap.PendingFragments)
	require.Equal(t, "kept", snap.Text)
	require.Equal(t, domain.DraftRecoverable, snap.Status)

	version := d.Version()
	changed, err := d.DismissRecoverable()
	require.NoError(t, err)
	require.True(t, changed)
	snap = d.Snapshot()
	require.Equal(t, domain.DraftIdle, snap.Status)
	require.Empty(t, snap.Text)
	require.Greater(t, snap.Version, version)
	require.False(t, d.Active())

	changed, err = d.DismissRecoverable()
	require.NoError(t, err)
	require.False(t, changed)
}

func TestDraftRepeatedRecoverableStages(t *testing.T) {
	var d domain.Draft
	d.StartSpeech(domain.DraftConfig{FragmentSilenceMs: 200, SendSilenceMs: 2500})
	d.DisableAutoSend("")
	first := d.Version()
	d.DisableAutoSend("transcription failed")
	snap := d.Snapshot()
	require.Equal(t, "transcription failed", snap.Error)
	require.Greater(t, snap.Version, first)
	d.DisableAutoSend("ignored")
	require.Equal(t, snap.Version, d.Version())

	require.True(t, d.QueueFragment())
	d.FailFragment("too many fragments")
	snap = d.Snapshot()
	require.Equal(t, "transcription failed", snap.Error)
	require.Zero(t, snap.PendingFragments)
	require.True(t, snap.Recoverable)
}
