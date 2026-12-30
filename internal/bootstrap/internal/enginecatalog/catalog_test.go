package enginecatalog

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/decision/decisions"
	"github.com/lynvael/Lily/adapters/llm/openai"
	sttopenai "github.com/lynvael/Lily/adapters/stt/openai"
	ttsomnivoice "github.com/lynvael/Lily/adapters/tts/omnivoice"
	ttsopenai "github.com/lynvael/Lily/adapters/tts/openai"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

func newTestCatalog(t *testing.T) *Catalog {
	t.Helper()
	llm := engines.NewRegistry[convports.ChatModel](engines.EngineLLM)
	require.NoError(t, llm.Register(
		openai.LLMDescriptor(),
		openai.NewChatModel,
		engines.WithProfileValidator(openai.ValidateLLMProfileRules),
	))
	stt := engines.NewRegistry[voiceports.Transcriber](engines.EngineSTT)
	require.NoError(t, stt.Register(
		sttopenai.STTDescriptor(),
		sttopenai.NewTranscriber,
		engines.WithProfileValidator(sttopenai.ValidateSTTProfileRules),
	))
	tts := engines.NewRegistry[voiceports.Synthesizer](engines.EngineTTS)
	require.NoError(t, tts.Register(
		ttsopenai.TTSDescriptor(),
		ttsopenai.NewSynthesizer,
		engines.WithProfileValidator(ttsopenai.ValidateTTSProfileRules),
	))
	require.NoError(t, tts.Register(
		ttsomnivoice.TTSDescriptor(),
		ttsomnivoice.NewSynthesizer,
		engines.WithProfileValidator(ttsomnivoice.ValidateProfileRules),
	))
	decision := engines.NewRegistry[lilyports.DecisionModel](engines.EngineDecision)
	require.NoError(t, decision.Register(
		decisions.DecisionDescriptor(),
		decisions.NewDecisionModel,
		engines.WithProfileValidator(decisions.ValidateDecisionProfileRules),
	))
	return New(llm, stt, tts, decision)
}

func TestCatalogValidatesProfiles(t *testing.T) {
	catalog := newTestCatalog(t)
	ctx := context.Background()

	tests := []struct {
		name    string
		profile engines.Profile
		wantErr error
	}{
		{
			name: "valid decision profile",
			profile: engines.Profile{
				ID:       "dec",
				Engine:   "decisions",
				Type:     engines.EngineDecision,
				Endpoint: "http://127.0.0.1:8088",
				Model:    "jev-1",
				Params:   json.RawMessage(`{"confidence_threshold":0.6}`),
			},
		},
		{
			name: "decision threshold above one",
			profile: engines.Profile{
				ID:       "dec",
				Engine:   "decisions",
				Type:     engines.EngineDecision,
				Endpoint: "http://127.0.0.1:8088",
				Model:    "jev-1",
				Params:   json.RawMessage(`{"confidence_threshold":2}`),
			},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "decision missing endpoint",
			profile: engines.Profile{
				ID:     "dec",
				Engine: "decisions",
				Type:   engines.EngineDecision,
				Model:  "jev-1",
			},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "decision missing model",
			profile: engines.Profile{
				ID:       "dec",
				Engine:   "decisions",
				Type:     engines.EngineDecision,
				Endpoint: "http://127.0.0.1:8088",
			},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "decision unknown engine",
			profile: engines.Profile{
				ID:       "dec",
				Engine:   "missing",
				Type:     engines.EngineDecision,
				Endpoint: "http://127.0.0.1:8088",
				Model:    "jev-1",
			},
			wantErr: engines.ErrUnknownEngine,
		},
		{
			name: "llm validator rejects empty endpoint",
			profile: engines.Profile{
				ID:     "llm",
				Engine: "openai",
				Type:   engines.EngineLLM,
				Model:  "gpt-x",
			},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "stt validator rejects missing model",
			profile: engines.Profile{
				ID:       "stt",
				Engine:   "openai",
				Type:     engines.EngineSTT,
				Endpoint: "https://stt.example.com/v1",
			},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "tts omnivoice rejects /v1 endpoint",
			profile: engines.Profile{
				ID:       "tts",
				Engine:   "omnivoice",
				Type:     engines.EngineTTS,
				Endpoint: "http://127.0.0.1:8080/v1",
			},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "unknown profile type",
			profile: engines.Profile{
				ID:     "x",
				Engine: "openai",
				Type:   "image",
			},
			wantErr: engines.ErrInvalidEngineType,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := catalog.ValidateProfile(ctx, tc.profile)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}

	for _, kind := range []engines.EngineType{
		engines.EngineLLM,
		engines.EngineSTT,
		engines.EngineTTS,
		engines.EngineDecision,
	} {
		descriptors, err := catalog.List(ctx, kind)
		require.NoError(t, err)
		require.NotEmpty(t, descriptors, "kind %s", kind)
	}
	descriptors, err := catalog.List(ctx, engines.EngineDecision)
	require.NoError(t, err)
	require.Len(t, descriptors, 1)
	require.Equal(t, engines.EngineID("decisions"), descriptors[0].EngineID)
	require.NotEmpty(t, descriptors[0].Params)

	_, err = catalog.List(ctx, "unknown")
	require.ErrorIs(t, err, engines.ErrKindMismatch)
}
