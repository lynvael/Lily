package omnivoice_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/tts/omnivoice"
	"github.com/lynvael/Lily/internal/engines"
)

func validOmnivoiceProfile() engines.Profile {
	return engines.Profile{
		ID:       "omnivoice-local",
		Engine:   omnivoice.EngineID,
		Type:     engines.EngineTTS,
		Endpoint: "http://127.0.0.1:8080",
		Params: json.RawMessage(
			`{"instructions":"mita","language":"ru","voice":"mita","response_format":"wav"}`,
		),
	}
}

func TestOmnivoiceDescriptorSchema(t *testing.T) {
	desc := omnivoice.TTSDescriptor()
	require.Len(t, desc.Params, 13)

	byKey := map[string]engines.ParamSpec{}
	for _, spec := range desc.Params {
		byKey[spec.Key] = spec
	}
	require.Equal(t, "mita", byKey["instructions"].Default)
	require.Equal(t, "ru", byKey["language"].Default)
	require.Equal(t, "wav", byKey["response_format"].Default)
	require.Equal(t, engines.ParamEnum, byKey["response_format"].Kind)
	require.Equal(t, "mita", byKey["voice"].Default)
	require.Equal(t, engines.ParamInteger, byKey["seed"].Kind)
	require.Equal(t, engines.ParamInteger, byKey["num_step"].Kind)
	require.Equal(t, engines.ParamNumber, byKey["guidance_scale"].Kind)
	require.Equal(t, engines.ParamNumber, byKey["t_shift"].Kind)
	require.Equal(t, engines.ParamBoolean, byKey["denoise"].Kind)
	require.Equal(t, engines.ParamBoolean, byKey["preprocess_prompt"].Kind)
	require.Equal(t, engines.ParamNumber, byKey["chunk_duration"].Kind)
	require.Equal(t, engines.ParamNumber, byKey["chunk_threshold"].Kind)
	require.Equal(t, engines.ParamNumber, byKey["duration"].Kind)
	_, hasSteps := byKey["steps"]
	require.False(t, hasSteps)
}

func TestValidateProfile(t *testing.T) {
	tests := []struct {
		name    string
		profile engines.Profile
		wantErr bool
	}{
		{name: "old config example profile", profile: validOmnivoiceProfile()},
		{
			name: "nil params use defaults",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Params = nil
				return p
			}(),
		},
		{
			name: "all schema params accepted",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Params = json.RawMessage(`{
					"instructions":"mita",
					"language":"ru",
					"response_format":"wav",
					"voice":"mita",
					"seed":42,
					"num_step":8,
					"guidance_scale":1.5,
					"t_shift":0.2,
					"denoise":true,
					"preprocess_prompt":false,
					"chunk_duration":12.5,
					"chunk_threshold":0.7,
					"duration":300
				}`)
				return p
			}(),
		},
		{
			name: "steps alias is not in schema",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Params = json.RawMessage(`{"steps":8}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "seed wrong type",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Params = json.RawMessage(`{"seed":"42"}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "seed fractional rejected",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Params = json.RawMessage(`{"seed":1.5}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "response_format unsupported",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Params = json.RawMessage(`{"response_format":"pcm"}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "duration zero rejected",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Params = json.RawMessage(`{"duration":0}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "duration negative rejected",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Params = json.RawMessage(`{"duration":-1}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "duration 300 accepted",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Params = json.RawMessage(`{"duration":300}`)
				return p
			}(),
		},
		{
			name: "duration above limit rejected",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Params = json.RawMessage(`{"duration":301}`)
				return p
			}(),
			wantErr: true,
		},
		{
			name: "missing endpoint",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Endpoint = " "
				return p
			}(),
			wantErr: true,
		},
		{
			name: "endpoint with /v1 rejected",
			profile: func() engines.Profile {
				p := validOmnivoiceProfile()
				p.Endpoint = "http://127.0.0.1:8080/v1"
				return p
			}(),
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := omnivoice.ValidateProfile(tc.profile)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
		})
	}
}
