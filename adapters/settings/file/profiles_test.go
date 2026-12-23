package file_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	fileadapter "github.com/lynvael/Lily/adapters/settings/file"
	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

func testProfileStore(t *testing.T) (*fileadapter.ProfileStore, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "profiles.json")
	return fileadapter.NewProfileStore(path), path
}

func sampleCatalog(t *testing.T) settingsdomain.ProfileCatalog {
	t.Helper()
	catalog, err := settingsdomain.RestoreProfileCatalog([]engines.Profile{
		{
			ID:       "zeta",
			Engine:   "openai",
			Type:     engines.EngineLLM,
			Endpoint: "https://api.openai.com/v1",
			Model:    "gpt-test",
			Params:   json.RawMessage(`{"temperature":0.5}`),
		},
		{
			ID:       "alpha",
			Engine:   "openai",
			Type:     engines.EngineLLM,
			Endpoint: "https://api.openai.com/v1",
			Model:    "gpt-small",
		},
		{
			ID:       "openai-stt",
			Engine:   "openai",
			Type:     engines.EngineSTT,
			Endpoint: "https://api.openai.com/v1",
			Model:    "whisper-test",
			Params:   json.RawMessage(`{"language":""}`),
		},
		{
			ID:       "omnivoice-local",
			Engine:   "omnivoice",
			Type:     engines.EngineTTS,
			Endpoint: "http://127.0.0.1:8080",
			Params: json.RawMessage(
				`{"instructions":"mita","language":"ru","voice":"mita","response_format":"wav"}`,
			),
		},
	})
	require.NoError(t, err)
	return catalog
}

func TestProfileStoreLoadMissingFile(t *testing.T) {
	store, path := testProfileStore(t)
	catalog, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Empty(t, catalog.Profiles())

	_, err = os.Stat(path)
	require.True(t, os.IsNotExist(err))
}

func TestProfileStoreRoundTrip(t *testing.T) {
	store, path := testProfileStore(t)
	original := sampleCatalog(t)

	require.NoError(t, store.Save(context.Background(), original))
	loaded, err := store.Load(context.Background())
	require.NoError(t, err)

	wantProfiles := original.Profiles()
	gotProfiles := loaded.Profiles()
	require.Len(t, gotProfiles, len(wantProfiles))
	for i := range wantProfiles {
		require.Equal(t, wantProfiles[i].ID, gotProfiles[i].ID)
		require.Equal(t, wantProfiles[i].Type, gotProfiles[i].Type)
		require.Equal(t, wantProfiles[i].Engine, gotProfiles[i].Engine)
		require.Equal(t, wantProfiles[i].Endpoint, gotProfiles[i].Endpoint)
		require.Equal(t, wantProfiles[i].Model, gotProfiles[i].Model)
		require.JSONEq(t, string(wantProfiles[i].Params), string(gotProfiles[i].Params))
	}

	stored, ok := loaded.Get(engines.EngineLLM, "zeta")
	require.True(t, ok)
	require.JSONEq(t, `{"temperature":0.5}`, string(stored.Params))
	require.Equal(t, "LILY_LLM_ZETA", stored.SecretRef())

	alpha, ok := loaded.Get(engines.EngineLLM, "alpha")
	require.True(t, ok)
	require.JSONEq(t, `{}`, string(alpha.Params))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &raw))
	require.JSONEq(t, `1`, string(raw["version"]))
	var profiles []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw["profiles"], &profiles))
	require.Len(t, profiles, 4)
	require.JSONEq(t, `"alpha"`, string(profiles[0]["id"]))
	require.JSONEq(t, `{}`, string(profiles[0]["params"]))

	require.NotContains(t, string(data), "secret_ref")

	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestProfileStoreLoadsLegacySecretRefAndDropsItOnSave(t *testing.T) {
	store, path := testProfileStore(t)
	legacy := `{"version":1,"profiles":[
		{"id":"openai-main","type":"llm","engine":"openai","endpoint":"https://api.example.com/v1","model":"gpt-test","secret_ref":"OPENAI_API_KEY","params":{}}
	]}`
	require.NoError(t, os.WriteFile(path, []byte(legacy), 0o600))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	profile, ok := loaded.Get(engines.EngineLLM, "openai-main")
	require.True(t, ok)
	require.Equal(t, "LILY_LLM_OPENAI_MAIN", profile.SecretRef())

	require.NoError(t, store.Save(context.Background(), loaded))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotContains(t, string(data), "secret_ref")
}

func TestProfileStoreSaveEmptyCatalog(t *testing.T) {
	store, path := testProfileStore(t)
	require.NoError(t, store.Save(context.Background(), settingsdomain.NewProfileCatalog()))
	require.FileExists(t, path)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &raw))
	require.JSONEq(t, `1`, string(raw["version"]))
	require.JSONEq(t, `[]`, string(raw["profiles"]))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Empty(t, loaded.Profiles())
}

func TestProfileStoreLoadNullProfiles(t *testing.T) {
	store, path := testProfileStore(t)
	require.NoError(t, os.WriteFile(path, []byte(`{"version":1,"profiles":null}`), 0o600))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Empty(t, loaded.Profiles())
}

func TestProfileStoreLoadInvalidFiles(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr error
		errText string
	}{
		{
			name:    "broken json",
			content: `{not json`,
			errText: "parse",
		},
		{
			name:    "missing version",
			content: `{"profiles":[]}`,
			errText: "version",
		},
		{
			name:    "unsupported version",
			content: `{"version":2,"profiles":[]}`,
			errText: "unsupported",
		},
		{
			name: "duplicate profile",
			content: `{"version":1,"profiles":[
				{"id":"dup","type":"llm","engine":"openai"},
				{"id":"dup","type":"llm","engine":"openai"}
			]}`,
			wantErr: settingsdomain.ErrDuplicateProfile,
		},
		{
			name: "invalid profile",
			content: `{"version":1,"profiles":[
				{"id":"","type":"llm","engine":"openai"}
			]}`,
			wantErr: settingsdomain.ErrInvalidProfile,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, path := testProfileStore(t)
			require.NoError(t, os.WriteFile(path, []byte(tc.content), 0o600))

			_, err := store.Load(context.Background())
			require.Error(t, err)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			}
			if tc.errText != "" {
				require.Contains(t, err.Error(), tc.errText)
			}

			// Failed loads never rewrite the file.
			data, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			require.Equal(t, tc.content, string(data))
		})
	}
}

func TestProfileStoreLoadNormalizesParams(t *testing.T) {
	store, path := testProfileStore(t)
	content := `{"version":1,"profiles":[
		{"id":"p1","type":"llm","engine":"openai","endpoint":" https://x/v1 ","params":null}
	]}`
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	profile, ok := loaded.Get(engines.EngineLLM, "p1")
	require.True(t, ok)
	require.Equal(t, "https://x/v1", profile.Endpoint)
	require.JSONEq(t, `{}`, string(profile.Params))
}

func TestProfileStoreSaveOverwrites(t *testing.T) {
	store, _ := testProfileStore(t)
	first := sampleCatalog(t)
	require.NoError(t, store.Save(context.Background(), first))

	second, err := settingsdomain.RestoreProfileCatalog([]engines.Profile{
		{ID: "only", Engine: "openai", Type: engines.EngineLLM},
	})
	require.NoError(t, err)
	require.NoError(t, store.Save(context.Background(), second))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Len(t, loaded.Profiles(), 1)
	profile, ok := loaded.Get(engines.EngineLLM, "only")
	require.True(t, ok)
	require.Equal(t, engines.ProfileID("only"), profile.ID)
}

func TestProfileStoreSaveFailureLeavesNoTempAndKeepsPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	require.NoError(t, os.Mkdir(path, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(path, "marker"), []byte("x"), 0o600))

	store := fileadapter.NewProfileStore(path)
	err := store.Save(context.Background(), sampleCatalog(t))
	require.Error(t, err)

	entries, readErr := os.ReadDir(dir)
	require.NoError(t, readErr)
	require.Len(t, entries, 1)
	require.Equal(t, "profiles.json", entries[0].Name())
	require.DirExists(t, path)
	require.FileExists(t, filepath.Join(path, "marker"))
}

func TestProfileStoreSaveCreatesDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "profiles.json")
	store := fileadapter.NewProfileStore(path)

	require.NoError(t, store.Save(context.Background(), sampleCatalog(t)))
	require.FileExists(t, path)
}
