package engines_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
)

type fakeEngine struct {
	name string
}

func llmDescriptor(id engines.EngineID) engines.Descriptor {
	return engines.Descriptor{
		EngineID:    id,
		Type:        engines.EngineLLM,
		DisplayName: "fake " + string(id),
	}
}

func fakeFactory(name string, buildErr error) engines.Factory[*fakeEngine] {
	return func(_ context.Context, _ engines.BuildConfig) (*fakeEngine, error) {
		if buildErr != nil {
			return nil, buildErr
		}
		return &fakeEngine{name: name}, nil
	}
}

func TestRegistryRegister(t *testing.T) {
	tests := []struct {
		name    string
		desc    engines.Descriptor
		factory engines.Factory[*fakeEngine]
		wantErr error
		prepare func(t *testing.T) *engines.Registry[*fakeEngine]
	}{
		{
			name:    "valid registration",
			desc:    llmDescriptor("openai"),
			factory: fakeFactory("openai", nil),
			wantErr: nil,
			prepare: func(t *testing.T) *engines.Registry[*fakeEngine] {
				return engines.NewRegistry[*fakeEngine](engines.EngineLLM)
			},
		},
		{
			name:    "empty engine id",
			desc:    llmDescriptor(""),
			factory: fakeFactory("x", nil),
			wantErr: engines.ErrInvalidDescriptor,
			prepare: func(t *testing.T) *engines.Registry[*fakeEngine] {
				return engines.NewRegistry[*fakeEngine](engines.EngineLLM)
			},
		},
		{
			name:    "kind mismatch",
			desc:    engines.Descriptor{EngineID: "omnivoice", Type: engines.EngineTTS},
			factory: fakeFactory("x", nil),
			wantErr: engines.ErrKindMismatch,
			prepare: func(t *testing.T) *engines.Registry[*fakeEngine] {
				return engines.NewRegistry[*fakeEngine](engines.EngineLLM)
			},
		},
		{
			name:    "nil factory",
			desc:    llmDescriptor("openai"),
			factory: nil,
			wantErr: engines.ErrInvalidDescriptor,
			prepare: func(t *testing.T) *engines.Registry[*fakeEngine] {
				return engines.NewRegistry[*fakeEngine](engines.EngineLLM)
			},
		},
		{
			name:    "duplicate engine id",
			desc:    llmDescriptor("openai"),
			factory: fakeFactory("openai", nil),
			wantErr: engines.ErrDuplicateEngine,
			prepare: func(t *testing.T) *engines.Registry[*fakeEngine] {
				r := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
				require.NoError(t, r.Register(llmDescriptor("openai"), fakeFactory("openai", nil)))
				return r
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.prepare(t)
			err := r.Register(tc.desc, tc.factory)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestRegistryLookupAndList(t *testing.T) {
	t.Run("lookup and list sorted copy", func(t *testing.T) {
		r := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
		require.NoError(t, r.Register(llmDescriptor("zeta"), fakeFactory("z", nil)))
		require.NoError(t, r.Register(llmDescriptor("alpha"), fakeFactory("a", nil)))

		desc, ok := r.Lookup("alpha")
		require.True(t, ok)
		require.Equal(t, engines.EngineID("alpha"), desc.EngineID)

		_, ok = r.Lookup("missing")
		require.False(t, ok)

		list := r.List()
		require.Len(t, list, 2)
		require.Equal(t, engines.EngineID("alpha"), list[0].EngineID)
		require.Equal(t, engines.EngineID("zeta"), list[1].EngineID)

		list[0].DisplayName = "mutated"
		original, ok := r.Lookup("alpha")
		require.True(t, ok)
		require.Equal(t, "fake alpha", original.DisplayName)
	})
}

func TestRegistryBuild(t *testing.T) {
	profile := engines.Profile{
		ID:       "openai-main",
		Engine:   "openai",
		Type:     engines.EngineLLM,
		Endpoint: "https://example.com",
	}

	tests := []struct {
		name    string
		profile engines.Profile
		deps    engines.BuildDeps
		wantErr error
	}{
		{
			name: "unknown engine",
			profile: engines.Profile{
				ID:     "missing-main",
				Engine: "nonexistent",
				Type:   engines.EngineLLM,
			},
			deps:    engines.BuildDeps{},
			wantErr: engines.ErrUnknownEngine,
		},
		{
			name: "kind mismatch",
			profile: engines.Profile{
				ID:     "omnivoice-local",
				Engine: "openai",
				Type:   engines.EngineTTS,
			},
			deps:    engines.BuildDeps{},
			wantErr: engines.ErrKindMismatch,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
			require.NoError(t, r.Register(llmDescriptor("openai"), fakeFactory("openai", nil)))
			_, err := r.Build(context.Background(), tc.profile, tc.deps)
			require.ErrorIs(t, err, tc.wantErr)
		})
	}

	t.Run("secret resolved with derived ref and passed to factory", func(t *testing.T) {
		r := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
		var gotSecret string
		require.NoError(t, r.Register(
			llmDescriptor("openai"),
			func(_ context.Context, cfg engines.BuildConfig) (*fakeEngine, error) {
				gotSecret = cfg.Secret
				require.Equal(t, engines.ProfileID("openai-main"), cfg.Profile.ID)
				return &fakeEngine{name: "built"}, nil
			},
		))
		secrets := recordingSecrets{staticSecrets: staticSecrets{"LILY_LLM_OPENAI_MAIN": "s3cret"}}
		deps := engines.BuildDeps{Secrets: &secrets}
		got, err := r.Build(context.Background(), profile, deps)
		require.NoError(t, err)
		require.NotNil(t, got)
		require.Equal(t, "s3cret", gotSecret)
		require.Equal(t, []string{"LILY_LLM_OPENAI_MAIN"}, secrets.seen)
	})

	t.Run("nil resolver means empty secret", func(t *testing.T) {
		r := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
		var gotSecret = "sentinel"
		require.NoError(t, r.Register(
			llmDescriptor("openai"),
			func(_ context.Context, cfg engines.BuildConfig) (*fakeEngine, error) {
				gotSecret = cfg.Secret
				return &fakeEngine{}, nil
			},
		))
		_, err := r.Build(context.Background(), profile, engines.BuildDeps{})
		require.NoError(t, err)
		require.Empty(t, gotSecret)
	})

	t.Run("missing secret allows empty secret", func(t *testing.T) {
		r := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
		var gotSecret = "sentinel"
		require.NoError(t, r.Register(
			llmDescriptor("openai"),
			func(_ context.Context, cfg engines.BuildConfig) (*fakeEngine, error) {
				gotSecret = cfg.Secret
				return &fakeEngine{}, nil
			},
		))
		deps := engines.BuildDeps{Secrets: staticSecrets{}}
		_, err := r.Build(context.Background(), profile, deps)
		require.NoError(t, err)
		require.Empty(t, gotSecret)
	})

	t.Run("secret resolve failure", func(t *testing.T) {
		r := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
		require.NoError(t, r.Register(llmDescriptor("openai"), fakeFactory("openai", nil)))
		deps := engines.BuildDeps{Secrets: failingSecrets{err: errors.New("missing env")}}
		_, err := r.Build(context.Background(), profile, deps)
		require.ErrorIs(t, err, engines.ErrSecretResolve)
		require.Contains(t, err.Error(), "LILY_LLM_OPENAI_MAIN")
	})

	t.Run("factory error wrapped", func(t *testing.T) {
		r := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
		require.NoError(t, r.Register(
			llmDescriptor("openai"),
			fakeFactory("openai", errors.New("bad endpoint")),
		))
		noSecret := engines.Profile{ID: "p", Engine: "openai", Type: engines.EngineLLM}
		_, err := r.Build(context.Background(), noSecret, engines.BuildDeps{})
		require.ErrorIs(t, err, engines.ErrEngineBuild)
		require.Contains(t, err.Error(), "openai")
		require.Contains(t, err.Error(), "bad endpoint")
	})

	t.Run("no secret ref means empty secret", func(t *testing.T) {
		r := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
		var called bool
		require.NoError(t, r.Register(
			llmDescriptor("openai"),
			func(_ context.Context, cfg engines.BuildConfig) (*fakeEngine, error) {
				called = true
				require.Empty(t, cfg.Secret)
				return &fakeEngine{}, nil
			},
		))
		noSecret := engines.Profile{ID: "p", Engine: "openai", Type: engines.EngineLLM}
		_, err := r.Build(context.Background(), noSecret, engines.BuildDeps{})
		require.NoError(t, err)
		require.True(t, called)
	})
}

type staticSecrets map[string]string

func (s staticSecrets) Resolve(_ context.Context, ref string) (string, error) {
	v, ok := s[ref]
	if !ok {
		return "", engines.ErrSecretNotFound
	}
	return v, nil
}

type recordingSecrets struct {
	staticSecrets
	seen []string
}

func (s *recordingSecrets) Resolve(ctx context.Context, ref string) (string, error) {
	s.seen = append(s.seen, ref)
	return s.staticSecrets.Resolve(ctx, ref)
}

type failingSecrets struct {
	err error
}

func (f failingSecrets) Resolve(_ context.Context, _ string) (string, error) {
	return "", f.err
}
