package omnivoice_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/tts/omnivoice"
	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/voice/ports"
)

const responseSampleRate = 24000

var fixtureSamples = []float32{0.5, -0.5, 0, 0.25}

type capturedTTS struct {
	method      string
	path        string
	contentType string
	auth        string
	accept      string
	body        map[string]any
}

func captureTTSRequest(r *http.Request) (capturedTTS, error) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return capturedTTS{}, err
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		return capturedTTS{}, err
	}
	return capturedTTS{
		method:      r.Method,
		path:        r.URL.Path,
		contentType: r.Header.Get("Content-Type"),
		auth:        r.Header.Get("Authorization"),
		accept:      r.Header.Get("Accept"),
		body:        body,
	}, nil
}

func fixtureWAV(t *testing.T) []byte {
	t.Helper()
	wav, err := audio.EncodeWAVPCM16(fixtureSamples, responseSampleRate)
	require.NoError(t, err)
	return wav
}

func fixturePCM() []byte {
	data := make([]byte, len(fixtureSamples)*2)
	for i, sample := range fixtureSamples {
		value := int16(math.Round(float64(sample) * 32768))
		binary.LittleEndian.PutUint16(data[2*i:], uint16(value))
	}
	return data
}

func wavParams() omnivoice.Params {
	return omnivoice.Params{ResponseFormat: "wav"}
}

func assertFixtureClip(t *testing.T, clip ports.AudioClip) {
	t.Helper()
	require.Equal(t, responseSampleRate, clip.SampleRate)
	require.Equal(t, 1, clip.Channels)
	require.Len(t, clip.Samples, len(fixtureSamples))
	for i, want := range fixtureSamples {
		require.InDelta(t, want, clip.Samples[i], 1e-3)
	}
}

func ptr[T any](value T) *T {
	return &value
}

func TestTTSDescriptor(t *testing.T) {
	t.Parallel()

	desc := omnivoice.TTSDescriptor()
	require.Equal(t, engines.EngineID("omnivoice"), desc.EngineID)
	require.Equal(t, engines.EngineTTS, desc.Type)
	require.NotEmpty(t, desc.DisplayName)
	require.NotEmpty(t, desc.Description)
	require.True(t, desc.Capabilities.Streaming)
	require.Equal(t, []string{"ru"}, desc.Capabilities.Languages)
	require.Equal(t, []string{}, desc.Capabilities.Voices)
	require.Equal(t, []string{"pcm", "wav"}, desc.Capabilities.Formats)
	require.Equal(t, []int{24000}, desc.Capabilities.SampleRates)
	require.Equal(t, []string{
		"[laughter]",
		"[sigh]",
		"[confirmation-en]",
		"[question-en]",
		"[question-ah]",
		"[question-oh]",
		"[question-ei]",
		"[question-yi]",
		"[surprise-ah]",
		"[surprise-oh]",
		"[surprise-wa]",
		"[surprise-yo]",
		"[dissatisfaction-hnn]",
	}, desc.Capabilities.SoundTags)

	desc.Capabilities.SoundTags[0] = "mutated"
	require.Equal(t, "[laughter]", omnivoice.TTSDescriptor().Capabilities.SoundTags[0])
}

func TestNewValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		cfg     omnivoice.Config
		wantErr error
	}{
		{name: "valid defaults", cfg: omnivoice.Config{Endpoint: "http://example.test"}},
		{name: "empty endpoint", cfg: omnivoice.Config{}, wantErr: ports.ErrInvalidRequest},
		{name: "blank endpoint", cfg: omnivoice.Config{Endpoint: "  "}, wantErr: ports.ErrInvalidRequest},
		{
			name: "wav response format",
			cfg:  omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{ResponseFormat: "wav"}},
		},
		{
			name: "uppercase wav response format",
			cfg:  omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{ResponseFormat: " WAV "}},
		},
		{
			name: "pcm response format valid",
			cfg:  omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{ResponseFormat: "pcm"}},
		},
		{
			name: "uppercase pcm response format",
			cfg:  omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{ResponseFormat: " PCM "}},
		},
		{
			name:    "mp3 response format unsupported",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{ResponseFormat: "mp3"}},
			wantErr: ports.ErrUnsupportedCapability,
		},
		{
			name:    "zero duration",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Duration: ptr(0.0)}},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "negative duration",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Duration: ptr(-1.0)}},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "duration above limit",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Duration: ptr(301.0)}},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "nan duration",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Duration: ptr(math.NaN())}},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name: "max duration accepted",
			cfg:  omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Duration: ptr(300.0)}},
		},
		{
			name: "speed minimum accepted",
			cfg:  omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Speed: ptr(0.25)}},
		},
		{
			name: "speed maximum accepted",
			cfg:  omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Speed: ptr(4.0)}},
		},
		{
			name:    "speed below minimum rejected",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Speed: ptr(0.24)}},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "speed above maximum rejected",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Speed: ptr(4.1)}},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "speed zero rejected",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Speed: ptr(0.0)}},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "speed nan rejected",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Speed: ptr(math.NaN())}},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "speed positive infinity rejected",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Speed: ptr(math.Inf(1))}},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name:    "speed negative infinity rejected",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{Speed: ptr(math.Inf(-1))}},
			wantErr: ports.ErrInvalidRequest,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synth, err := omnivoice.New(tc.cfg)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Nil(t, synth)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, synth)
			require.NoError(t, synth.Close())
		})
	}
}

func TestSynthesizeRequest(t *testing.T) {
	t.Parallel()

	wav := fixtureWAV(t)
	tests := []struct {
		name           string
		endpointSuffix string
		secret         string
		params         omnivoice.Params
		text           string
		voice          string
		language       string
		speed          float64
		wantPath       string
		wantAuth       string
		wantLanguage   string
		wantVoice      string
		wantInstr      string
		wantFormat     string
	}{
		{
			name:           "defaults with trailing slash endpoint",
			endpointSuffix: "/",
			secret:         "local-secret",
			text:           "[laughter] Hello!",
			wantPath:       "/v1/audio/speech",
			wantAuth:       "Bearer local-secret",
			wantLanguage:   "ru",
			wantInstr:      "mita",
			wantFormat:     "wav",
		},
		{
			name:         "no secret and no optional fields",
			text:         "Hello",
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantInstr:    "mita",
			wantFormat:   "wav",
		},
		{
			name: "profile overrides and normalizes",
			params: omnivoice.Params{
				Instructions:   " custom ",
				Language:       "ru-RU",
				Voice:          " profile-voice ",
				ResponseFormat: " WAV ",
			},
			text:         "Hello",
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantVoice:    "profile-voice",
			wantInstr:    "custom",
			wantFormat:   "wav",
		},
		{
			name: "request overrides language and voice",
			params: omnivoice.Params{
				Instructions: "mita",
				Language:     "ru",
				Voice:        "profile-voice",
			},
			text:         "Hello",
			voice:        "req voice",
			language:     "en-US",
			wantPath:     "/v1/audio/speech",
			wantLanguage: "en",
			wantVoice:    "req voice",
			wantInstr:    "mita",
			wantFormat:   "wav",
		},
		{
			name:         "request voice forwarded",
			text:         "Hello",
			voice:        "req voice",
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantVoice:    "req voice",
			wantInstr:    "mita",
			wantFormat:   "wav",
		},
		{
			name:         "profile language normalized",
			params:       omnivoice.Params{Language: "en-US"},
			text:         "Hello",
			wantPath:     "/v1/audio/speech",
			wantLanguage: "en",
			wantInstr:    "mita",
			wantFormat:   "wav",
		},
		{
			name:         "speed forwarded",
			text:         "Hello",
			speed:        1.5,
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantInstr:    "mita",
			wantFormat:   "wav",
		},
		{
			name:         "minimum speed forwarded",
			text:         "Hello",
			speed:        0.25,
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantInstr:    "mita",
			wantFormat:   "wav",
		},
		{
			name:         "maximum speed forwarded",
			text:         "Hello",
			speed:        4.0,
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantInstr:    "mita",
			wantFormat:   "wav",
		},
		{
			name: "explicit pcm format",
			params: omnivoice.Params{
				ResponseFormat: "pcm",
			},
			text:         "Hello",
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantInstr:    "mita",
			wantFormat:   "pcm",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			captured := make(chan capturedTTS, 1)
			pcmBody := fixturePCM()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				cr, err := captureTTSRequest(r)
				if err != nil {
					t.Errorf("capture request: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				captured <- cr
				if tc.wantFormat == "pcm" {
					w.Header().Set("Content-Type", "audio/pcm")
					_, _ = w.Write(pcmBody)
					return
				}
				w.Header().Set("Content-Type", "audio/wav")
				_, _ = w.Write(wav)
			}))
			t.Cleanup(server.Close)

			params := tc.params
			if params.ResponseFormat == "" {
				params.ResponseFormat = tc.wantFormat
			}
			synth, err := omnivoice.New(omnivoice.Config{
				Endpoint: server.URL + tc.endpointSuffix,
				Secret:   tc.secret,
				Params:   params,
			})
			require.NoError(t, err)
			t.Cleanup(func() { _ = synth.Close() })

			clip, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{
				Text:     tc.text,
				Voice:    tc.voice,
				Language: tc.language,
				Speed:    tc.speed,
			})
			require.NoError(t, err)
			assertFixtureClip(t, clip)

			cr := <-captured
			require.Equal(t, http.MethodPost, cr.method)
			require.Equal(t, tc.wantPath, cr.path)
			require.Equal(t, tc.wantAuth, cr.auth)
			require.Equal(t, "application/json", cr.contentType)
			wantAccept := "audio/wav"
			if tc.wantFormat == "pcm" {
				wantAccept = "audio/pcm"
			}
			require.Equal(t, wantAccept, cr.accept)

			require.Equal(t, tc.text, cr.body["input"])
			require.Equal(t, tc.wantLanguage, cr.body["language"])
			if tc.wantVoice == "" {
				require.NotContains(t, cr.body, "voice")
			} else {
				require.Equal(t, tc.wantVoice, cr.body["voice"])
			}
			require.Equal(t, tc.wantInstr, cr.body["instructions"])
			require.Equal(t, tc.wantFormat, cr.body["response_format"])
			require.NotContains(t, cr.body, "model")
			if tc.speed == 0 {
				require.NotContains(t, cr.body, "speed")
			} else {
				require.Equal(t, tc.speed, cr.body["speed"])
			}
		})
	}
}

func TestSynthesizeDefaultsOmitSamplerFields(t *testing.T) {
	t.Parallel()

	wav := fixtureWAV(t)
	captured := make(chan capturedTTS, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cr, err := captureTTSRequest(r)
		if err != nil {
			t.Errorf("capture request: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		captured <- cr
		_, _ = w.Write(wav)
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL, Params: wavParams()})
	require.NoError(t, err)

	_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.NoError(t, err)

	cr := <-captured
	for _, key := range []string{
		"voice",
		"seed",
		"speed",
		"duration",
		"num_step",
		"steps",
		"guidance_scale",
		"t_shift",
		"chunk_duration",
		"chunk_threshold",
	} {
		require.NotContains(t, cr.body, key)
	}
	require.Equal(t, false, cr.body["denoise"])
	require.Equal(t, false, cr.body["preprocess_prompt"])
}

func TestSynthesizeProfileParams(t *testing.T) {
	t.Parallel()

	wav := fixtureWAV(t)
	tests := []struct {
		name    string
		params  omnivoice.Params
		want    map[string]any
		notWant []string
	}{
		{
			name: "sampler and chunking fields forwarded",
			params: omnivoice.Params{
				Seed:             ptr(int64(42)),
				Steps:            ptr(8),
				GuidanceScale:    ptr(1.5),
				TShift:           ptr(0.2),
				Denoise:          true,
				PreprocessPrompt: false,
				ChunkDuration:    ptr(12.5),
				ChunkThreshold:   ptr(0.7),
				Duration:         ptr(2.5),
			},
			want: map[string]any{
				"seed":              float64(42),
				"num_step":          float64(8),
				"guidance_scale":    1.5,
				"t_shift":           0.2,
				"denoise":           true,
				"preprocess_prompt": false,
				"chunk_duration":    12.5,
				"chunk_threshold":   0.7,
				"duration":          2.5,
			},
			notWant: []string{"steps"},
		},
		{
			name: "num_step wins over steps alias",
			params: omnivoice.Params{
				NumStep:          ptr(4),
				Steps:            ptr(9),
				Denoise:          true,
				PreprocessPrompt: true,
			},
			want: map[string]any{
				"num_step":          float64(4),
				"denoise":           true,
				"preprocess_prompt": true,
			},
			notWant: []string{"steps"},
		},
		{
			name:    "boolean defaults are explicit false",
			params:  omnivoice.Params{},
			want:    map[string]any{"denoise": false, "preprocess_prompt": false},
			notWant: []string{"steps"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			captured := make(chan capturedTTS, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				cr, err := captureTTSRequest(r)
				if err != nil {
					t.Errorf("capture request: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				captured <- cr
				_, _ = w.Write(wav)
			}))
			t.Cleanup(server.Close)

			params := tc.params
			params.ResponseFormat = "wav"
			synth, err := omnivoice.New(omnivoice.Config{
				Endpoint: server.URL,
				Params:   params,
			})
			require.NoError(t, err)

			_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
			require.NoError(t, err)

			cr := <-captured
			for key, want := range tc.want {
				require.Equal(t, want, cr.body[key], "field %s", key)
			}
			for _, key := range tc.notWant {
				require.NotContains(t, cr.body, key)
			}
		})
	}
}

func TestSynthesizeSpeedValidation(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)

	tests := []struct {
		name  string
		speed float64
	}{
		{name: "below minimum", speed: 0.24},
		{name: "negative", speed: -1},
		{name: "above maximum", speed: 4.01},
		{name: "nan", speed: math.NaN()},
		{name: "positive infinity", speed: math.Inf(1)},
		{name: "negative infinity", speed: math.Inf(-1)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{
				Text:  "Hello",
				Speed: tc.speed,
			})
			require.ErrorIs(t, err, ports.ErrInvalidRequest)
		})
	}
	require.Zero(t, calls.Load())
}

func TestSynthesizeEmptyText(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)

	tests := []struct {
		name string
		text string
	}{
		{name: "empty", text: ""},
		{name: "whitespace", text: " \n\t "},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: tc.text})
			require.ErrorIs(t, err, ports.ErrInvalidRequest)
		})
	}
	require.Zero(t, calls.Load())
}

func TestSynthesizeInvalidWAV(t *testing.T) {
	t.Parallel()

	valid := fixtureWAV(t)
	tests := []struct {
		name string
		body []byte
	}{
		{name: "garbage", body: []byte("not a wav file")},
		{name: "empty body", body: []byte{}},
		{name: "truncated header", body: valid[:20]},
		{name: "truncated data", body: valid[:len(valid)-1]},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(tc.body)
			}))
			t.Cleanup(server.Close)

			synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL, Params: wavParams()})
			require.NoError(t, err)

			_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
			require.ErrorIs(t, err, ports.ErrProviderUnavailable)
		})
	}
}

func TestSynthesizeStatusErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		body    string
		wantErr error
	}{
		{name: "unauthorized", status: 401, body: `{"error":"bad key"}`, wantErr: ports.ErrProviderUnauthorized},
		{name: "forbidden", status: 403, body: `{}`, wantErr: ports.ErrProviderUnauthorized},
		{name: "rate limited", status: 429, body: `{}`, wantErr: ports.ErrRateLimited},
		{name: "bad request", status: 400, body: `{"error":"invalid input"}`, wantErr: ports.ErrInvalidRequest},
		{name: "payload too large", status: 413, body: `{}`, wantErr: ports.ErrInvalidRequest},
		{name: "unsupported media type", status: 415, body: `{}`, wantErr: ports.ErrInvalidRequest},
		{name: "not found", status: 404, body: `{}`, wantErr: ports.ErrInvalidRequest},
		{name: "server error", status: 500, body: `{}`, wantErr: ports.ErrProviderUnavailable},
		{name: "service unavailable", status: 503, body: `{}`, wantErr: ports.ErrProviderUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(server.Close)

			synth, err := omnivoice.New(omnivoice.Config{
				Endpoint: server.URL,
				Secret:   "test-secret",
			})
			require.NoError(t, err)

			_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
			require.ErrorIs(t, err, tc.wantErr)
			require.NotContains(t, err.Error(), "test-secret")
		})
	}
}

func TestSynthesizeStatusErrorRedactsSecretAndCapsSnippet(t *testing.T) {
	t.Parallel()

	const secret = "omni-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(
			w,
			"rejected auth="+r.Header.Get("Authorization")+" "+strings.Repeat("x", 5000),
		)
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL, Secret: secret})
	require.NoError(t, err)

	_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.NotContains(t, err.Error(), secret)
	require.Contains(t, err.Error(), "[redacted]")
	require.LessOrEqual(t, strings.Count(err.Error(), "x"), httpx.MaxSnippetRunes)

	_, err = synth.SynthesizeStream(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.NotContains(t, err.Error(), secret)
	require.Contains(t, err.Error(), "[redacted]")
	require.LessOrEqual(t, strings.Count(err.Error(), "x"), httpx.MaxSnippetRunes)
}

func TestSynthesizeNetworkError(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: url})
	require.NoError(t, err)

	_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
}

func TestSynthesizeContextErrors(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	t.Cleanup(cancelExpired)

	tests := []struct {
		name    string
		ctx     context.Context
		wantErr error
	}{
		{name: "canceled", ctx: canceled, wantErr: context.Canceled},
		{name: "deadline exceeded", ctx: expired, wantErr: context.DeadlineExceeded},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := synth.Synthesize(tc.ctx, ports.SynthesizeRequest{Text: "Hello"})
			require.ErrorIs(t, err, tc.wantErr)
			require.NotErrorIs(t, err, ports.ErrProviderUnavailable)
		})
	}
}

func TestSynthesizeInFlightCancellation(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	done := make(chan error, 1)
	go func() {
		_, err := synth.Synthesize(ctx, ports.SynthesizeRequest{Text: "Hello"})
		done <- err
	}()
	<-started
	cancel()

	err = <-done
	close(release)
	require.ErrorIs(t, err, context.Canceled)
}

func TestCloseIdempotent(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)
	require.NoError(t, synth.Close())
	require.NoError(t, synth.Close())
}

func TestFactoryRegistryBuild(t *testing.T) {
	t.Parallel()

	t.Run("build with empty model and default params", func(t *testing.T) {
		t.Parallel()

		wav := fixtureWAV(t)
		captured := make(chan capturedTTS, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cr, err := captureTTSRequest(r)
			if err != nil {
				t.Errorf("capture request: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			captured <- cr
			_, _ = w.Write(wav)
		}))
		t.Cleanup(server.Close)

		registry := engines.NewRegistry[ports.Synthesizer](engines.EngineTTS)
		require.NoError(t, registry.Register(omnivoice.TTSDescriptor(), omnivoice.NewSynthesizer))

		listed := registry.List()
		require.Len(t, listed, 1)
		require.Equal(t, omnivoice.TTSDescriptor(), listed[0])

		profile := engines.Profile{
			ID:       "omnivoice-local",
			Engine:   omnivoice.EngineID,
			Type:     engines.EngineTTS,
			Endpoint: server.URL,
			Model:    "",
			Params: json.RawMessage(
				`{"instructions":"mita","language":"ru","voice":"profile-voice","response_format":"wav","speed":1.25,"unknown_field":1}`,
			),
		}
		synth, err := registry.Build(context.Background(), profile, engines.BuildDeps{
			HTTPClient: server.Client(),
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = synth.Close() })

		clip, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Привет"})
		require.NoError(t, err)
		assertFixtureClip(t, clip)

		cr := <-captured
		require.Equal(t, "/v1/audio/speech", cr.path)
		require.Empty(t, cr.auth)
		require.Equal(t, "Привет", cr.body["input"])
		require.Equal(t, "mita", cr.body["instructions"])
		require.Equal(t, "ru", cr.body["language"])
		require.Equal(t, "profile-voice", cr.body["voice"])
		require.Equal(t, "wav", cr.body["response_format"])
		require.Equal(t, 1.25, cr.body["speed"])
		require.NotContains(t, cr.body, "model")
	})

	tests := []struct {
		name    string
		profile engines.Profile
		wantErr error
	}{
		{
			name: "empty endpoint rejected",
			profile: engines.Profile{
				ID:     "omnivoice-local",
				Engine: omnivoice.EngineID,
				Type:   engines.EngineTTS,
			},
			wantErr: ports.ErrInvalidRequest,
		},
		{
			name: "mp3 response format rejected",
			profile: engines.Profile{
				ID:       "omnivoice-local",
				Engine:   omnivoice.EngineID,
				Type:     engines.EngineTTS,
				Endpoint: "http://example.test",
				Params:   json.RawMessage(`{"response_format":"mp3"}`),
			},
			wantErr: ports.ErrUnsupportedCapability,
		},
		{
			name: "invalid params type rejected",
			profile: engines.Profile{
				ID:       "omnivoice-local",
				Engine:   omnivoice.EngineID,
				Type:     engines.EngineTTS,
				Endpoint: "http://example.test",
				Params:   json.RawMessage(`{"seed":"not-a-number"}`),
			},
			wantErr: ports.ErrInvalidRequest,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			registry := engines.NewRegistry[ports.Synthesizer](engines.EngineTTS)
			require.NoError(t, registry.Register(omnivoice.TTSDescriptor(), omnivoice.NewSynthesizer))
			synth, err := registry.Build(context.Background(), tc.profile, engines.BuildDeps{})
			require.Nil(t, synth)
			require.True(t, errors.Is(err, engines.ErrEngineBuild))
			require.ErrorIs(t, err, tc.wantErr)
		})
	}

	t.Run("nil params use defaults", func(t *testing.T) {
		t.Parallel()

		synth, err := omnivoice.NewSynthesizer(context.Background(), engines.BuildConfig{
			Profile: engines.Profile{
				ID:       "omnivoice-local",
				Engine:   omnivoice.EngineID,
				Type:     engines.EngineTTS,
				Endpoint: "http://example.test",
			},
		})
		require.NoError(t, err)
		require.NotNil(t, synth)
		require.NoError(t, synth.Close())
	})
}

func TestSynthesizeOneShotShortTimeout(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	synth, err := omnivoice.New(
		omnivoice.Config{Endpoint: server.URL},
		omnivoice.WithTimeout(30*time.Millisecond),
	)
	require.NoError(t, err)

	started := time.Now()
	_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.Less(t, time.Since(started), 2*time.Second)
}

func TestSynthesizeStreamWAVShortTimeout(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	synth, err := omnivoice.New(
		omnivoice.Config{Endpoint: server.URL, Params: wavParams()},
		omnivoice.WithTimeout(30*time.Millisecond),
	)
	require.NoError(t, err)

	started := time.Now()
	_, err = synth.SynthesizeStream(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.Less(t, time.Since(started), 2*time.Second)
}

func TestSynthesizeStreamPCMIdleTimeout(t *testing.T) {
	t.Parallel()

	chunk := encodePCMSamples([]float32{0.5, -0.5})
	serverCanceled := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(chunk)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(serverCanceled)
		case <-release:
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	synth, err := omnivoice.New(
		omnivoice.Config{Endpoint: server.URL},
		omnivoice.WithStreamIdleTimeout(30*time.Millisecond),
	)
	require.NoError(t, err)
	stream, err := synth.SynthesizeStream(
		context.Background(),
		ports.SynthesizeRequest{Text: "Hello"},
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	first, err := recvChunk(t, stream)
	require.NoError(t, err)
	require.Equal(t, []float32{0.5, -0.5}, first.Samples)

	_, err = recvChunk(t, stream)
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.ErrorIs(t, err, httpx.ErrIdleTimeout)
	require.Contains(t, err.Error(), "idle timeout")

	select {
	case <-serverCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("server request was not canceled on idle timeout")
	}
}

func TestSynthesizeStreamPCMIdleTimeoutResetsOnChunks(t *testing.T) {
	t.Parallel()

	const (
		chunks      = 12
		interval    = 50 * time.Millisecond
		idleTimeout = 500 * time.Millisecond
	)
	chunk := encodePCMSamples([]float32{0.5, -0.5})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		for range chunks {
			_, _ = w.Write(chunk)
			flusher.Flush()
			select {
			case <-time.After(interval):
			case <-r.Context().Done():
				return
			}
		}
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(
		omnivoice.Config{Endpoint: server.URL},
		omnivoice.WithStreamIdleTimeout(idleTimeout),
	)
	require.NoError(t, err)
	stream, err := synth.SynthesizeStream(
		context.Background(),
		ports.SynthesizeRequest{Text: "Hello"},
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	started := time.Now()
	total := 0
	for {
		chunk, err := recvChunk(t, stream)
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		total += len(chunk.Samples)
	}
	require.Greater(t, time.Since(started), idleTimeout)
	require.Equal(t, chunks*2, total)
}

func TestWithTimeoutPreservesHTTPClient(t *testing.T) {
	t.Parallel()

	wav := fixtureWAV(t)
	headerSeen := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headerSeen <- r.Header.Get("X-Test-Transport")
		_, _ = w.Write(wav)
	}))
	t.Cleanup(server.Close)

	base := server.Client()
	base.Transport = &headerTransport{base: base.Transport}
	base.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }

	synth, err := omnivoice.New(
		omnivoice.Config{Endpoint: server.URL, Params: wavParams()},
		omnivoice.WithHTTPClient(base),
		omnivoice.WithTimeout(3*time.Second),
	)
	require.NoError(t, err)

	clip, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.NoError(t, err)
	assertFixtureClip(t, clip)
	require.Equal(t, "preserved", <-headerSeen)
	require.Zero(t, base.Timeout)
}

func TestWithTimeoutAndNilHTTPClient(t *testing.T) {
	t.Parallel()

	wav := fixtureWAV(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(wav)
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(
		omnivoice.Config{Endpoint: server.URL, Params: wavParams()},
		omnivoice.WithHTTPClient(nil),
		omnivoice.WithTimeout(3*time.Second),
	)
	require.NoError(t, err)

	clip, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.NoError(t, err)
	assertFixtureClip(t, clip)
}

type headerTransport struct {
	base http.RoundTripper
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("X-Test-Transport", "preserved")
	return t.base.RoundTrip(clone)
}

func TestSynthesizeSpeedPrecedence(t *testing.T) {
	t.Parallel()

	pcm := fixturePCM()
	tests := []struct {
		name      string
		params    omnivoice.Params
		reqSpeed  float64
		wantSpeed any
	}{
		{
			name: "omitted when neither profile nor request sets speed",
		},
		{
			name:      "profile speed used when request speed unset",
			params:    omnivoice.Params{Speed: ptr(1.5)},
			wantSpeed: 1.5,
		},
		{
			name:      "request speed overrides profile speed",
			params:    omnivoice.Params{Speed: ptr(1.5)},
			reqSpeed:  2.25,
			wantSpeed: 2.25,
		},
		{
			name:      "request minimum overrides profile maximum",
			params:    omnivoice.Params{Speed: ptr(4.0)},
			reqSpeed:  0.25,
			wantSpeed: 0.25,
		},
		{
			name:      "request maximum overrides profile minimum",
			params:    omnivoice.Params{Speed: ptr(0.25)},
			reqSpeed:  4.0,
			wantSpeed: 4.0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			captured := make(chan capturedTTS, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				cr, err := captureTTSRequest(r)
				if err != nil {
					t.Errorf("capture request: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				captured <- cr
				_, _ = w.Write(pcm)
			}))
			t.Cleanup(server.Close)

			synth, err := omnivoice.New(omnivoice.Config{
				Endpoint: server.URL,
				Params:   tc.params,
			})
			require.NoError(t, err)

			clip, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{
				Text:  "Hello",
				Speed: tc.reqSpeed,
			})
			require.NoError(t, err)
			assertFixtureClip(t, clip)

			cr := <-captured
			require.Equal(t, "pcm", cr.body["response_format"])
			require.Equal(t, "audio/pcm", cr.accept)
			if tc.wantSpeed == nil {
				require.NotContains(t, cr.body, "speed")
				return
			}
			require.Equal(t, tc.wantSpeed, cr.body["speed"])
		})
	}
}

func encodePCMSamples(samples []float32) []byte {
	data := make([]byte, len(samples)*2)
	for i, sample := range samples {
		value := int16(math.Round(float64(sample) * 32768))
		binary.LittleEndian.PutUint16(data[2*i:], uint16(value))
	}
	return data
}

type streamRecvResult struct {
	chunk ports.AudioChunk
	err   error
}

func recvChunk(t *testing.T, stream ports.AudioClipStream) (ports.AudioChunk, error) {
	t.Helper()
	done := make(chan streamRecvResult, 1)
	go func() {
		chunk, err := stream.Recv()
		done <- streamRecvResult{chunk: chunk, err: err}
	}()
	select {
	case res := <-done:
		return res.chunk, res.err
	case <-time.After(2 * time.Second):
		t.Fatal("Recv blocked")
		return ports.AudioChunk{}, nil
	}
}

func TestSynthesizeStreamPCMIncremental(t *testing.T) {
	t.Parallel()

	firstPCM := encodePCMSamples([]float32{0.5, -0.5})
	secondPCM := encodePCMSamples([]float32{0.25, 0})
	allowSecond := make(chan struct{})
	var allowOnce sync.Once
	allow := func() { allowOnce.Do(func() { close(allowSecond) }) }
	t.Cleanup(allow)

	captured := make(chan capturedTTS, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cr, err := captureTTSRequest(r)
		if err != nil {
			t.Errorf("capture request: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		captured <- cr
		w.Header().Set("Content-Type", "audio/pcm")
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		_, _ = w.Write(firstPCM)
		flusher.Flush()
		select {
		case <-allowSecond:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write(secondPCM)
		flusher.Flush()
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{
		Endpoint: server.URL,
		Secret:   "stream-secret",
		Params: omnivoice.Params{
			ResponseFormat: "pcm",
			Voice:          "profile-voice",
			Speed:          ptr(1.5),
		},
	})
	require.NoError(t, err)
	streamingSynth, ok := ports.Synthesizer(synth).(ports.StreamingSynthesizer)
	require.True(t, ok)

	stream, err := streamingSynth.SynthesizeStream(context.Background(), ports.SynthesizeRequest{
		Text:  "Hello",
		Voice: "request-voice",
		Speed: 2.0,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	first, err := recvChunk(t, stream)
	require.NoError(t, err)
	require.Equal(t, []float32{0.5, -0.5}, first.Samples)
	require.Equal(t, 24000, first.SampleRate)

	cr := <-captured
	require.Equal(t, http.MethodPost, cr.method)
	require.Equal(t, "/v1/audio/speech", cr.path)
	require.Equal(t, "audio/pcm", cr.accept)
	require.Equal(t, "Bearer stream-secret", cr.auth)
	require.Equal(t, "Hello", cr.body["input"])
	require.Equal(t, "pcm", cr.body["response_format"])
	require.Equal(t, "request-voice", cr.body["voice"])
	require.Equal(t, 2.0, cr.body["speed"])
	require.Equal(t, "ru", cr.body["language"])

	allow()
	second, err := recvChunk(t, stream)
	require.NoError(t, err)
	require.Equal(t, []float32{0.25, 0}, second.Samples)
	require.Equal(t, 24000, second.SampleRate)

	_, err = recvChunk(t, stream)
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())
}

func TestSynthesizeStreamPCMOddBytesAcrossReads(t *testing.T) {
	t.Parallel()

	data := encodePCMSamples([]float32{0.5, -0.5, 0.25})
	require.Len(t, data, 6)
	allowSecond := make(chan struct{})
	var allowOnce sync.Once
	allow := func() { allowOnce.Do(func() { close(allowSecond) }) }
	t.Cleanup(allow)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		_, _ = w.Write(data[:3])
		flusher.Flush()
		select {
		case <-allowSecond:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write(data[3:])
		flusher.Flush()
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)
	stream, err := synth.SynthesizeStream(
		context.Background(),
		ports.SynthesizeRequest{Text: "Hello"},
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	first, err := recvChunk(t, stream)
	require.NoError(t, err)
	require.Equal(t, []float32{0.5}, first.Samples)

	allow()
	second, err := recvChunk(t, stream)
	require.NoError(t, err)
	require.Equal(t, []float32{-0.5, 0.25}, second.Samples)

	_, err = recvChunk(t, stream)
	require.ErrorIs(t, err, io.EOF)
}

func TestSynthesizeStreamPCMTrailingOddByte(t *testing.T) {
	t.Parallel()

	allowTail := make(chan struct{})
	var allowOnce sync.Once
	allow := func() { allowOnce.Do(func() { close(allowTail) }) }
	t.Cleanup(allow)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(encodePCMSamples([]float32{0.5}))
		w.(http.Flusher).Flush()
		select {
		case <-allowTail:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte{0x7f})
		w.(http.Flusher).Flush()
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)
	stream, err := synth.SynthesizeStream(
		context.Background(),
		ports.SynthesizeRequest{Text: "Hello"},
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	first, err := recvChunk(t, stream)
	require.NoError(t, err)
	require.Equal(t, []float32{0.5}, first.Samples)

	allow()
	_, err = recvChunk(t, stream)
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.Contains(t, err.Error(), "odd pcm")
}

func TestSynthesizeStreamPCMCloseCancelsRequest(t *testing.T) {
	t.Parallel()

	chunk := encodePCMSamples([]float32{0.5, -0.5})
	serverCanceled := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(chunk)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(serverCanceled)
		case <-release:
		}
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)
	stream, err := synth.SynthesizeStream(
		context.Background(),
		ports.SynthesizeRequest{Text: "Hello"},
	)
	require.NoError(t, err)

	first, err := recvChunk(t, stream)
	require.NoError(t, err)
	require.Equal(t, []float32{0.5, -0.5}, first.Samples)

	blocked := make(chan streamRecvResult, 1)
	go func() {
		c, e := stream.Recv()
		blocked <- streamRecvResult{chunk: c, err: e}
	}()
	time.Sleep(20 * time.Millisecond)
	require.NoError(t, stream.Close())
	require.NoError(t, stream.Close())

	select {
	case res := <-blocked:
		require.ErrorIs(t, res.err, io.EOF)
	case <-time.After(2 * time.Second):
		t.Fatal("Recv did not unblock after Close")
	}
	select {
	case <-serverCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("server request was not canceled")
	}
	unblock()
}

func TestSynthesizeStreamPCMContextCancel(t *testing.T) {
	t.Parallel()

	chunk := encodePCMSamples([]float32{0.25})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(chunk)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := synth.SynthesizeStream(
		ctx,
		ports.SynthesizeRequest{Text: "Hello"},
	)
	require.NoError(t, err)

	first, err := recvChunk(t, stream)
	require.NoError(t, err)
	require.Equal(t, []float32{0.25}, first.Samples)

	cancel()
	_, err = recvChunk(t, stream)
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, ports.ErrProviderUnavailable)
	require.NoError(t, stream.Close())
	unblock()
}

func TestSynthesizeStreamStatusErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		wantErr error
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, wantErr: ports.ErrProviderUnauthorized},
		{name: "rate limited", status: http.StatusTooManyRequests, wantErr: ports.ErrRateLimited},
		{name: "server error", status: http.StatusInternalServerError, wantErr: ports.ErrProviderUnavailable},
		{name: "bad request", status: http.StatusBadRequest, wantErr: ports.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, `{"error":"stream error"}`)
			}))
			t.Cleanup(server.Close)

			synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
			require.NoError(t, err)
			stream, err := synth.SynthesizeStream(
				context.Background(),
				ports.SynthesizeRequest{Text: "Hello"},
			)
			require.Nil(t, stream)
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

func TestSynthesizeStreamWAVSingleChunk(t *testing.T) {
	t.Parallel()

	wav := fixtureWAV(t)
	captured := make(chan capturedTTS, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cr, err := captureTTSRequest(r)
		if err != nil {
			t.Errorf("capture request: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		captured <- cr
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(wav)
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL, Params: wavParams()})
	require.NoError(t, err)
	stream, err := synth.SynthesizeStream(
		context.Background(),
		ports.SynthesizeRequest{Text: "Hello"},
	)
	require.NoError(t, err)

	chunk, err := recvChunk(t, stream)
	require.NoError(t, err)
	assertFixtureClip(t, ports.AudioClip{
		Samples:    chunk.Samples,
		SampleRate: chunk.SampleRate,
		Channels:   1,
	})
	_, err = recvChunk(t, stream)
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())
	require.NoError(t, stream.Close())

	cr := <-captured
	require.Equal(t, "audio/wav", cr.accept)
	require.Equal(t, "wav", cr.body["response_format"])
}

func TestSynthesizePCMOneShot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		params omnivoice.Params
	}{
		{name: "default format is pcm"},
		{name: "explicit pcm", params: omnivoice.Params{ResponseFormat: "pcm"}},
		{name: "uppercase pcm", params: omnivoice.Params{ResponseFormat: " PCM "}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			captured := make(chan capturedTTS, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				cr, err := captureTTSRequest(r)
				if err != nil {
					t.Errorf("capture request: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				captured <- cr
				w.Header().Set("Content-Type", "audio/pcm")
				_, _ = w.Write(fixturePCM())
			}))
			t.Cleanup(server.Close)

			synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL, Params: tc.params})
			require.NoError(t, err)
			clip, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
			require.NoError(t, err)
			assertFixtureClip(t, clip)
			require.Equal(t, 1, clip.Channels)

			cr := <-captured
			require.Equal(t, "pcm", cr.body["response_format"])
			require.Equal(t, "audio/pcm", cr.accept)
		})
	}
}

func TestSynthesizePCMOneShotOddPayload(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte{0x01, 0x02, 0x03})
	}))
	t.Cleanup(server.Close)

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)
	_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.Contains(t, err.Error(), "odd pcm")
}
