package engines_test

import (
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
