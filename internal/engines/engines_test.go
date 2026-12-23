package engines_test

import (
	"encoding/json"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
)

func TestEngineTypeValidate(t *testing.T) {
	tests := []struct {
		name    string
		kind    engines.EngineType
		wantErr bool
	}{
		{name: "llm", kind: engines.EngineLLM},
		{name: "stt", kind: engines.EngineSTT},
		{name: "tts", kind: engines.EngineTTS},
		{name: "decision", kind: engines.EngineDecision},
		{name: "empty", kind: "", wantErr: true},
		{name: "unknown", kind: "image", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.kind.Validate()
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, engines.ErrInvalidEngineType)
		})
	}
}

func TestSecretRefDerivation(t *testing.T) {
	pattern := regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	tests := []struct {
		name string
		kind engines.EngineType
		id   engines.ProfileID
		want string
	}{
		{name: "llm", kind: engines.EngineLLM, id: "openai-main", want: "LILY_LLM_OPENAI_MAIN"},
		{name: "stt", kind: engines.EngineSTT, id: "openai-stt", want: "LILY_STT_OPENAI_STT"},
		{name: "tts", kind: engines.EngineTTS, id: "omnivoice-local", want: "LILY_TTS_OMNIVOICE_LOCAL"},
		{name: "decision", kind: engines.EngineDecision, id: "jev-arbiter", want: "LILY_DECISION_JEV_ARBITER"},
		{name: "lowercase id uppercased", kind: engines.EngineLLM, id: "my-model", want: "LILY_LLM_MY_MODEL"},
		{name: "already uppercase", kind: engines.EngineTTS, id: "VOICE_1", want: "LILY_TTS_VOICE_1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ref := engines.SecretRefFor(tc.kind, tc.id)
			require.Equal(t, tc.want, ref)
			require.Regexp(t, pattern, ref)
			profile := engines.Profile{Type: tc.kind, ID: tc.id}
			require.Equal(t, tc.want, profile.SecretRef())
		})
	}
}

func TestProfileJSONIgnoresLegacySecretRef(t *testing.T) {
	var profile engines.Profile
	require.NoError(t, json.Unmarshal([]byte(
		`{"id":"openai-main","type":"llm","engine":"openai","secret_ref":"OPENAI_API_KEY"}`,
	), &profile))
	require.Equal(t, engines.ProfileID("openai-main"), profile.ID)
	require.Equal(t, "LILY_LLM_OPENAI_MAIN", profile.SecretRef())

	data, err := json.Marshal(profile)
	require.NoError(t, err)
	require.NotContains(t, string(data), "secret_ref")
}
