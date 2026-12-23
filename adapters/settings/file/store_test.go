package file_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	fileadapter "github.com/lynvael/Lily/adapters/settings/file"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

func testStore(t *testing.T) (*fileadapter.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	return fileadapter.New(path), path
}

func sampleSettings(t *testing.T, now time.Time) settingsdomain.Settings {
	seed := int64(42)
	settings, err := settingsdomain.RestoreSettings(
		convdomain.ModelProfile{
			LLMProfile:   engines.ProfileID("openai-main"),
			SystemPrompt: "You are Lily.",
			Params: convdomain.GenerationParams{
				Temperature: 0.7,
				TopP:        1,
				MaxTokens:   2048,
				Stop:        []string{"END"},
				Seed:        &seed,
			},
		},
		"stt-1",
		"tts-1",
		now,
	)
	require.NoError(t, err)
	return settings
}

func TestStoreLoadMissingFile(t *testing.T) {
	store, path := testStore(t)
	settings, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Empty(t, settings.DefaultModel().LLMProfile)

	_, err = os.Stat(path)
	require.True(t, os.IsNotExist(err))
}

func TestStoreSaveLoadRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	store, path := testStore(t)

	require.NoError(t, store.Save(context.Background(), sampleSettings(t, now)))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("openai-main"), loaded.DefaultModel().LLMProfile)
	require.Equal(t, "You are Lily.", loaded.DefaultModel().SystemPrompt)
	require.Equal(t, 0.7, loaded.DefaultModel().Params.Temperature)
	require.Equal(t, 2048, loaded.DefaultModel().Params.MaxTokens)
	require.Equal(t, []string{"END"}, loaded.DefaultModel().Params.Stop)
	require.NotNil(t, loaded.DefaultModel().Params.Seed)
	require.Equal(t, int64(42), *loaded.DefaultModel().Params.Seed)
	require.Equal(t, engines.ProfileID("stt-1"), loaded.STTProfile())
	require.Equal(t, engines.ProfileID("tts-1"), loaded.TTSProfile())
	require.True(t, loaded.UpdatedAt().Equal(now))

	// No temp files left behind.
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestStoreSaveOverwrites(t *testing.T) {
	store, _ := testStore(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	require.NoError(t, store.Save(context.Background(), sampleSettings(t, now)))

	updated, err := settingsdomain.RestoreSettings(
		convdomain.ModelProfile{
			LLMProfile: engines.ProfileID("local"),
			Params:     convdomain.DefaultGenerationParams(),
		},
		"",
		"",
		now.Add(time.Hour),
	)
	require.NoError(t, err)
	require.NoError(t, store.Save(context.Background(), updated))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("local"), loaded.DefaultModel().LLMProfile)
	require.Empty(t, loaded.STTProfile())
}

func TestStoreLoadInvalidJSON(t *testing.T) {
	store, path := testStore(t)
	require.NoError(t, os.WriteFile(path, []byte("{not json"), 0o600))

	_, err := store.Load(context.Background())
	require.Error(t, err)
}

func TestStoreLoadInvalidSettings(t *testing.T) {
	store, path := testStore(t)
	bad := map[string]any{
		"defaultModel": map[string]any{
			"llmProfile": "openai-main",
			"params": map[string]any{
				"temperature": 9,
				"topP":        1,
				"maxTokens":   1,
			},
		},
	}
	data, err := json.Marshal(bad)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))

	_, err = store.Load(context.Background())
	require.ErrorIs(t, err, convdomain.ErrInvalidGenerationParams)
}

func TestStoreSaveCreatesDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "settings.json")
	store := fileadapter.New(path)

	require.NoError(t, store.Save(context.Background(), sampleSettings(t, time.Now())))
	require.FileExists(t, path)
}
