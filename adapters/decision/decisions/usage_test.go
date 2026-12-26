package decisions_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func decisionServer(t *testing.T, responseBody string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, responseBody)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestDecideParsesOptionalUsage(t *testing.T) {
	base := `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.9,"probabilities":{"yield":0.9}}}`
	tests := []struct {
		name      string
		usageJSON string
		want      *ports.DecisionTokenUsage
	}{
		{
			name: "absent usage is unknown",
			want: nil,
		},
		{
			name:      "jev usage",
			usageJSON: `,"usage":{"input_tokens":633,"output_tokens":73}`,
			want: &ports.DecisionTokenUsage{
				PromptTokens: 633, CompletionTokens: 73, TotalTokens: 706,
			},
		},
		{
			name:      "openai style usage",
			usageJSON: `,"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":999,"prompt_tokens_details":{"cached_tokens":30},"completion_tokens_details":{"reasoning_tokens":4}}`,
			want: &ports.DecisionTokenUsage{
				PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120,
				CachedPromptTokens: 30, ReasoningTokens: 4,
			},
		},
		{
			name:      "anthropic style usage",
			usageJSON: `,"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":7,"cache_creation_input_tokens":3}`,
			want: &ports.DecisionTokenUsage{
				PromptTokens: 20, CompletionTokens: 5, TotalTokens: 25,
				CachedPromptTokens: 7, CacheWriteTokens: 3,
			},
		},
		{
			name:      "malformed usage ignored",
			usageJSON: `,"usage":"not-an-object"`,
			want:      nil,
		},
		{
			name:      "null usage unknown",
			usageJSON: `,"usage":null`,
			want:      nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := decisionServer(t, base+tc.usageJSON+`}`)
			model := buildModel(t, testConfig(server.URL, `{}`))
			result, err := model.Decide(context.Background(), validRequest())
			require.NoError(t, err)
			require.Equal(t, tc.want, result.Usage)
		})
	}
}

func TestDecideEmptyUsageIsUnknown(t *testing.T) {
	base := `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.9,"probabilities":{"yield":0.9}}}`
	tests := []struct {
		name      string
		usageJSON string
	}{
		{name: "empty usage object", usageJSON: `,"usage":{}`},
		{
			name:      "all usage fields null",
			usageJSON: `,"usage":{"prompt_tokens":null,"completion_tokens":null,"total_tokens":null,"input_tokens":null,"output_tokens":null,"prompt_tokens_details":{"cached_tokens":null},"completion_tokens_details":{"reasoning_tokens":null},"cache_read_input_tokens":null,"cache_creation_input_tokens":null,"prompt_cache_hit_tokens":null,"prompt_cache_miss_tokens":null}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := decisionServer(t, base+tc.usageJSON+`}`)
			model := buildModel(t, testConfig(server.URL, `{}`))
			result, err := model.Decide(context.Background(), validRequest())
			require.NoError(t, err)
			require.Nil(t, result.Usage)
		})
	}
}

func TestDecideReturnsUsageAlongsideSemanticErrors(t *testing.T) {
	wantUsage := &ports.DecisionTokenUsage{
		PromptTokens: 80, CompletionTokens: 6, TotalTokens: 86, CachedPromptTokens: 12,
	}
	const usageJSON = `,"usage":{"prompt_tokens":80,"completion_tokens":6,"prompt_tokens_details":{"cached_tokens":12}}`
	tests := []struct {
		name     string
		body     string
		wantErr  error
		wantFull bool
	}{
		{
			name:    "refused",
			body:    `{"answers":{},"refusal":"no"` + usageJSON + `}`,
			wantErr: ports.ErrDecisionRefused,
		},
		{
			name:    "missing answer",
			body:    `{"answers":{}` + usageJSON + `}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "invalid choice",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"maybe","confidence":0.9,"probabilities":{"yield":0.9}}}` + usageJSON + `}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "missing confidence",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","probabilities":{"yield":0.9}}}` + usageJSON + `}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:     "low confidence",
			body:     `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.1,"probabilities":{"yield":0.1}}}` + usageJSON + `}`,
			wantErr:  ports.ErrDecisionLowConfidence,
			wantFull: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := decisionServer(t, tc.body)
			model := buildModel(t, testConfig(server.URL, `{}`))
			result, err := model.Decide(context.Background(), validRequest())
			require.ErrorIs(t, err, tc.wantErr)
			require.Equal(t, wantUsage, result.Usage)
			if tc.wantFull {
				require.Equal(t, "interruption_decision", result.Key)
				require.Equal(t, "yield", result.Choice)
				require.Equal(t, 0.1, result.Confidence)
			}
		})
	}
}

func TestDecideJevUsageReturnedOnLowConfidence(t *testing.T) {
	server := decisionServer(
		t,
		`{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.1,"probabilities":{"yield":0.1}}},"usage":{"input_tokens":633,"output_tokens":73}}`,
	)
	model := buildModel(t, testConfig(server.URL, `{}`))
	result, err := model.Decide(context.Background(), validRequest())
	require.ErrorIs(t, err, ports.ErrDecisionLowConfidence)
	require.Equal(t, &ports.DecisionTokenUsage{
		PromptTokens: 633, CompletionTokens: 73, TotalTokens: 706,
	}, result.Usage)
	require.Equal(t, "yield", result.Choice)
	require.InDelta(t, 0.1, result.Confidence, 1e-9)
}
