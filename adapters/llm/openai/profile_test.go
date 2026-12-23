package openai_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/llm/openai"
	"github.com/lynvael/Lily/internal/engines"
)

func validLLMProfile() engines.Profile {
	return engines.Profile{
		ID:        "openai-main",
		Engine:    openai.EngineID,
		Type:      engines.EngineLLM,
		Endpoint:  "https://api.openai.com/v1",
		Model:     "gpt-test",
		SecretRef: "OPENAI_API_KEY",
		Params:    json.RawMessage(`{}`),
	}
}

func TestLLMDescriptorSchema(t *testing.T) {
	desc := openai.LLMDescriptor()
	require.Empty(t, desc.Params)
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
