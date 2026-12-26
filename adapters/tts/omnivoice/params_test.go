package omnivoice

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func ptr[T any](value T) *T {
	return &value
}

func TestParseParams(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     json.RawMessage
		want    Params
		wantErr error
	}{
		{
			name: "empty raw",
			raw:  nil,
			want: Params{},
		},
		{
			name: "whitespace raw",
			raw:  json.RawMessage("  \n\t "),
			want: Params{},
		},
		{
			name: "decodes fields",
			raw: json.RawMessage(
				`{"instructions":"mita","language":"ru","response_format":"wav","voice":"clone","seed":42,"steps":8,"denoise":true}`,
			),
			want: Params{
				Instructions:   "mita",
				Language:       "ru",
				ResponseFormat: "wav",
				Voice:          "clone",
				Seed:           ptr(int64(42)),
				Steps:          ptr(8),
				Denoise:        true,
			},
		},
		{
			name:    "invalid json",
			raw:     json.RawMessage(`{"seed":"nope"}`),
			wantErr: ports.ErrInvalidRequest,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseParams(tc.raw)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestNormalizeParams(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      Params
		want    Params
		wantErr error
	}{
		{
			name: "defaults",
			in:   Params{},
			want: Params{
				Instructions:   defaultInstructions,
				Language:       defaultLanguage,
				ResponseFormat: defaultFormat,
			},
		},
		{
			name: "trims and normalizes fields",
			in: Params{
				Instructions:   "  custom  ",
				Language:       "en-US",
				ResponseFormat: " WAV ",
				Voice:          "  cloned  ",
			},
			want: Params{
				Instructions:   "custom",
				Language:       "en",
				ResponseFormat: "wav",
				Voice:          "cloned",
			},
		},
		{
			name: "steps alias fills num_step",
			in:   Params{Steps: ptr(8)},
			want: Params{
				Instructions:   defaultInstructions,
				Language:       defaultLanguage,
				ResponseFormat: defaultFormat,
				NumStep:        ptr(8),
				Steps:          nil,
			},
		},
		{
			name: "num_step wins over steps alias",
			in:   Params{NumStep: ptr(4), Steps: ptr(9)},
			want: Params{
				Instructions:   defaultInstructions,
				Language:       defaultLanguage,
				ResponseFormat: defaultFormat,
				NumStep:        ptr(4),
				Steps:          nil,
			},
		},
		{
			name: "valid bounds accepted",
			in: Params{
				Speed:    ptr(maxSpeed),
				Duration: ptr(float64(maxDurationSeconds)),
			},
			want: Params{
				Instructions:   defaultInstructions,
				Language:       defaultLanguage,
				ResponseFormat: defaultFormat,
				Speed:          ptr(maxSpeed),
				Duration:       ptr(float64(maxDurationSeconds)),
			},
		},
		{
			name:    "unsupported format",
			in:      Params{ResponseFormat: "mp3"},
			wantErr: ports.ErrUnsupportedCapability,
		},
		{
			name:    "speed below minimum",
			in:      Params{Speed: ptr(minSpeed - 0.01)},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "speed above maximum",
			in:      Params{Speed: ptr(maxSpeed + 0.01)},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "speed nan",
			in:      Params{Speed: ptr(math.NaN())},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "speed infinity",
			in:      Params{Speed: ptr(math.Inf(1))},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "zero duration",
			in:      Params{Duration: ptr(0.0)},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "duration above limit",
			in:      Params{Duration: ptr(float64(maxDurationSeconds + 1))},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "duration nan",
			in:      Params{Duration: ptr(math.NaN())},
			wantErr: ports.ErrInvalidRequest,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := normalizeParams(tc.in)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Equal(t, Params{}, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestResolveFormat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr error
	}{
		{name: "empty defaults to pcm", raw: "", want: formatPCM},
		{name: "whitespace defaults to pcm", raw: "   ", want: formatPCM},
		{name: "pcm", raw: "pcm", want: formatPCM},
		{name: "padded uppercase pcm", raw: " PCM ", want: formatPCM},
		{name: "wav", raw: "wav", want: formatWAV},
		{name: "padded uppercase wav", raw: " WAV ", want: formatWAV},
		{name: "unsupported format", raw: "mp3", wantErr: ports.ErrUnsupportedCapability},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := resolveFormat(tc.raw)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestResponseFormatOrDefault(t *testing.T) {
	t.Parallel()

	require.Equal(t, formatPCM, responseFormatOrDefault(""))
	require.Equal(t, formatPCM, responseFormatOrDefault(formatPCM))
	require.Equal(t, formatWAV, responseFormatOrDefault(formatWAV))
}

func TestValidateSpeed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		speed   float64
		wantErr bool
	}{
		{name: "zero means profile default", speed: 0},
		{name: "minimum", speed: minSpeed},
		{name: "normal", speed: 1},
		{name: "maximum", speed: maxSpeed},
		{name: "below minimum", speed: minSpeed - 0.01, wantErr: true},
		{name: "negative", speed: -1, wantErr: true},
		{name: "above maximum", speed: maxSpeed + 0.01, wantErr: true},
		{name: "nan", speed: math.NaN(), wantErr: true},
		{name: "positive infinity", speed: math.Inf(1), wantErr: true},
		{name: "negative infinity", speed: math.Inf(-1), wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateSpeed(tc.speed)
			if tc.wantErr {
				require.ErrorIs(t, err, ports.ErrInvalidRequest)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestNormalizeLanguage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tag  string
		want string
	}{
		{name: "empty", tag: "", want: ""},
		{name: "whitespace", tag: "  ", want: ""},
		{name: "plain lowercase", tag: "ru", want: "ru"},
		{name: "uppercase", tag: "RU", want: "ru"},
		{name: "region subtag", tag: "en-US", want: "en"},
		{name: "underscore subtag", tag: "en_US", want: "en"},
		{name: "script and region", tag: " zh-Hans-CN ", want: "zh"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, normalizeLanguage(tc.tag))
		})
	}
}
