package engines_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
)

func float64Ptr(v float64) *float64 {
	return new(v)
}

func validationSpecs() []engines.ParamSpec {
	return []engines.ParamSpec{
		{Key: "name", Kind: engines.ParamString, Required: true},
		{
			Key:  "ratio",
			Kind: engines.ParamNumber,
			Min:  float64Ptr(0),
			Max:  float64Ptr(10),
		},
		{
			Key:  "count",
			Kind: engines.ParamInteger,
			Min:  float64Ptr(0),
			Max:  float64Ptr(10),
		},
		{Key: "flag", Kind: engines.ParamBoolean},
		{
			Key:  "mode",
			Kind: engines.ParamEnum,
			Enum: []engines.ParamOption{
				{Value: "a", Label: "A"},
				{Value: "b", Label: "B"},
			},
		},
		{Key: "optional", Kind: engines.ParamString, Default: "default"},
	}
}

func TestValidateParams(t *testing.T) {
	tests := []struct {
		name    string
		specs   []engines.ParamSpec
		raw     string
		wantErr bool
		errText string
	}{
		{
			name:  "valid full object",
			specs: validationSpecs(),
			raw:   `{"name":"n","ratio":1.5,"count":2,"flag":true,"mode":"b","optional":"x"}`,
		},
		{
			name:  "valid required only",
			specs: validationSpecs(),
			raw:   `{"name":"n"}`,
		},
		{
			name:  "null params treated as empty object",
			specs: []engines.ParamSpec{},
			raw:   `null`,
		},
		{
			name:  "empty params treated as empty object",
			specs: []engines.ParamSpec{},
			raw:   ``,
		},
		{
			name:  "nil params treated as empty object",
			specs: nil,
			raw:   ``,
		},
		{
			name:  "nil specs allow empty object",
			specs: nil,
			raw:   `{}`,
		},
		{
			name:  "empty object missing required",
			specs: validationSpecs(),
			raw:   `{}`,
			// missing required is an error
			wantErr: true,
			errText: "name",
		},
		{
			name:    "null params missing required",
			specs:   validationSpecs(),
			raw:     `null`,
			wantErr: true,
			errText: "name",
		},
		{
			name:    "unknown key",
			specs:   validationSpecs(),
			raw:     `{"name":"n","extra":1}`,
			wantErr: true,
			errText: "extra",
		},
		{
			name:    "unknown key with nil specs",
			specs:   nil,
			raw:     `{"name":"n"}`,
			wantErr: true,
			errText: "name",
		},
		{
			name:    "string type mismatch",
			specs:   validationSpecs(),
			raw:     `{"name":1}`,
			wantErr: true,
			errText: "name",
		},
		{
			name:    "number type mismatch",
			specs:   validationSpecs(),
			raw:     `{"name":"n","ratio":"1"}`,
			wantErr: true,
			errText: "ratio",
		},
		{
			name:    "integer rejects fraction",
			specs:   validationSpecs(),
			raw:     `{"name":"n","count":1.5}`,
			wantErr: true,
			errText: "count",
		},
		{
			name:    "integer rejects string",
			specs:   validationSpecs(),
			raw:     `{"name":"n","count":"2"}`,
			wantErr: true,
			errText: "count",
		},
		{
			name:    "boolean type mismatch",
			specs:   validationSpecs(),
			raw:     `{"name":"n","flag":"true"}`,
			wantErr: true,
			errText: "flag",
		},
		{
			name:    "enum type mismatch",
			specs:   validationSpecs(),
			raw:     `{"name":"n","mode":1}`,
			wantErr: true,
			errText: "mode",
		},
		{
			name:    "enum unknown value",
			specs:   validationSpecs(),
			raw:     `{"name":"n","mode":"c"}`,
			wantErr: true,
			errText: "mode",
		},
		{
			name:    "number below min",
			specs:   validationSpecs(),
			raw:     `{"name":"n","ratio":-0.1}`,
			wantErr: true,
			errText: "ratio",
		},
		{
			name:    "number above max",
			specs:   validationSpecs(),
			raw:     `{"name":"n","ratio":10.1}`,
			wantErr: true,
			errText: "ratio",
		},
		{
			name:  "number min inclusive",
			specs: validationSpecs(),
			raw:   `{"name":"n","ratio":0}`,
		},
		{
			name:  "number max inclusive",
			specs: validationSpecs(),
			raw:   `{"name":"n","ratio":10}`,
		},
		{
			name:    "integer below min",
			specs:   validationSpecs(),
			raw:     `{"name":"n","count":-1}`,
			wantErr: true,
			errText: "count",
		},
		{
			name:    "integer above max",
			specs:   validationSpecs(),
			raw:     `{"name":"n","count":11}`,
			wantErr: true,
			errText: "count",
		},
		{
			name:  "integer bounds inclusive",
			specs: validationSpecs(),
			raw:   `{"name":"n","count":0}`,
		},
		{
			name:  "integer accepts integral float",
			specs: validationSpecs(),
			raw:   `{"name":"n","count":2.0}`,
		},
		{
			name:    "params array rejected",
			specs:   nil,
			raw:     `[]`,
			wantErr: true,
			errText: "JSON object",
		},
		{
			name:    "params string rejected",
			specs:   nil,
			raw:     `"x"`,
			wantErr: true,
			errText: "JSON object",
		},
		{
			name:    "params invalid json rejected",
			specs:   nil,
			raw:     `{`,
			wantErr: true,
			errText: "parse params",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := engines.ValidateParams(tc.specs, json.RawMessage(tc.raw))
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
			if tc.errText != "" {
				require.Contains(t, err.Error(), tc.errText)
			}
		})
	}
}

func TestValidateEndpointAndModel(t *testing.T) {
	tests := []struct {
		name    string
		profile engines.Profile
		wantErr string
	}{
		{
			name:    "valid",
			profile: engines.Profile{Endpoint: "https://example.test", Model: "m"},
		},
		{
			name:    "blank endpoint",
			profile: engines.Profile{Endpoint: "  ", Model: "m"},
			wantErr: "endpoint is required",
		},
		{
			name:    "blank model",
			profile: engines.Profile{Endpoint: "https://example.test", Model: " "},
			wantErr: "model is required",
		},
		{
			name:    "both blank reports endpoint first",
			profile: engines.Profile{},
			wantErr: "endpoint is required",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := engines.ValidateEndpointAndModel(tc.profile)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
			require.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestRegistryValidateProfile(t *testing.T) {
	validatorErr := errors.New("custom profile rule failed")
	specs := []engines.ParamSpec{
		{Key: "mode", Kind: engines.ParamEnum, Enum: []engines.ParamOption{{Value: "fast"}}},
	}

	baseProfile := engines.Profile{
		ID:       "p1",
		Engine:   "strict",
		Type:     engines.EngineLLM,
		Endpoint: "https://example.test",
		Model:    "m",
		Params:   json.RawMessage(`{"mode":"fast"}`),
	}

	tests := []struct {
		name    string
		profile engines.Profile
		wantErr error
		extra   error
	}{
		{
			name:    "valid profile",
			profile: baseProfile,
		},
		{
			name: "kind mismatch",
			profile: func() engines.Profile {
				p := baseProfile
				p.Type = engines.EngineTTS
				return p
			}(),
			wantErr: engines.ErrKindMismatch,
		},
		{
			name: "unknown engine",
			profile: func() engines.Profile {
				p := baseProfile
				p.Engine = "missing"
				return p
			}(),
			wantErr: engines.ErrUnknownEngine,
		},
		{
			name: "invalid params schema",
			profile: func() engines.Profile {
				p := baseProfile
				p.Params = json.RawMessage(`{"mode":"slow"}`)
				return p
			}(),
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "custom validator rejected",
			profile: func() engines.Profile {
				p := baseProfile
				p.Endpoint = "bad"
				return p
			}(),
			wantErr: validatorErr,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			registry := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
			strictDesc := llmDescriptor("strict")
			strictDesc.Params = specs
			validator := func(p engines.Profile) error {
				if p.Endpoint == "bad" {
					return validatorErr
				}
				return nil
			}
			require.NoError(t, registry.Register(
				strictDesc,
				fakeFactory("strict", nil),
				engines.WithProfileValidator(validator),
			))
			require.NoError(t, registry.Register(
				llmDescriptor("plain"),
				fakeFactory("plain", nil),
				engines.WithProfileValidator(nil),
			))

			err := registry.ValidateProfile(tc.profile)
			if tc.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.wantErr)
		})
	}

	t.Run("engine without validator accepts empty params", func(t *testing.T) {
		registry := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
		require.NoError(t, registry.Register(llmDescriptor("plain"), fakeFactory("plain", nil)))
		err := registry.ValidateProfile(engines.Profile{
			ID:     "p",
			Engine: "plain",
			Type:   engines.EngineLLM,
		})
		require.NoError(t, err)
	})
}
