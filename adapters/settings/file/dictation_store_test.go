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
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

func TestStoreDictationDelaysDefaultsLegacyAndPersistence(t *testing.T) {
	tests := []struct {
		name         string
		contents     string
		wantFragment int
		wantSend     int
		wantErr      error
	}{
		{
			name:         "legacy missing loads defaults",
			contents:     `{"updatedAt":1}`,
			wantFragment: 200,
			wantSend:     2500,
		},
		{
			name:         "explicit values preserved",
			contents:     `{"fragmentSilenceMs":150,"sendSilenceMs":1500,"updatedAt":1}`,
			wantFragment: 150,
			wantSend:     1500,
		},
		{
			name:     "out of range fails load",
			contents: `{"fragmentSilenceMs":0,"sendSilenceMs":2500,"updatedAt":1}`,
			wantErr:  settingsdomain.ErrInvalidFragmentSilenceMs,
		},
		{
			name:     "send below fragment fails load",
			contents: `{"fragmentSilenceMs":500,"sendSilenceMs":400,"updatedAt":1}`,
			wantErr:  settingsdomain.ErrInvalidSendSilenceMs,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			require.NoError(t, os.WriteFile(path, []byte(tc.contents), 0o600))
			store := fileadapter.New(path)
			loaded, err := store.Load(context.Background())
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantFragment, loaded.FragmentSilenceMs())
			require.Equal(t, tc.wantSend, loaded.SendSilenceMs())
		})
	}

	t.Run("save writes both fields", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "settings.json")
		store := fileadapter.New(path)
		now := time.Now()
		settings := settingsdomain.NewSettings(now)
		require.NoError(t, settings.UpdateFragmentSilenceMs(125, now))
		require.NoError(t, settings.UpdateSendSilenceMs(900, now))
		require.NoError(t, store.Save(context.Background(), settings))
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var raw map[string]any
		require.NoError(t, json.Unmarshal(data, &raw))
		require.Equal(t, float64(125), raw["fragmentSilenceMs"])
		require.Equal(t, float64(900), raw["sendSilenceMs"])
	})
}
