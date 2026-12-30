package lily

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type testSettingsStore struct {
	settings settingsdomain.Settings
}

func (s *testSettingsStore) Load(context.Context) (settingsdomain.Settings, error) {
	return s.settings, nil
}

func (s *testSettingsStore) Save(context.Context, settingsdomain.Settings) error { return nil }

type emptyProfileStore struct{}

func (emptyProfileStore) Load(context.Context) (settingsdomain.ProfileCatalog, error) {
	return settingsdomain.NewProfileCatalog(), nil
}

func (emptyProfileStore) Save(context.Context, settingsdomain.ProfileCatalog) error { return nil }

type emptyEngineCatalog struct{}

func (emptyEngineCatalog) List(context.Context, engines.EngineType) ([]engines.Descriptor, error) {
	return nil, nil
}

func (emptyEngineCatalog) ValidateProfile(context.Context, engines.Profile) error { return nil }

type emptySecretStore struct{}

func (emptySecretStore) Status(context.Context, string) (settingsports.SecretStatus, error) {
	return settingsports.SecretStatus{Source: settingsports.SecretSourceNone}, nil
}

func (emptySecretStore) KeyringAvailable(context.Context) bool     { return false }
func (emptySecretStore) Set(context.Context, string, string) error { return nil }
func (emptySecretStore) Delete(context.Context, string) error      { return nil }

func testSettingsService(t *testing.T, settings settingsdomain.Settings) *settingsapp.Service {
	t.Helper()
	svc := settingsapp.New(
		&testSettingsStore{settings: settings},
		emptyProfileStore{},
		emptyEngineCatalog{},
		emptySecretStore{},
		settingsapp.WithLogger(slog.New(slog.DiscardHandler)),
	)
	return svc
}

func TestSystemInstructionsSnapshotAndFallback(t *testing.T) {
	base, err := settingsdomain.RestoreAgentConfig(settingsdomain.NewSettings(time.Now()), settingsdomain.AgentConfig{
		ToolsEnabled: true,
		Instructions: []settingsdomain.Instruction{
			{ID: "ins_1", Name: "First", Content: "One.", Enabled: true},
			{ID: "ins_2", Name: "Second", Content: "Two.", Enabled: false},
			{ID: "ins_3", Name: "Third", Content: "Three.", Enabled: true},
		},
	})
	require.NoError(t, err)
	settingsSvc := testSettingsService(t, base)
	provider := NewSystemInstructions(settingsSvc)

	// Before the first load the provider falls back to a loaded read.
	got, err := provider.SystemInstructions(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{"One.", "Three."}, got)

	require.NoError(t, settingsSvc.UpdateInstruction(context.Background(), "ins_2", "Second", "Two.", true))
	got, err = provider.SystemInstructions(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{"One.", "Two.", "Three."}, got)
}

func TestHistoryWithoutConversationService(t *testing.T) {
	_, err := NewHistory(nil).Messages(context.Background(), 12)
	require.ErrorContains(t, err, "bootstrap: lily history: no conversation service")
}

type foreignPreparation struct{}

func (foreignPreparation) Configured() bool { return false }

func TestInterruptionRejectsForeignPreparation(t *testing.T) {
	adapter := NewInterruption(nil)
	result := adapter.Resolve(
		context.Background(),
		foreignPreparation{},
		voiceports.InterruptionInput{UserPhrase: "wait"},
	)
	require.ErrorIs(t, result.Err, lilyapp.ErrInvalidInput)
	require.True(t, result.Failed)
	require.Equal(t, voiceports.ArbiterYield, result.Decision)
	require.Equal(t, "provider_error", result.Fallback)
}
