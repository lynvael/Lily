package bootstrap

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	enginecatalog "github.com/lynvael/Lily/internal/bootstrap/internal/enginecatalog"
	"github.com/lynvael/Lily/internal/engines"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
)

type fakeSettingsStore struct {
	settings settingsdomain.Settings
	err      error
}

func (f *fakeSettingsStore) Load(context.Context) (settingsdomain.Settings, error) {
	if f.err != nil {
		return settingsdomain.Settings{}, f.err
	}
	return f.settings, nil
}

func (f *fakeSettingsStore) Save(context.Context, settingsdomain.Settings) error {
	return nil
}

type fakeProfileStore struct {
	catalog settingsdomain.ProfileCatalog
	saved   int
}

func (f *fakeProfileStore) Load(context.Context) (settingsdomain.ProfileCatalog, error) {
	return f.catalog, nil
}

func (f *fakeProfileStore) Save(_ context.Context, catalog settingsdomain.ProfileCatalog) error {
	f.saved++
	f.catalog = catalog
	return nil
}

type fakeEngineCatalog struct {
	list        map[engines.EngineType][]engines.Descriptor
	listErr     error
	validateErr error
}

func (f *fakeEngineCatalog) List(
	_ context.Context,
	kind engines.EngineType,
) ([]engines.Descriptor, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.list[kind], nil
}

func (f *fakeEngineCatalog) ValidateProfile(context.Context, engines.Profile) error {
	return f.validateErr
}

type fakeSecretStore struct {
	err              error
	keyringAvailable bool
}

func (f *fakeSecretStore) Status(context.Context, string) (settingsports.SecretStatus, error) {
	return settingsports.SecretStatus{Source: settingsports.SecretSourceNone}, f.err
}

func (f *fakeSecretStore) KeyringAvailable(context.Context) bool { return f.keyringAvailable }

func (f *fakeSecretStore) Set(context.Context, string, string) error { return f.err }

func (f *fakeSecretStore) Delete(context.Context, string) error { return f.err }

func baseBootstrapCatalog(t *testing.T) settingsdomain.ProfileCatalog {
	t.Helper()
	catalog := settingsdomain.NewProfileCatalog()
	profiles := []engines.Profile{
		{
			ID:       "openai-main",
			Engine:   "openai",
			Type:     engines.EngineLLM,
			Endpoint: "https://api.example.com/v1",
			Model:    "gpt-x",
			Params:   json.RawMessage(`{}`),
		},
		{
			ID:       "stt-1",
			Engine:   "openai",
			Type:     engines.EngineSTT,
			Endpoint: "https://stt.example.com/v1",
			Model:    "whisper",
		},
		{
			ID:       "tts-1",
			Engine:   "openai",
			Type:     engines.EngineTTS,
			Endpoint: "https://tts.example.com/v1",
			Model:    "tts-1",
		},
		{
			ID:       "decision-1",
			Engine:   "decisions",
			Type:     engines.EngineDecision,
			Endpoint: "http://127.0.0.1:8088",
			Model:    "jev-1",
			Params:   json.RawMessage(`{"confidence_threshold":0.5}`),
		},
	}
	for _, profile := range profiles {
		_, err := catalog.Add(profile)
		require.NoError(t, err)
	}
	return catalog
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestSettingsService(t *testing.T, store *fakeSettingsStore) *settingsapp.Service {
	t.Helper()
	return settingsapp.New(
		store,
		&fakeProfileStore{catalog: baseBootstrapCatalog(t)},
		&fakeEngineCatalog{},
		&fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
}

func newTestEngineCatalog(t *testing.T) (*enginecatalog.Catalog, settingsdomain.ProfileCatalog) {
	t.Helper()
	llmRegistry, err := newLLMRegistry()
	require.NoError(t, err)
	sttRegistry, err := newSTTRegistry()
	require.NoError(t, err)
	ttsRegistry, err := newTTSRegistry()
	require.NoError(t, err)
	decisionRegistry, err := newDecisionRegistry()
	require.NoError(t, err)
	return enginecatalog.New(llmRegistry, sttRegistry, ttsRegistry, decisionRegistry), baseBootstrapCatalog(t)
}

func TestSettingsSelectArbiterProfileWithEngineCatalog(t *testing.T) {
	catalog, profiles := newTestEngineCatalog(t)
	store := &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())}
	profileStore := &fakeProfileStore{catalog: profiles}
	svc := settingsapp.New(store, profileStore, catalog, &fakeSecretStore{}, settingsapp.WithLogger(discardLogger()))
	ctx := context.Background()
	require.NoError(t, svc.Load(ctx))

	require.NoError(t, svc.SelectArbiterProfile(ctx, "decision-1"))
	settings, err := svc.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("decision-1"), settings.ArbiterProfile())

	err = svc.SelectArbiterProfile(ctx, "openai-main")
	require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)

	created, err := svc.CreateProfile(ctx, engines.Profile{
		ID:       "decision-2",
		Engine:   "decisions",
		Type:     engines.EngineDecision,
		Endpoint: "https://router.example.com/v1/",
		Model:    "jev-2",
		Params:   json.RawMessage(`{"confidence_threshold":0.7}`),
	})
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("decision-2"), created.ID)
	require.Positive(t, profileStore.saved)

	_, err = svc.CreateProfile(ctx, engines.Profile{
		ID:     "decision-bad",
		Engine: "decisions",
		Type:   engines.EngineDecision,
		Model:  "jev-2",
	})
	require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
}

func TestArbiterDefaultPromptsAvailable(t *testing.T) {
	require.NotEmpty(t, lilydomain.DefaultDecisionSystemPrompt)
	require.NotEmpty(t, lilydomain.DefaultRetortPrompt)
}
