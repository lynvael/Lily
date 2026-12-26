package openai_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/tts/openai"
	"github.com/lynvael/Lily/internal/engines"
)

func validTTSProfile() engines.Profile {
	return engines.Profile{
		ID:       "openai-tts",
		Engine:   openai.EngineID,
		Type:     engines.EngineTTS,
		Endpoint: "https://api.openai.com/v1",
		Model:    "tts-test",
		Params:   json.RawMessage(`{"voice":"alloy"}`),
	}
}

func TestTTSDescriptorSchema(t *testing.T) {
	desc := openai.TTSDescriptor()
	require.Len(t, desc.Params, 3)
	require.Equal(t, "voice", desc.Params[0].Key)
	require.Equal(t, engines.ParamString, desc.Params[0].Kind)
	require.Equal(t, "alloy", desc.Params[0].Default)
	require.Equal(t, "instructions", desc.Params[1].Key)
	require.Equal(t, engines.ParamString, desc.Params[1].Kind)
	require.Equal(t, "", desc.Params[1].Default)
	require.Equal(t, "price_per_mchar", desc.Params[2].Key)
	require.Equal(t, engines.ParamNumber, desc.Params[2].Kind)
}

func TestValidateTTSProfile(t *testing.T) {
	tests := []struct {
		name    string
		profile engines.Profile
		wantErr bool
	}{
		{name: "valid example profile", profile: validTTSProfile()},
		{
			name: "voice and instructions accepted",
			profile: func() engines.Profile {
				p := validTTSProfile()
				p.Params = json.RawMessage(`{"voice":"nova","instructions":"calm"}`)
				return p
			}(),
		},
		{
			name: "nil params use defaults",
			profile: func() engines.Profile {
				p := validTTSProfile()
				p.Params = nil
				return p
			}(),
		},
		{
			name: "voice wrong type",
			profile: func() engines.Profile {
				p := validTTSProfile()
				p.Params = json.RawMessage(`{"voice":1}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "unknown param rejected",
			profile: func() engines.Profile {
				p := validTTSProfile()
				p.Params = json.RawMessage(`{"speed":1.2}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "missing endpoint",
			profile: func() engines.Profile {
				p := validTTSProfile()
				p.Endpoint = ""
				return p
			}(),
			wantErr: true,
		},
		{
			name: "missing model",
			profile: func() engines.Profile {
				p := validTTSProfile()
				p.Model = ""
				return p
			}(),
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := openai.ValidateTTSProfile(tc.profile)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
		})
	}
}

func TestTTSProfileRulesDoNotRepeatSchemaValidation(t *testing.T) {
	with := func(mutate func(*engines.Profile)) engines.Profile {
		p := validTTSProfile()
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
		{name: "valid profile", profile: validTTSProfile()},
		{
			name: "schema error only is not rechecked by rules",
			profile: with(func(p *engines.Profile) {
				p.Params = json.RawMessage(`{"voice":1}`)
			}),
			validateErr: "expected string",
			registryErr: "expected string",
		},
		{
			name: "missing endpoint",
			profile: with(func(p *engines.Profile) {
				p.Endpoint = ""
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
				p.Params = json.RawMessage(`{"speed":1.2}`)
			}),
			validateErr: "unknown parameter",
			rulesErr:    "endpoint is required",
			registryErr: "unknown parameter",
		},
	}

	registry := engines.NewRegistry[struct{}](engines.EngineTTS)
	require.NoError(t, registry.Register(
		openai.TTSDescriptor(),
		func(context.Context, engines.BuildConfig) (struct{}, error) { return struct{}{}, nil },
		engines.WithProfileValidator(openai.ValidateTTSProfileRules),
	))
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			checkProfileErr(t, openai.ValidateTTSProfile(tc.profile), tc.validateErr)
			checkProfileErr(t, openai.ValidateTTSProfileRules(tc.profile), tc.rulesErr)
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
