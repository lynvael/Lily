package openai_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/llm/openai"
	"github.com/lynvael/Lily/internal/engines"
)

func validLLMProfile() engines.Profile {
	return engines.Profile{
		ID:       "openai-main",
		Engine:   openai.EngineID,
		Type:     engines.EngineLLM,
		Endpoint: "https://api.openai.com/v1",
		Model:    "gpt-test",
		Params:   json.RawMessage(`{}`),
	}
}

func TestLLMDescriptorSchema(t *testing.T) {
	desc := openai.LLMDescriptor()
	require.Len(t, desc.Params, 5)
	spec := desc.Params[0]
	require.Equal(t, "context_window", spec.Key)
	require.Equal(t, "Context window", spec.Label)
	require.Equal(
		t,
		"Model context window in tokens; the conversation history is trimmed to fit (leave empty for no trimming).",
		spec.Help,
	)
	require.Equal(t, engines.ParamInteger, spec.Kind)
	require.False(t, spec.Required)
	require.Equal(t, 16384, spec.Default)
	require.NotNil(t, spec.Min)
	require.Equal(t, 1024.0, *spec.Min)
	require.NotNil(t, spec.Max)
	require.Equal(t, 1048576.0, *spec.Max)
	require.NotNil(t, spec.Step)
	require.Equal(t, 1024.0, *spec.Step)
	priceKeys := []string{
		"price_input_per_mtok",
		"price_output_per_mtok",
		"price_cached_input_per_mtok",
		"price_cache_write_per_mtok",
	}
	for i, key := range priceKeys {
		price := desc.Params[i+1]
		require.Equal(t, key, price.Key, "price spec %d", i)
		require.Equal(t, engines.ParamNumber, price.Kind)
		require.False(t, price.Required)
		require.Nil(t, price.Default)
		require.NotNil(t, price.Min)
		require.Equal(t, 0.0, *price.Min)
	}
}

func TestValidateLLMProfile(t *testing.T) {
	tests := []struct {
		name    string
		profile engines.Profile
		wantErr bool
	}{
		{name: "valid example profile", profile: validLLMProfile()},
		{
			name: "nil params allowed",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Params = nil
				return p
			}(),
		},
		{
			name: "null params allowed",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Params = json.RawMessage(`null`)
				return p
			}(),
		},
		{
			name: "unknown param rejected",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Params = json.RawMessage(`{"temperature":0.5}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "context window valid",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Params = json.RawMessage(`{"context_window":16384}`)
				return p
			}(),
		},
		{
			name: "context window min accepted",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Params = json.RawMessage(`{"context_window":1024}`)
				return p
			}(),
		},
		{
			name: "context window max accepted",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Params = json.RawMessage(`{"context_window":1048576}`)
				return p
			}(),
		},
		{
			name: "context window below min rejected",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Params = json.RawMessage(`{"context_window":1023}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "context window above max rejected",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Params = json.RawMessage(`{"context_window":1048577}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "context window fractional rejected",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Params = json.RawMessage(`{"context_window":16384.5}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "context window wrong type rejected",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Params = json.RawMessage(`{"context_window":"16384"}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "missing endpoint",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Endpoint = "  "
				return p
			}(),
			wantErr: true,
		},
		{
			name: "missing model",
			profile: func() engines.Profile {
				p := validLLMProfile()
				p.Model = ""
				return p
			}(),
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := openai.ValidateLLMProfile(tc.profile)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
		})
	}
}

func TestLLMProfileRulesDoNotRepeatSchemaValidation(t *testing.T) {
	with := func(mutate func(*engines.Profile)) engines.Profile {
		p := validLLMProfile()
		mutate(&p)
		return p
	}
	tests := []struct {
		name        string
		profile     engines.Profile
		validateErr string
		rulesErr    string
		registryErr string
	}{
		{name: "valid profile", profile: validLLMProfile()},
		{
			name: "schema error only is not rechecked by rules",
			profile: with(func(p *engines.Profile) {
				p.Params = json.RawMessage(`{"temperature":0.5}`)
			}),
			validateErr: "unknown parameter",
			registryErr: "unknown parameter",
		},
		{
			name: "schema range error only is not rechecked by rules",
			profile: with(func(p *engines.Profile) {
				p.Params = json.RawMessage(`{"context_window":1023}`)
			}),
			validateErr: "below minimum",
			registryErr: "below minimum",
		},
		{
			name: "missing endpoint",
			profile: with(func(p *engines.Profile) {
				p.Endpoint = "  "
			}),
			validateErr: "endpoint is required",
			rulesErr:    "endpoint is required",
			registryErr: "endpoint is required",
		},
		{
			name: "missing model",
			profile: with(func(p *engines.Profile) {
				p.Model = ""
			}),
			validateErr: "model is required",
			rulesErr:    "model is required",
			registryErr: "model is required",
		},
		{
			name: "schema error wins over extra error",
			profile: with(func(p *engines.Profile) {
				p.Endpoint = ""
				p.Params = json.RawMessage(`{"temperature":0.5}`)
			}),
			validateErr: "unknown parameter",
			rulesErr:    "endpoint is required",
			registryErr: "unknown parameter",
		},
	}

	registry := engines.NewRegistry[struct{}](engines.EngineLLM)
	require.NoError(t, registry.Register(
		openai.LLMDescriptor(),
		func(context.Context, engines.BuildConfig) (struct{}, error) { return struct{}{}, nil },
		engines.WithProfileValidator(openai.ValidateLLMProfileRules),
	))
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			checkProfileErr(t, openai.ValidateLLMProfile(tc.profile), tc.validateErr)
			checkProfileErr(t, openai.ValidateLLMProfileRules(tc.profile), tc.rulesErr)
			checkProfileErr(t, registry.ValidateProfile(tc.profile), tc.registryErr)
		})
	}
}

func checkProfileErr(t *testing.T, err error, wantText string) {
	t.Helper()
	if wantText == "" {
		require.NoError(t, err)
		return
	}
	require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
	require.Contains(t, err.Error(), wantText)
}
