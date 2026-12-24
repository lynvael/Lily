package openai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/tts/openai"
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

func assertFixtureClip(t *testing.T, clip ports.AudioClip) {
	t.Helper()
	require.Equal(t, responseSampleRate, clip.SampleRate)
	require.Equal(t, 1, clip.Channels)
	require.Len(t, clip.Samples, len(fixtureSamples))
	for i, want := range fixtureSamples {
		require.InDelta(t, want, clip.Samples[i], 1e-3)
	}
}

func TestTTSDescriptor(t *testing.T) {
	t.Parallel()

	desc := openai.TTSDescriptor()
	require.Equal(t, engines.EngineID("openai"), desc.EngineID)
	require.Equal(t, engines.EngineTTS, desc.Type)
	require.NotEmpty(t, desc.DisplayName)
	require.NotEmpty(t, desc.Description)
	require.False(t, desc.Capabilities.Streaming)
}

func TestNewValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		cfg     openai.Config
		wantErr error
	}{
		{name: "valid", cfg: openai.Config{Endpoint: "http://example.test/v1", Model: "tts-1"}},
		{name: "empty endpoint", cfg: openai.Config{Model: "tts-1"}, wantErr: ports.ErrInvalidRequest},
		{name: "blank endpoint", cfg: openai.Config{Endpoint: "  ", Model: "tts-1"}, wantErr: ports.ErrInvalidRequest},
		{name: "empty model", cfg: openai.Config{Endpoint: "http://example.test/v1"}, wantErr: ports.ErrInvalidRequest},
		{name: "blank model", cfg: openai.Config{Endpoint: "http://example.test/v1", Model: " "}, wantErr: ports.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synth, err := openai.New(tc.cfg)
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
		params         openai.Params
		voice          string
		speed          float64
		wantPath       string
		wantAuth       string
		wantVoice      string
		wantInstr      string
	}{
		{
			name:           "defaults with trailing slash endpoint",
			endpointSuffix: "/v1/",
			secret:         "test-secret",
			wantPath:       "/v1/audio/speech",
			wantAuth:       "Bearer test-secret",
			wantVoice:      "alloy",
		},
		{
			name:           "no secret and no optional fields",
			endpointSuffix: "/v1",
			wantPath:       "/v1/audio/speech",
			wantVoice:      "alloy",
		},
		{
			name:           "profile voice and instructions",
			endpointSuffix: "/v1",
			params:         openai.Params{Voice: " nova ", Instructions: " calm "},
			wantPath:       "/v1/audio/speech",
			wantVoice:      "nova",
			wantInstr:      "calm",
		},
		{
			name:           "request voice overrides profile",
			endpointSuffix: "/v1",
			params:         openai.Params{Voice: "nova"},
			voice:          "shimmer",
			wantPath:       "/v1/audio/speech",
			wantVoice:      "shimmer",
		},
		{
			name:           "blank instructions omitted",
			endpointSuffix: "/v1",
			params:         openai.Params{Instructions: "   "},
			wantPath:       "/v1/audio/speech",
			wantVoice:      "alloy",
		},
		{
			name:           "speed forwarded",
			endpointSuffix: "/v1",
			speed:          1.5,
			wantPath:       "/v1/audio/speech",
			wantVoice:      "alloy",
		},
		{
			name:           "minimum speed forwarded",
			endpointSuffix: "/v1",
			speed:          0.25,
			wantPath:       "/v1/audio/speech",
			wantVoice:      "alloy",
		},
		{
			name:           "maximum speed forwarded",
			endpointSuffix: "/v1",
			speed:          4.0,
			wantPath:       "/v1/audio/speech",
			wantVoice:      "alloy",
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

			synth, err := openai.New(openai.Config{
				Endpoint: server.URL + tc.endpointSuffix,
				Model:    "tts-1",
				Secret:   tc.secret,
				Params:   tc.params,
			})
			require.NoError(t, err)
			t.Cleanup(func() { _ = synth.Close() })

			clip, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{
				Text:  "Hello, Lily.",
				Voice: tc.voice,
				Speed: tc.speed,
			})
			require.NoError(t, err)
			assertFixtureClip(t, clip)

			cr := <-captured
			require.Equal(t, http.MethodPost, cr.method)
			require.Equal(t, tc.wantPath, cr.path)
			require.Equal(t, tc.wantAuth, cr.auth)
			require.Equal(t, "application/json", cr.contentType)
			require.Equal(t, "audio/wav", cr.accept)

			require.Equal(t, "tts-1", cr.body["model"])
			require.Equal(t, "Hello, Lily.", cr.body["input"])
			require.Equal(t, "wav", cr.body["response_format"])
			require.Equal(t, tc.wantVoice, cr.body["voice"])
			if tc.wantInstr == "" {
				require.NotContains(t, cr.body, "instructions")
			} else {
				require.Equal(t, tc.wantInstr, cr.body["instructions"])
			}
			if tc.speed == 0 {
				require.NotContains(t, cr.body, "speed")
			} else {
				require.Equal(t, tc.speed, cr.body["speed"])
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

	synth, err := openai.New(openai.Config{Endpoint: server.URL, Model: "tts-1"})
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

	synth, err := openai.New(openai.Config{Endpoint: server.URL, Model: "tts-1"})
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

			synth, err := openai.New(openai.Config{Endpoint: server.URL, Model: "tts-1"})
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
		{name: "bad request", status: 400, body: `{"error":"invalid voice"}`, wantErr: ports.ErrInvalidRequest},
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

			synth, err := openai.New(openai.Config{
				Endpoint: server.URL,
				Model:    "tts-1",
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

	const secret = "sk-tts-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(
			w,
			"rejected auth="+r.Header.Get("Authorization")+" "+strings.Repeat("x", 5000),
		)
	}))
	t.Cleanup(server.Close)

	synth, err := openai.New(openai.Config{Endpoint: server.URL, Model: "tts-1", Secret: secret})
	require.NoError(t, err)

	_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.NotContains(t, err.Error(), secret)
	require.Contains(t, err.Error(), "[redacted]")
	require.LessOrEqual(t, strings.Count(err.Error(), "x"), httpx.MaxSnippetRunes)
}

func TestSynthesizeResponseTooLarge(t *testing.T) {
	t.Parallel()

	const maxResponseBytes = 64 << 20
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = io.CopyN(w, zeroReader{}, maxResponseBytes+1)
	}))
	t.Cleanup(server.Close)

	synth, err := openai.New(openai.Config{Endpoint: server.URL, Model: "tts-1"})
	require.NoError(t, err)

	_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.Contains(t, err.Error(), "response exceeds")
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestSynthesizeNetworkError(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()

	synth, err := openai.New(openai.Config{Endpoint: url, Model: "tts-1"})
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

	synth, err := openai.New(openai.Config{Endpoint: server.URL, Model: "tts-1"})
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

	synth, err := openai.New(openai.Config{Endpoint: server.URL, Model: "tts-1"})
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

	synth, err := openai.New(openai.Config{Endpoint: server.URL, Model: "tts-1"})
	require.NoError(t, err)
	require.NoError(t, synth.Close())
	require.NoError(t, synth.Close())
}

func TestFactoryRegistryBuild(t *testing.T) {
	t.Parallel()

	t.Run("build resolves secret and parses params", func(t *testing.T) {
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
		require.NoError(t, registry.Register(openai.TTSDescriptor(), openai.NewSynthesizer))

		listed := registry.List()
		require.Len(t, listed, 1)
		require.Equal(t, openai.TTSDescriptor(), listed[0])

		profile := engines.Profile{
			ID:       "openai-tts",
			Engine:   openai.EngineID,
			Type:     engines.EngineTTS,
			Endpoint: server.URL + "/v1",
			Model:    "tts-1",
			Params:   json.RawMessage(`{"voice":"nova","instructions":"calm","unknown_field":1}`),
		}
		deps := engines.BuildDeps{
			HTTPClient: server.Client(),
			Secrets:    staticSecrets{"LILY_TTS_OPENAI_TTS": "factory-secret"},
		}
		synth, err := registry.Build(context.Background(), profile, deps)
		require.NoError(t, err)
		t.Cleanup(func() { _ = synth.Close() })

		clip, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hi"})
		require.NoError(t, err)
		assertFixtureClip(t, clip)

		cr := <-captured
		require.Equal(t, "Bearer factory-secret", cr.auth)
		require.Equal(t, "nova", cr.body["voice"])
		require.Equal(t, "calm", cr.body["instructions"])
		require.Equal(t, "tts-1", cr.body["model"])
		require.Equal(t, "Hi", cr.body["input"])
		require.Equal(t, "wav", cr.body["response_format"])
	})

	tests := []struct {
		name    string
		profile engines.Profile
	}{
		{
			name: "empty model rejected",
			profile: engines.Profile{
				ID:       "openai-tts",
				Engine:   openai.EngineID,
				Type:     engines.EngineTTS,
				Endpoint: "http://example.test/v1",
			},
		},
		{
			name: "empty endpoint rejected",
			profile: engines.Profile{
				ID:     "openai-tts",
				Engine: openai.EngineID,
				Type:   engines.EngineTTS,
				Model:  "tts-1",
			},
		},
		{
			name: "invalid params rejected",
			profile: engines.Profile{
				ID:       "openai-tts",
				Engine:   openai.EngineID,
				Type:     engines.EngineTTS,
				Endpoint: "http://example.test/v1",
				Model:    "tts-1",
				Params:   json.RawMessage(`{"voice":5}`),
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			registry := engines.NewRegistry[ports.Synthesizer](engines.EngineTTS)
			require.NoError(t, registry.Register(openai.TTSDescriptor(), openai.NewSynthesizer))
			synth, err := registry.Build(context.Background(), tc.profile, engines.BuildDeps{})
			require.Nil(t, synth)
			require.True(t, errors.Is(err, engines.ErrEngineBuild))
			require.ErrorIs(t, err, ports.ErrInvalidRequest)
		})
	}

	t.Run("nil params use defaults", func(t *testing.T) {
		t.Parallel()

		synth, err := openai.NewSynthesizer(context.Background(), engines.BuildConfig{
			Profile: engines.Profile{
				ID:       "openai-tts",
				Engine:   openai.EngineID,
				Type:     engines.EngineTTS,
				Endpoint: "http://example.test/v1",
				Model:    "tts-1",
			},
		})
		require.NoError(t, err)
		require.NotNil(t, synth)
		require.NoError(t, synth.Close())
	})
}

type staticSecrets map[string]string

func (s staticSecrets) Resolve(_ context.Context, ref string) (string, error) {
	value, ok := s[ref]
	if !ok {
		return "", errors.New("secret not found: " + ref)
	}
	return value, nil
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

	synth, err := openai.New(
		openai.Config{Endpoint: server.URL, Model: "tts-1"},
		openai.WithHTTPClient(base),
		openai.WithTimeout(3*time.Second),
	)
	require.NoError(t, err)

	clip, err := synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.NoError(t, err)
	assertFixtureClip(t, clip)
	require.Equal(t, "preserved", <-headerSeen)
	require.Zero(t, base.Timeout)
}

func TestSynthesizeShortTimeout(t *testing.T) {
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

	synth, err := openai.New(
		openai.Config{Endpoint: server.URL, Model: "tts-1"},
		openai.WithTimeout(30*time.Millisecond),
	)
	require.NoError(t, err)

	started := time.Now()
	_, err = synth.Synthesize(context.Background(), ports.SynthesizeRequest{Text: "Hello"})
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.Less(t, time.Since(started), 2*time.Second)
}

func TestWithTimeoutAndNilHTTPClient(t *testing.T) {
	t.Parallel()

	wav := fixtureWAV(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(wav)
	}))
	t.Cleanup(server.Close)

	synth, err := openai.New(
		openai.Config{Endpoint: server.URL, Model: "tts-1"},
		openai.WithHTTPClient(nil),
		openai.WithTimeout(3*time.Second),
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
