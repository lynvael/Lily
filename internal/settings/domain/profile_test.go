package domain_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

func validEngineProfile() engines.Profile {
	return engines.Profile{
		ID:       "openai-main",
		Engine:   "openai",
		Type:     engines.EngineLLM,
		Endpoint: "https://api.example.com/v1",
		Model:    "model-a",
		Params:   json.RawMessage(`{"temperature":0.5}`),
	}
}

func TestNewEngineProfile(t *testing.T) {
	tests := []struct {
		name    string
		input   engines.Profile
		want    engines.Profile
		wantErr error
	}{
		{
			name: "trims all text fields and copies params",
			input: engines.Profile{
				ID:       "  openai-main  ",
				Engine:   " openai ",
				Type:     " llm ",
				Endpoint: " https://api.example.com/v1 ",
				Model:    " model-a ",
				Params:   json.RawMessage(` {"temperature":0.5} `),
			},
			want: engines.Profile{
				ID:       "openai-main",
				Engine:   "openai",
				Type:     engines.EngineLLM,
				Endpoint: "https://api.example.com/v1",
				Model:    "model-a",
				Params:   json.RawMessage(`{"temperature":0.5}`),
			},
		},
		{
			name: "nil params normalized to empty object",
			input: func() engines.Profile {
				p := validEngineProfile()
				p.Params = nil
				return p
			}(),
			want: func() engines.Profile {
				p := validEngineProfile()
				p.Params = json.RawMessage(`{}`)
				return p
			}(),
		},
		{
			name: "empty params normalized to empty object",
			input: func() engines.Profile {
				p := validEngineProfile()
				p.Params = json.RawMessage(``)
				return p
			}(),
			want: func() engines.Profile {
				p := validEngineProfile()
				p.Params = json.RawMessage(`{}`)
				return p
			}(),
		},
		{
			name: "null params normalized to empty object",
			input: func() engines.Profile {
				p := validEngineProfile()
				p.Params = json.RawMessage(`null`)
				return p
			}(),
			want: func() engines.Profile {
				p := validEngineProfile()
				p.Params = json.RawMessage(`{}`)
				return p
			}(),
		},
		{
			name: "empty id rejected",
			input: func() engines.Profile {
				p := validEngineProfile()
				p.ID = "   "
				return p
			}(),
			wantErr: settingsdomain.ErrInvalidProfile,
		},
		{
			name: "invalid type rejected",
			input: func() engines.Profile {
				p := validEngineProfile()
				p.Type = "chat"
				return p
			}(),
			wantErr: settingsdomain.ErrInvalidProfile,
		},
		{
			name: "empty engine rejected",
			input: func() engines.Profile {
				p := validEngineProfile()
				p.Engine = " "
				return p
			}(),
			wantErr: settingsdomain.ErrInvalidProfile,
		},
		{
			name: "params array rejected",
			input: func() engines.Profile {
				p := validEngineProfile()
				p.Params = json.RawMessage(`[]`)
				return p
			}(),
			wantErr: settingsdomain.ErrInvalidProfile,
		},
		{
			name: "params invalid json rejected",
			input: func() engines.Profile {
				p := validEngineProfile()
				p.Params = json.RawMessage(`{`)
				return p
			}(),
			wantErr: settingsdomain.ErrInvalidProfile,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := settingsdomain.NewEngineProfile(tc.input)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	t.Run("params copy is isolated from input", func(t *testing.T) {
		input := validEngineProfile()
		got, err := settingsdomain.NewEngineProfile(input)
		require.NoError(t, err)
		got.Params[0] = '['
		require.JSONEq(t, `{"temperature":0.5}`, string(input.Params))
	})
}

func TestProfileIDValidation(t *testing.T) {
	tests := []struct {
		name    string
		id      engines.ProfileID
		wantErr bool
	}{
		{name: "single char", id: "a"},
		{name: "alnum dash underscore", id: "OpenAI-main_2"},
		{name: "trimmed around valid id", id: "  openai-main  "},
		{name: "max length 64", id: engines.ProfileID("a" + strings.Repeat("b", 63))},
		{name: "too long 65", id: engines.ProfileID("a" + strings.Repeat("b", 64)), wantErr: true},
		{name: "empty", id: "", wantErr: true},
		{name: "whitespace", id: "   ", wantErr: true},
		{name: "leading dash", id: "-main", wantErr: true},
		{name: "leading underscore", id: "_main", wantErr: true},
		{name: "inner space", id: "openai main", wantErr: true},
		{name: "slash", id: "openai/main", wantErr: true},
		{name: "dot", id: "openai.main", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := validEngineProfile()
			p.ID = tc.id
			_, err := settingsdomain.NewEngineProfile(p)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, settingsdomain.ErrInvalidProfile)
		})
	}
}

func TestValidateEngineProfile(t *testing.T) {
	tests := []struct {
		name    string
		profile engines.Profile
		wantErr error
	}{
		{name: "valid", profile: validEngineProfile()},
		{
			name: "empty id rejected",
			profile: func() engines.Profile {
				p := validEngineProfile()
				p.ID = ""
				return p
			}(),
			wantErr: settingsdomain.ErrInvalidProfile,
		},
		{
			name: "invalid id rejected",
			profile: func() engines.Profile {
				p := validEngineProfile()
				p.ID = "bad id"
				return p
			}(),
			wantErr: settingsdomain.ErrInvalidProfile,
		},
		{
			name: "invalid type rejected",
			profile: func() engines.Profile {
				p := validEngineProfile()
				p.Type = "image"
				return p
			}(),
			wantErr: settingsdomain.ErrInvalidProfile,
		},
		{
			name: "empty engine rejected",
			profile: func() engines.Profile {
				p := validEngineProfile()
				p.Engine = ""
				return p
			}(),
			wantErr: settingsdomain.ErrInvalidProfile,
		},
		{
			name: "nil params accepted by validation",
			profile: func() engines.Profile {
				p := validEngineProfile()
				p.Params = nil
				return p
			}(),
		},
		{
			name: "non-object params rejected",
			profile: func() engines.Profile {
				p := validEngineProfile()
				p.Params = json.RawMessage(`"x"`)
				return p
			}(),
			wantErr: settingsdomain.ErrInvalidProfile,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := settingsdomain.ValidateEngineProfile(tc.profile)
			if tc.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

func TestProfileCatalogClone(t *testing.T) {
	catalog := settingsdomain.NewProfileCatalog()
	_, err := catalog.Add(engines.Profile{
		ID:       "openai-main",
		Engine:   "openai",
		Type:     engines.EngineLLM,
		Endpoint: "https://old.example/v1",
		Params:   json.RawMessage(`{"temperature":0.5}`),
	})
	require.NoError(t, err)
	_, err = catalog.Add(engines.Profile{
		ID:       "openai-stt",
		Engine:   "openai",
		Type:     engines.EngineSTT,
		Endpoint: "https://stt.example/v1",
	})
	require.NoError(t, err)

	clone := catalog.Clone()
	require.Equal(t, catalog.Profiles(), clone.Profiles())

	_, err = catalog.Update(engines.Profile{
		ID:       "openai-main",
		Engine:   "openai",
		Type:     engines.EngineLLM,
		Endpoint: "https://new.example/v1",
		Params:   json.RawMessage(`{"temperature":0.9}`),
	})
	require.NoError(t, err)
	clonedMain, ok := clone.Get(engines.EngineLLM, "openai-main")
	require.True(t, ok)
	require.Equal(t, "https://old.example/v1", clonedMain.Endpoint)
	require.JSONEq(t, `{"temperature":0.5}`, string(clonedMain.Params))

	_, err = clone.Delete(engines.EngineSTT, "openai-stt")
	require.NoError(t, err)
	_, ok = catalog.Get(engines.EngineSTT, "openai-stt")
	require.True(t, ok)

	_, err = clone.Add(engines.Profile{ID: "extra", Engine: "openai", Type: engines.EngineLLM})
	require.NoError(t, err)
	_, ok = catalog.Get(engines.EngineLLM, "extra")
	require.False(t, ok)

	var zero settingsdomain.ProfileCatalog
	clonedZero := zero.Clone()
	_, err = clonedZero.Add(engines.Profile{ID: "fresh", Engine: "openai", Type: engines.EngineLLM})
	require.NoError(t, err)
	require.Empty(t, zero.Profiles())
}

func TestProfileCatalog(t *testing.T) {
	sttProfile := engines.Profile{
		ID:       "openai-stt",
		Engine:   "openai",
		Type:     engines.EngineSTT,
		Endpoint: "https://api.openai.com/v1",
		Model:    "whisper",
	}

	t.Run("add normalizes and rejects duplicates within type", func(t *testing.T) {
		catalog := settingsdomain.NewProfileCatalog()
		first, err := catalog.Add(engines.Profile{
			ID:       " main ",
			Engine:   " openai ",
			Type:     engines.EngineLLM,
			Endpoint: " https://x/v1 ",
			Model:    " m ",
		})
		require.NoError(t, err)
		require.Equal(t, engines.ProfileID("main"), first.ID)
		require.Equal(t, "https://x/v1", first.Endpoint)
		require.JSONEq(t, `{}`, string(first.Params))

		_, err = catalog.Add(engines.Profile{
			ID:     "main",
			Engine: "openai",
			Type:   engines.EngineLLM,
		})
		require.ErrorIs(t, err, settingsdomain.ErrDuplicateProfile)

		_, err = catalog.Add(sttProfile)
		require.NoError(t, err)
		require.Empty(t, catalog.List(engines.EngineTTS))
		require.Len(t, catalog.List(engines.EngineSTT), 1)
	})

	t.Run("same id allowed in different types", func(t *testing.T) {
		catalog := settingsdomain.NewProfileCatalog()
		_, err := catalog.Add(engines.Profile{ID: "shared", Engine: "openai", Type: engines.EngineLLM})
		require.NoError(t, err)
		_, err = catalog.Add(engines.Profile{ID: "shared", Engine: "openai", Type: engines.EngineSTT})
		require.NoError(t, err)
		_, err = catalog.Add(engines.Profile{ID: "shared", Engine: "omnivoice", Type: engines.EngineTTS})
		require.NoError(t, err)
		require.Len(t, catalog.Profiles(), 3)
	})

	t.Run("derived secret ref collisions rejected on add", func(t *testing.T) {
		tests := []struct {
			name  string
			first string
			next  string
		}{
			{name: "dash vs underscore", first: "foo-bar", next: "foo_bar"},
			{name: "case variant", first: "Foo", next: "foo"},
			{name: "case and dash variant", first: "Foo-Bar", next: "foo_bar"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				catalog := settingsdomain.NewProfileCatalog()
				_, err := catalog.Add(engines.Profile{
					ID:     engines.ProfileID(tc.first),
					Engine: "openai",
					Type:   engines.EngineLLM,
				})
				require.NoError(t, err)
				_, err = catalog.Add(engines.Profile{
					ID:     engines.ProfileID(tc.next),
					Engine: "openai",
					Type:   engines.EngineLLM,
				})
				require.ErrorIs(t, err, settingsdomain.ErrInvalidProfile)
				require.Contains(t, err.Error(), "secret ref")
				require.Len(t, catalog.Profiles(), 1)
			})
		}
	})

	t.Run("same derived id in another type does not collide", func(t *testing.T) {
		catalog := settingsdomain.NewProfileCatalog()
		_, err := catalog.Add(engines.Profile{ID: "foo-bar", Engine: "openai", Type: engines.EngineLLM})
		require.NoError(t, err)
		_, err = catalog.Add(engines.Profile{ID: "foo_bar", Engine: "openai", Type: engines.EngineSTT})
		require.NoError(t, err)
		require.Len(t, catalog.Profiles(), 2)
	})

	t.Run("profiles sorted by type then id and copied", func(t *testing.T) {
		catalog := settingsdomain.NewProfileCatalog()
		_, err := catalog.Add(engines.Profile{
			ID:     "zeta",
			Engine: "openai",
			Type:   engines.EngineLLM,
			Params: json.RawMessage(`{"a":1}`),
		})
		require.NoError(t, err)
		_, err = catalog.Add(engines.Profile{ID: "alpha", Engine: "openai", Type: engines.EngineLLM})
		require.NoError(t, err)
		_, err = catalog.Add(sttProfile)
		require.NoError(t, err)
		_, err = catalog.Add(engines.Profile{ID: "openai-tts", Engine: "openai", Type: engines.EngineTTS})
		require.NoError(t, err)

		profiles := catalog.Profiles()
		require.Len(t, profiles, 4)
		require.Equal(t, engines.EngineLLM, profiles[0].Type)
		require.Equal(t, engines.ProfileID("alpha"), profiles[0].ID)
		require.Equal(t, engines.ProfileID("zeta"), profiles[1].ID)
		require.Equal(t, engines.EngineSTT, profiles[2].Type)
		require.Equal(t, engines.EngineTTS, profiles[3].Type)

		profiles[1].Params[0] = '['
		stored, ok := catalog.Get(engines.EngineLLM, "zeta")
		require.True(t, ok)
		require.JSONEq(t, `{"a":1}`, string(stored.Params))
	})

	t.Run("update existing replaces without self collision, missing returns not found", func(t *testing.T) {
		catalog := settingsdomain.NewProfileCatalog()
		_, err := catalog.Add(validEngineProfile())
		require.NoError(t, err)

		updated, err := catalog.Update(engines.Profile{
			ID:       "openai-main",
			Engine:   "openai",
			Type:     engines.EngineLLM,
			Endpoint: "https://new.example/v1",
			Model:    "model-b",
		})
		require.NoError(t, err)
		require.Equal(t, "https://new.example/v1", updated.Endpoint)
		stored, ok := catalog.Get(engines.EngineLLM, "openai-main")
		require.True(t, ok)
		require.Equal(t, engines.EngineID("openai"), stored.Engine)
		require.Equal(t, "LILY_LLM_OPENAI_MAIN", stored.SecretRef())

		_, err = catalog.Update(engines.Profile{
			ID:     "missing",
			Engine: "openai",
			Type:   engines.EngineLLM,
		})
		require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)

		// Changing id or type addresses a different key, which does not exist.
		_, err = catalog.Update(engines.Profile{
			ID:     "openai-main",
			Engine: "openai",
			Type:   engines.EngineSTT,
		})
		require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
	})

	t.Run("delete returns deleted profile and rejects missing", func(t *testing.T) {
		catalog := settingsdomain.NewProfileCatalog()
		_, err := catalog.Add(validEngineProfile())
		require.NoError(t, err)

		deleted, err := catalog.Delete(engines.EngineLLM, "openai-main")
		require.NoError(t, err)
		require.Equal(t, engines.ProfileID("openai-main"), deleted.ID)
		_, ok := catalog.Get(engines.EngineLLM, "openai-main")
		require.False(t, ok)

		_, err = catalog.Delete(engines.EngineLLM, "openai-main")
		require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
	})

	t.Run("restore normalizes and rejects duplicates and collisions", func(t *testing.T) {
		catalog, err := settingsdomain.RestoreProfileCatalog([]engines.Profile{
			{
				ID:       " main ",
				Engine:   "openai",
				Type:     engines.EngineLLM,
				Endpoint: " https://x ",
			},
			{
				ID:     "main",
				Engine: "openai",
				Type:   engines.EngineLLM,
			},
		})
		require.ErrorIs(t, err, settingsdomain.ErrDuplicateProfile)
		require.Empty(t, catalog.Profiles())

		catalog, err = settingsdomain.RestoreProfileCatalog([]engines.Profile{
			{ID: "foo-bar", Engine: "openai", Type: engines.EngineLLM},
			{ID: "foo_bar", Engine: "openai", Type: engines.EngineLLM},
		})
		require.ErrorIs(t, err, settingsdomain.ErrInvalidProfile)
		require.Empty(t, catalog.Profiles())

		catalog, err = settingsdomain.RestoreProfileCatalog([]engines.Profile{
			{
				ID:     "main",
				Engine: "openai",
				Type:   engines.EngineLLM,
			},
			sttProfile,
		})
		require.NoError(t, err)
		require.Len(t, catalog.Profiles(), 2)
		restored, ok := catalog.Get(engines.EngineLLM, "main")
		require.True(t, ok)
		require.JSONEq(t, `{}`, string(restored.Params))
	})

	t.Run("restore rejects invalid profile", func(t *testing.T) {
		_, err := settingsdomain.RestoreProfileCatalog([]engines.Profile{
			{ID: "", Engine: "openai", Type: engines.EngineLLM},
		})
		require.ErrorIs(t, err, settingsdomain.ErrInvalidProfile)
	})

	t.Run("zero value catalog accepts add", func(t *testing.T) {
		var catalog settingsdomain.ProfileCatalog
		_, err := catalog.Add(sttProfile)
		require.NoError(t, err)
		require.Len(t, catalog.Profiles(), 1)
	})
}
