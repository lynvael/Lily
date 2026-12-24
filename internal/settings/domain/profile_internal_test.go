package domain

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
)

func TestProfileCatalogCloneCopiesParams(t *testing.T) {
	catalog := NewProfileCatalog()
	_, err := catalog.Add(engines.Profile{
		ID:     "main",
		Engine: "openai",
		Type:   engines.EngineLLM,
		Params: json.RawMessage(`{"temperature":0.5}`),
	})
	require.NoError(t, err)

	clone := catalog.Clone()
	clonedProfile := clone.byType[engines.EngineLLM]["main"]
	clonedProfile.Params[0] = '['
	clone.byType[engines.EngineLLM]["main"] = clonedProfile

	stored, ok := catalog.Get(engines.EngineLLM, "main")
	require.True(t, ok)
	require.JSONEq(t, `{"temperature":0.5}`, string(stored.Params))
}
