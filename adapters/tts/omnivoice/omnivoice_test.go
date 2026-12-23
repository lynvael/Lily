package omnivoice_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/tts/omnivoice"
	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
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
	require.False(t, desc.Capabilities.Streaming)
	require.Equal(t, []string{"ru"}, desc.Capabilities.Languages)
	require.Equal(t, []string{}, desc.Capabilities.Voices)
	require.Equal(t, []string{"wav"}, desc.Capabilities.Formats)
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
			name:    "pcm response format unsupported",
			cfg:     omnivoice.Config{Endpoint: "http://example.test", Params: omnivoice.Params{ResponseFormat: "pcm"}},
			wantErr: ports.ErrUnsupportedCapability,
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
			wantVoice:      "mita",
			wantInstr:      "mita",
			wantFormat:     "wav",
		},
		{
			name:         "no secret and no optional fields",
			text:         "Hello",
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantVoice:    "mita",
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
			name:         "profile language normalized",
			params:       omnivoice.Params{Language: "en-US"},
			text:         "Hello",
			wantPath:     "/v1/audio/speech",
			wantLanguage: "en",
			wantVoice:    "mita",
			wantInstr:    "mita",
			wantFormat:   "wav",
		},
		{
			name:         "speed forwarded",
			text:         "Hello",
			speed:        1.5,
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantVoice:    "mita",
			wantInstr:    "mita",
			wantFormat:   "wav",
		},
		{
			name:         "minimum speed forwarded",
			text:         "Hello",
			speed:        0.25,
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantVoice:    "mita",
			wantInstr:    "mita",
			wantFormat:   "wav",
		},
		{
			name:         "maximum speed forwarded",
			text:         "Hello",
			speed:        4.0,
			wantPath:     "/v1/audio/speech",
			wantLanguage: "ru",
			wantVoice:    "mita",
			wantInstr:    "mita",
			wantFormat:   "wav",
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
				w.Header().Set("Content-Type", "audio/wav")
				_, _ = w.Write(wav)
			}))
			t.Cleanup(server.Close)

			synth, err := omnivoice.New(omnivoice.Config{
				Endpoint: server.URL + tc.endpointSuffix,
				Secret:   tc.secret,
				Params:   tc.params,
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
			require.Equal(t, "audio/wav", cr.accept)

			require.Equal(t, tc.text, cr.body["input"])
			require.Equal(t, tc.wantLanguage, cr.body["language"])
			require.Equal(t, tc.wantVoice, cr.body["voice"])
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

	synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
	require.NoError(t, err)

	_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.NoError(t, err)

	cr := <-captured
	for _, key := range []string{
		"seed",
		"duration",
		"num_step",
		"steps",
		"guidance_scale",
		"t_shift",
		"denoise",
		"preprocess_prompt",
		"chunk_duration",
		"chunk_threshold",
	} {
		require.NotContains(t, cr.body, key)
	}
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
				Denoise:          ptr(true),
				PreprocessPrompt: ptr(false),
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
			name:    "num_step wins over steps alias",
			params:  omnivoice.Params{NumStep: ptr(4), Steps: ptr(9)},
			want:    map[string]any{"num_step": float64(4)},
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

			synth, err := omnivoice.New(omnivoice.Config{
				Endpoint: server.URL,
				Params:   tc.params,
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

			synth, err := omnivoice.New(omnivoice.Config{Endpoint: server.URL})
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

		desc, ok := registry.Lookup(omnivoice.EngineID)
		require.True(t, ok)
		require.Equal(t, omnivoice.TTSDescriptor(), desc)

		profile := engines.Profile{
			ID:       "omnivoice-local",
			Engine:   omnivoice.EngineID,
			Type:     engines.EngineTTS,
			Endpoint: server.URL,
			Model:    "",
			Params: json.RawMessage(
				`{"instructions":"mita","language":"ru","voice":"mita","response_format":"wav","unknown_field":1}`,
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
		require.Equal(t, "mita", cr.body["voice"])
		require.Equal(t, "wav", cr.body["response_format"])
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
			name: "pcm response format rejected",
			profile: engines.Profile{
				ID:       "omnivoice-local",
				Engine:   omnivoice.EngineID,
				Type:     engines.EngineTTS,
				Endpoint: "http://example.test",
				Params:   json.RawMessage(`{"response_format":"pcm"}`),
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
		omnivoice.Config{Endpoint: server.URL},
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
		omnivoice.Config{Endpoint: server.URL},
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
