package bootstrap

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voiceprefs"
)

type fakeVoiceReconciler struct {
	mu    sync.Mutex
	calls int
	ctx   context.Context
}

func (r *fakeVoiceReconciler) ApplyVoicePreferences(ctx context.Context) error {
	r.mu.Lock()
	r.calls++
	r.ctx = ctx
	r.mu.Unlock()
	return nil
}

func TestOptionalVoiceReconcilerSkipsMissingAndTypedNil(t *testing.T) {
	require.Nil(t, optionalVoiceReconciler(nil))
	require.Nil(t, optionalVoiceReconciler((*fakeVoiceReconciler)(nil)))
	require.Nil(t, optionalVoiceReconciler(&voiceapp.UnavailableBackend{}))

	reconciler := &fakeVoiceReconciler{}
	got := optionalVoiceReconciler(reconciler)
	require.NotNil(t, got)
	require.Implements(t, (*voiceprefs.Reconciler)(nil), got)

	var nilBackend ui.VoiceBackend = (*voiceapp.Service)(nil)
	require.Nil(t, optionalVoiceReconciler(nilBackend))
}

func TestSettingsServiceVoicePreferenceReconcileWiring(t *testing.T) {
	ctx := context.Background()
	store := &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())}
	settingsSvc := settingsapp.New(
		store,
		&fakeProfileStore{catalog: baseBootstrapCatalog(t)},
		&fakeEngineCatalog{},
		&fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
	require.NoError(t, settingsSvc.Load(ctx))

	reconciler := &fakeVoiceReconciler{}
	coordinator := voiceprefs.New(
		settingsSvc,
		optionalVoiceReconciler(reconciler),
		discardLogger(),
	)
	service := ui.NewSettingsService(ui.WithVoicePreferenceWriter(settingsSvc, coordinator))

	require.NoError(t, service.UpdateMicrophoneEnabled(false))
	require.NoError(t, service.UpdateLilyVoiceEnabled(false))

	current, err := settingsSvc.Get(ctx)
	require.NoError(t, err)
	require.False(t, current.MicrophoneEnabled())
	require.False(t, current.LilyVoiceEnabled())
	reconciler.mu.Lock()
	defer reconciler.mu.Unlock()
	require.Equal(t, 2, reconciler.calls)
	require.Equal(t, ctx, reconciler.ctx)
}
