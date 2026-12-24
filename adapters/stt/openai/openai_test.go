package openai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/stt/openai"
	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type capturedSTT struct {
	method      string
	path        string
	contentType string
	auth        string
	accept      string
	fields      map[string]string
	hasLanguage bool
	hasPrompt   bool
	filename    string
	file        []byte
}

func captureSTTRequest(r *http.Request) (capturedSTT, error) {
	cr := capturedSTT{
		method:      r.Method,
		path:        r.URL.Path,
		contentType: r.Header.Get("Content-Type"),
		auth:        r.Header.Get("Authorization"),
		accept:      r.Header.Get("Accept"),
		fields:      map[string]string{},
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		return capturedSTT{}, err
	}
	for name, values := range r.MultipartForm.Value {
		if len(values) > 0 {
			cr.fields[name] = values[0]
		}
	}
	_, cr.hasLanguage = r.MultipartForm.Value["language"]
	_, cr.hasPrompt = r.MultipartForm.Value["prompt"]

	file, header, err := r.FormFile("file")
	if err != nil {
		return capturedSTT{}, err
	}
	defer file.Close()
	cr.filename = header.Filename
	cr.file, err = io.ReadAll(file)
	if err != nil {
		return capturedSTT{}, err
	}
	return cr, nil
}

func validTranscribeRequest() ports.TranscribeRequest {
	return ports.TranscribeRequest{
		Audio: ports.AudioSegment{
			Samples:    []float32{0, 0.5, -0.5, 0.25},
			SampleRate: 16000,
		},
	}
}

func TestSTTDescriptor(t *testing.T) {
	t.Parallel()

	desc := openai.STTDescriptor()
	require.Equal(t, engines.EngineID("openai"), desc.EngineID)
	require.Equal(t, engines.EngineSTT, desc.Type)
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
		{name: "valid", cfg: openai.Config{Endpoint: "http://example.test/v1", Model: "whisper-1"}},
		{name: "empty endpoint", cfg: openai.Config{Model: "whisper-1"}, wantErr: ports.ErrInvalidRequest},
		{name: "blank endpoint", cfg: openai.Config{Endpoint: "  ", Model: "whisper-1"}, wantErr: ports.ErrInvalidRequest},
		{name: "empty model", cfg: openai.Config{Endpoint: "http://example.test/v1"}, wantErr: ports.ErrInvalidRequest},
		{name: "blank model", cfg: openai.Config{Endpoint: "http://example.test/v1", Model: "  "}, wantErr: ports.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr, err := openai.New(tc.cfg)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Nil(t, tr)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, tr)
			require.NoError(t, tr.Close())
		})
	}
}

func TestTranscribeRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		endpointSuffix string
		secret         string
		params         openai.Params
		language       string
		prompt         string
		wantPath       string
		wantAuth       string
		wantLanguage   string
		wantPrompt     string
	}{
		{
			name:           "defaults with trailing slash endpoint",
			endpointSuffix: "/v1/",
			secret:         "test-secret",
			wantPath:       "/v1/audio/transcriptions",
			wantAuth:       "Bearer test-secret",
		},
		{
			name:           "no secret and no optional fields",
			endpointSuffix: "/v1",
			wantPath:       "/v1/audio/transcriptions",
		},
		{
			name:           "request language overrides profile and normalizes",
			endpointSuffix: "/v1",
			params:         openai.Params{Language: "en-US"},
			language:       "ru-RU",
			wantPath:       "/v1/audio/transcriptions",
			wantLanguage:   "ru",
		},
		{
			name:           "profile language used and normalizes",
			endpointSuffix: "/v1",
			params:         openai.Params{Language: " de-DE "},
			wantPath:       "/v1/audio/transcriptions",
			wantLanguage:   "de",
		},
		{
			name:           "prompt forwarded trimmed",
			endpointSuffix: "/v1",
			language:       "en-US",
			prompt:         "  Lily, Morney  ",
			wantPath:       "/v1/audio/transcriptions",
			wantLanguage:   "en",
			wantPrompt:     "Lily, Morney",
		},
		{
			name:           "whitespace prompt omitted",
			endpointSuffix: "/v1",
			prompt:         "  \n\t ",
			wantPath:       "/v1/audio/transcriptions",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			captured := make(chan capturedSTT, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				cr, err := captureSTTRequest(r)
				if err != nil {
					t.Errorf("capture request: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				captured <- cr
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"text":"  hello world \n"}`)
			}))
			t.Cleanup(server.Close)

			tr, err := openai.New(openai.Config{
				Endpoint: server.URL + tc.endpointSuffix,
				Model:    "whisper-1",
				Secret:   tc.secret,
				Params:   tc.params,
			})
			require.NoError(t, err)
			t.Cleanup(func() { _ = tr.Close() })

			req := validTranscribeRequest()
			req.Language = tc.language
			req.Prompt = tc.prompt

			got, err := tr.Transcribe(context.Background(), req)
			require.NoError(t, err)
			require.Equal(t, ports.Transcript{Text: "hello world", Language: ""}, got)

			cr := <-captured
			require.Equal(t, http.MethodPost, cr.method)
			require.Equal(t, tc.wantPath, cr.path)
			require.Equal(t, tc.wantAuth, cr.auth)
			require.Equal(t, "application/json", cr.accept)

			mediaType, _, err := mime.ParseMediaType(cr.contentType)
			require.NoError(t, err)
			require.Equal(t, "multipart/form-data", mediaType)

			require.Equal(t, "whisper-1", cr.fields["model"])
			require.Equal(t, "json", cr.fields["response_format"])
			require.Equal(t, tc.wantLanguage, cr.fields["language"])
			require.Equal(t, tc.wantLanguage != "", cr.hasLanguage)
			require.Equal(t, tc.wantPrompt, cr.fields["prompt"])
			require.Equal(t, tc.wantPrompt != "", cr.hasPrompt)

			require.Equal(t, "audio.wav", cr.filename)
			clip, err := audio.DecodeWAV(cr.file)
			require.NoError(t, err)
			require.Equal(t, 16000, clip.SampleRate)
			require.Len(t, clip.Samples, len(req.Audio.Samples))
			for i, want := range req.Audio.Samples {
				require.InDelta(t, want, clip.Samples[i], 1e-3)
			}
		})
	}
}

func TestTranscribeEmptyResponseText(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"text":"  \n"}`)
	}))
	t.Cleanup(server.Close)

	tr, err := openai.New(openai.Config{Endpoint: server.URL, Model: "whisper-1"})
	require.NoError(t, err)

	got, err := tr.Transcribe(context.Background(), validTranscribeRequest())
	require.NoError(t, err)
	require.Equal(t, ports.Transcript{Text: "", Language: ""}, got)
}

func TestTranscribeInvalidAudio(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	tr, err := openai.New(openai.Config{Endpoint: server.URL, Model: "whisper-1"})
	require.NoError(t, err)

	tests := []struct {
		name string
		seg  ports.AudioSegment
	}{
		{name: "empty samples", seg: ports.AudioSegment{SampleRate: 16000}},
		{name: "wrong sample rate", seg: ports.AudioSegment{Samples: []float32{0.1}, SampleRate: 48000}},
		{name: "zero sample rate", seg: ports.AudioSegment{Samples: []float32{0.1}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Audio: tc.seg})
			require.ErrorIs(t, err, ports.ErrInvalidRequest)
		})
	}
	require.Zero(t, calls.Load())
}

func TestTranscribeStatusErrors(t *testing.T) {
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
		{name: "bad request", status: 400, body: `{"error":"invalid model"}`, wantErr: ports.ErrInvalidRequest},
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

			tr, err := openai.New(openai.Config{
				Endpoint: server.URL,
				Model:    "whisper-1",
				Secret:   "test-secret",
			})
			require.NoError(t, err)

			_, err = tr.Transcribe(context.Background(), validTranscribeRequest())
			require.ErrorIs(t, err, tc.wantErr)
			require.NotContains(t, err.Error(), "test-secret")
		})
	}
}

func TestTranscribeStatusErrorRedactsSecretAndCapsSnippet(t *testing.T) {
	t.Parallel()

	const secret = "sk-stt-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(
			w,
			"rejected auth="+r.Header.Get("Authorization")+" "+strings.Repeat("x", 5000),
		)
	}))
	t.Cleanup(server.Close)

	tr, err := openai.New(openai.Config{Endpoint: server.URL, Model: "whisper-1", Secret: secret})
	require.NoError(t, err)

	_, err = tr.Transcribe(context.Background(), validTranscribeRequest())
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.NotContains(t, err.Error(), secret)
	require.Contains(t, err.Error(), "[redacted]")
	require.LessOrEqual(t, strings.Count(err.Error(), "x"), httpx.MaxSnippetRunes)
}

func TestTranscribeResponseTooLarge(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"text":"`)
		_, _ = io.WriteString(w, strings.Repeat("a", 1<<20))
		_, _ = io.WriteString(w, `"}`)
	}))
	t.Cleanup(server.Close)

	tr, err := openai.New(openai.Config{Endpoint: server.URL, Model: "whisper-1"})
	require.NoError(t, err)

	_, err = tr.Transcribe(context.Background(), validTranscribeRequest())
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.Contains(t, err.Error(), "response exceeds")
}

func TestTranscribeInvalidJSON(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	}))
	t.Cleanup(server.Close)

	tr, err := openai.New(openai.Config{Endpoint: server.URL, Model: "whisper-1"})
	require.NoError(t, err)

	_, err = tr.Transcribe(context.Background(), validTranscribeRequest())
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
}

func TestTranscribeNetworkError(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()

	tr, err := openai.New(openai.Config{Endpoint: url, Model: "whisper-1"})
	require.NoError(t, err)

	_, err = tr.Transcribe(context.Background(), validTranscribeRequest())
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
}

func TestTranscribeContextErrors(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	tr, err := openai.New(openai.Config{Endpoint: server.URL, Model: "whisper-1"})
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
			_, err := tr.Transcribe(tc.ctx, validTranscribeRequest())
			require.ErrorIs(t, err, tc.wantErr)
			require.NotErrorIs(t, err, ports.ErrProviderUnavailable)
		})
	}
}

func TestTranscribeInFlightCancellation(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
	}))
	t.Cleanup(server.Close)

	tr, err := openai.New(openai.Config{Endpoint: server.URL, Model: "whisper-1"})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	done := make(chan error, 1)
	go func() {
		_, err := tr.Transcribe(ctx, validTranscribeRequest())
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

	tr, err := openai.New(openai.Config{Endpoint: server.URL, Model: "whisper-1"})
	require.NoError(t, err)
	require.NoError(t, tr.Close())
	require.NoError(t, tr.Close())
}

func TestFactoryRegistryBuild(t *testing.T) {
	t.Parallel()

	t.Run("build resolves secret and parses params", func(t *testing.T) {
		t.Parallel()

		captured := make(chan capturedSTT, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cr, err := captureSTTRequest(r)
			if err != nil {
				t.Errorf("capture request: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			captured <- cr
			_, _ = io.WriteString(w, `{"text":"ok"}`)
		}))
		t.Cleanup(server.Close)

		registry := engines.NewRegistry[ports.Transcriber](engines.EngineSTT)
		require.NoError(t, registry.Register(openai.STTDescriptor(), openai.NewTranscriber))

		listed := registry.List()
		require.Len(t, listed, 1)
		require.Equal(t, openai.STTDescriptor(), listed[0])

		profile := engines.Profile{
			ID:       "openai-stt",
			Engine:   openai.EngineID,
			Type:     engines.EngineSTT,
			Endpoint: server.URL + "/v1",
			Model:    "whisper-1",
			Params:   json.RawMessage(`{"language":"en-US","unknown_field":true}`),
		}
		deps := engines.BuildDeps{
			HTTPClient: server.Client(),
			Secrets:    staticSecrets{"LILY_STT_OPENAI_STT": "factory-secret"},
		}
		tr, err := registry.Build(context.Background(), profile, deps)
		require.NoError(t, err)
		t.Cleanup(func() { _ = tr.Close() })

		got, err := tr.Transcribe(context.Background(), validTranscribeRequest())
		require.NoError(t, err)
		require.Equal(t, ports.Transcript{Text: "ok"}, got)

		cr := <-captured
		require.Equal(t, "Bearer factory-secret", cr.auth)
		require.Equal(t, "en", cr.fields["language"])
		require.Equal(t, "whisper-1", cr.fields["model"])
	})

	tests := []struct {
		name    string
		profile engines.Profile
	}{
		{
			name: "empty model rejected",
			profile: engines.Profile{
				ID:       "openai-stt",
				Engine:   openai.EngineID,
				Type:     engines.EngineSTT,
				Endpoint: "http://example.test/v1",
			},
		},
		{
			name: "invalid params rejected",
			profile: engines.Profile{
				ID:       "openai-stt",
				Engine:   openai.EngineID,
				Type:     engines.EngineSTT,
				Endpoint: "http://example.test/v1",
				Model:    "whisper-1",
				Params:   json.RawMessage(`{"language":5}`),
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			registry := engines.NewRegistry[ports.Transcriber](engines.EngineSTT)
			require.NoError(t, registry.Register(openai.STTDescriptor(), openai.NewTranscriber))
			tr, err := registry.Build(context.Background(), tc.profile, engines.BuildDeps{})
			require.Nil(t, tr)
			require.True(t, errors.Is(err, engines.ErrEngineBuild))
			require.ErrorIs(t, err, ports.ErrInvalidRequest)
		})
	}

	t.Run("nil params use defaults", func(t *testing.T) {
		t.Parallel()

		tr, err := openai.NewTranscriber(context.Background(), engines.BuildConfig{
			Profile: engines.Profile{
				ID:       "openai-stt",
				Engine:   openai.EngineID,
				Type:     engines.EngineSTT,
				Endpoint: "http://example.test/v1",
				Model:    "whisper-1",
			},
		})
		require.NoError(t, err)
		require.NotNil(t, tr)
		require.NoError(t, tr.Close())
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

	headerSeen := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headerSeen <- r.Header.Get("X-Test-Transport")
		_, _ = io.WriteString(w, `{"text":"ok"}`)
	}))
	t.Cleanup(server.Close)

	base := server.Client()
	base.Transport = &headerTransport{base: base.Transport}
	base.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }

	tr, err := openai.New(
		openai.Config{Endpoint: server.URL, Model: "whisper-1"},
		openai.WithHTTPClient(base),
		openai.WithTimeout(3*time.Second),
	)
	require.NoError(t, err)

	got, err := tr.Transcribe(context.Background(), validTranscribeRequest())
	require.NoError(t, err)
	require.Equal(t, ports.Transcript{Text: "ok"}, got)
	require.Equal(t, "preserved", <-headerSeen)
	require.Zero(t, base.Timeout)
}

func TestTranscribeShortTimeout(t *testing.T) {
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

	tr, err := openai.New(
		openai.Config{Endpoint: server.URL, Model: "whisper-1"},
		openai.WithTimeout(30*time.Millisecond),
	)
	require.NoError(t, err)

	started := time.Now()
	_, err = tr.Transcribe(context.Background(), validTranscribeRequest())
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.Less(t, time.Since(started), 2*time.Second)
}

func TestWithTimeoutAndNilHTTPClient(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"text":"ok"}`)
	}))
	t.Cleanup(server.Close)

	tr, err := openai.New(
		openai.Config{Endpoint: server.URL, Model: "whisper-1"},
		openai.WithHTTPClient(nil),
		openai.WithTimeout(3*time.Second),
	)
	require.NoError(t, err)

	got, err := tr.Transcribe(context.Background(), validTranscribeRequest())
	require.NoError(t, err)
	require.Equal(t, ports.Transcript{Text: "ok"}, got)
}

type headerTransport struct {
	base http.RoundTripper
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("X-Test-Transport", "preserved")
	return t.base.RoundTrip(clone)
}
