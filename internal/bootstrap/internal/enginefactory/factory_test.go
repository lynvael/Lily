package enginefactory

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/settings/domain"
)

type testLookup struct {
	profile engines.Profile
	err     error
	calls   int
}

func (l *testLookup) GetProfile(
	_ context.Context,
	kind engines.EngineType,
	id engines.ProfileID,
) (engines.Profile, error) {
	l.calls++
	if l.err != nil {
		return engines.Profile{}, l.err
	}
	if l.profile.Type != kind || l.profile.ID != id {
		return engines.Profile{}, domain.ErrProfileNotFound
	}
	return l.profile, nil
}

func newTestRegistry(t *testing.T) *engines.Registry[string] {
	t.Helper()
	registry := engines.NewRegistry[string](engines.EngineLLM)
	err := registry.Register(engines.Descriptor{
		EngineID: "fake",
		Type:     engines.EngineLLM,
	}, func(_ context.Context, cfg engines.BuildConfig) (string, error) {
		return string(cfg.Profile.ID) + ":" + cfg.Secret, nil
	})
	require.NoError(t, err)
	return registry
}

func TestFactoryResolvesProfileOnEveryBuild(t *testing.T) {
	ctx := context.Background()
	registry := newTestRegistry(t)
	lookup := &testLookup{profile: engines.Profile{
		ID: "llm-1", Engine: "fake", Type: engines.EngineLLM,
	}}
	factory := New[string](registry, lookup, engines.EngineLLM, engines.BuildDeps{})
	require.NotNil(t, factory)

	built, err := factory.Build(ctx, "llm-1")
	require.NoError(t, err)
	require.Equal(t, "llm-1:", built)
	built, err = factory.Build(ctx, "llm-1")
	require.NoError(t, err)
	require.Equal(t, "llm-1:", built)
	require.Equal(t, 2, lookup.calls, "profile lookup must run on every Build")

	_, err = factory.Build(ctx, "missing")
	require.ErrorIs(t, err, domain.ErrProfileNotFound)
	require.ErrorContains(t, err, "bootstrap: resolve llm profile")
	require.Equal(t, 3, lookup.calls)
}

func TestFactoryWrapsLookupErrorsAndRejectsNilLookup(t *testing.T) {
	ctx := context.Background()
	registry := newTestRegistry(t)
	boom := errors.New("catalog unavailable")

	factory := New[string](registry, &testLookup{err: boom}, engines.EngineLLM, engines.BuildDeps{})
	_, err := factory.Build(ctx, "llm-1")
	require.ErrorIs(t, err, boom)
	require.ErrorContains(t, err, "bootstrap: resolve llm profile \"llm-1\"")

	missingFactory := New[string](registry, nil, engines.EngineLLM, engines.BuildDeps{})
	_, err = missingFactory.Build(ctx, "llm-1")
	require.ErrorIs(t, err, domain.ErrProfileNotFound)
}
