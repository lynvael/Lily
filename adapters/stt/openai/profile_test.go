package openai_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/stt/openai"
	"github.com/lynvael/Lily/internal/engines"
)

func validSTTProfile() engines.Profile {
	return engines.Profile{
		ID:       "openai-stt",
		Engine:   openai.EngineID,
		Type:     engines.EngineSTT,
		Endpoint: "https://api.openai.com/v1",
		Model:    "whisper-test",
		Params:   json.RawMessage(`{"language":""}`),
	}
}

func TestSTTDescriptorSchema(t *testing.T) {
	desc := openai.STTDescriptor()
	require.Len(t, desc.Params, 2)
	require.Equal(t, "language", desc.Params[0].Key)
	require.Equal(t, engines.ParamString, desc.Params[0].Kind)
	require.Equal(t, "", desc.Params[0].Default)
	require.False(t, desc.Params[0].Required)
	require.Equal(t, "price_per_minute", desc.Params[1].Key)
	require.Equal(t, engines.ParamNumber, desc.Params[1].Kind)
	require.False(t, desc.Params[1].Required)
}

func TestValidateSTTProfile(t *testing.T) {
	tests := []struct {
		name    string
		profile engines.Profile
		wantErr bool
	}{
		{name: "valid example profile", profile: validSTTProfile()},
		{
			name: "language tag accepted",
			profile: func() engines.Profile {
				p := validSTTProfile()
				p.Params = json.RawMessage(`{"language":"en-US"}`)
				return p
			}(),
		},
		{
			name: "empty params use defaults",
			profile: func() engines.Profile {
				p := validSTTProfile()
				p.Params = nil
				return p
			}(),
		},
		{
			name: "language wrong type",
			profile: func() engines.Profile {
				p := validSTTProfile()
				p.Params = json.RawMessage(`{"language":1}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "unknown param rejected",
			profile: func() engines.Profile {
				p := validSTTProfile()
				p.Params = json.RawMessage(`{"prompt":"x"}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "missing endpoint",
			profile: func() engines.Profile {
				p := validSTTProfile()
				p.Endpoint = ""
				return p
			}(),
			wantErr: true,
		},
		{
			name: "missing model",
			profile: func() engines.Profile {
				p := validSTTProfile()
				p.Model = " "
				return p
			}(),
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := openai.ValidateSTTProfile(tc.profile)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
		})
	}
}
