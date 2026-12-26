package omnivoice

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func decodeRequestBody(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(data, &body))
	return body
}

func TestBuildRequestBody(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		params  Params
		req     ports.SynthesizeRequest
		want    map[string]any
		notWant []string
		wantErr error
	}{
		{
			name: "request overrides profile language and voice",
			params: Params{
				Instructions:   "mita",
				Language:       "ru",
				ResponseFormat: "wav",
				Voice:          "profile-voice",
				Speed:          ptr(1.5),
			},
			req: ports.SynthesizeRequest{
				Text:     "Hello",
				Language: "en-US",
				Voice:    "  request-voice  ",
				Speed:    2.0,
			},
			want: map[string]any{
				"input":             "Hello",
				"language":          "en",
				"instructions":      "mita",
				"voice":             "request-voice",
				"response_format":   "wav",
				"speed":             2.0,
				"denoise":           false,
				"preprocess_prompt": false,
			},
			notWant: []string{
				"seed",
				"num_step",
				"steps",
				"duration",
				"guidance_scale",
				"t_shift",
				"chunk_duration",
				"chunk_threshold",
			},
		},
		{
			name: "profile fallbacks with default format",
			params: Params{
				Instructions: "mita",
				Language:     "ru",
				Voice:        "profile-voice",
				Speed:        ptr(0.5),
			},
			req: ports.SynthesizeRequest{Text: "Hello"},
			want: map[string]any{
				"input":             "Hello",
				"language":          "ru",
				"instructions":      "mita",
				"voice":             "profile-voice",
				"response_format":   "pcm",
				"speed":             0.5,
				"denoise":           false,
				"preprocess_prompt": false,
			},
		},
		{
			name: "empty voice omitted and speed omitted",
			params: Params{
				Instructions: "mita",
				Language:     "ru",
			},
			req: ports.SynthesizeRequest{Text: "Hello"},
			want: map[string]any{
				"input":             "Hello",
				"language":          "ru",
				"instructions":      "mita",
				"response_format":   "pcm",
				"denoise":           false,
				"preprocess_prompt": false,
			},
			notWant: []string{"voice", "speed", "steps"},
		},
		{
			name: "sampler and chunking fields forwarded",
			params: Params{
				Instructions:     "mita",
				Language:         "ru",
				ResponseFormat:   "pcm",
				Seed:             ptr(int64(42)),
				NumStep:          ptr(8),
				Steps:            ptr(9),
				GuidanceScale:    ptr(1.5),
				TShift:           ptr(0.2),
				Denoise:          true,
				PreprocessPrompt: true,
				ChunkDuration:    ptr(12.5),
				ChunkThreshold:   ptr(0.7),
				Duration:         ptr(2.5),
			},
			req: ports.SynthesizeRequest{Text: "Hello"},
			want: map[string]any{
				"input":             "Hello",
				"language":          "ru",
				"instructions":      "mita",
				"response_format":   "pcm",
				"seed":              float64(42),
				"num_step":          float64(8),
				"guidance_scale":    1.5,
				"t_shift":           0.2,
				"denoise":           true,
				"preprocess_prompt": true,
				"chunk_duration":    12.5,
				"chunk_threshold":   0.7,
				"duration":          2.5,
			},
			notWant: []string{"steps"},
		},
		{
			name: "invalid request speed",
			params: Params{
				Instructions: "mita",
				Language:     "ru",
			},
			req:     ports.SynthesizeRequest{Text: "Hello", Speed: maxSpeed + 0.01},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name: "invalid profile speed with zero request speed",
			params: Params{
				Instructions: "mita",
				Language:     "ru",
				Speed:        ptr(minSpeed - 0.01),
			},
			req:     ports.SynthesizeRequest{Text: "Hello"},
			wantErr: ports.ErrInvalidRequest,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data, err := buildRequestBody(tc.params, tc.req)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Nil(t, data)
				return
			}
			require.NoError(t, err)
			body := decodeRequestBody(t, data)
			for key, want := range tc.want {
				require.Equal(t, want, body[key], "field %s", key)
			}
			for _, key := range tc.notWant {
				require.NotContains(t, body, key)
			}
		})
	}
}

func TestAcceptForFormat(t *testing.T) {
	t.Parallel()

	require.Equal(t, "audio/wav", acceptForFormat(formatWAV))
	require.Equal(t, "audio/pcm", acceptForFormat(formatPCM))
	require.Equal(t, "audio/pcm", acceptForFormat(""))
}
