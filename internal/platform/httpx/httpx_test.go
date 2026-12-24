package httpx_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/httpx"
)

func TestSafeSnippet(t *testing.T) {
	t.Parallel()

	longRunes := strings.Repeat("ж", httpx.MaxSnippetRunes+25)
	tests := []struct {
		name   string
		raw    string
		secret string
		want   string
	}{
		{name: "empty body", raw: "  \n\t ", secret: "sk-secret", want: ""},
		{name: "trims whitespace", raw: "  bad request \n", secret: "sk-secret", want: "bad request"},
		{name: "empty secret leaves body", raw: "bad request", secret: "", want: "bad request"},
		{name: "redacts secret", raw: `{"error":"bad key sk-secret"}`, secret: "sk-secret", want: `{"error":"bad key [redacted]"}`},
		{name: "redacts every occurrence", raw: "sk-secret sk-secret", secret: "sk-secret", want: "[redacted] [redacted]"},
		{name: "caps runes", raw: longRunes, secret: "", want: strings.Repeat("ж", httpx.MaxSnippetRunes)},
		{
			name:   "redacts before truncation",
			raw:    strings.Repeat("a", httpx.MaxSnippetRunes-3) + "sk-secret",
			secret: "sk-secret",
			want:   strings.Repeat("a", httpx.MaxSnippetRunes-3) + "[re",
		},
		{
			name:   "redaction marker cut by cap",
			raw:    strings.Repeat("b", httpx.MaxSnippetRunes-2) + "sk-secret",
			secret: "sk-secret",
			want:   strings.Repeat("b", httpx.MaxSnippetRunes-2) + "[r",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := httpx.SafeSnippet(tc.raw, tc.secret)
			require.Equal(t, tc.want, got)
			require.LessOrEqual(t, len([]rune(got)), httpx.MaxSnippetRunes)
			if tc.secret != "" {
				require.NotContains(t, got, tc.secret)
			}
		})
	}
}

func TestErrorSnippet(t *testing.T) {
	t.Parallel()

	t.Run("reads and closes body", func(t *testing.T) {
		t.Parallel()
		resp := &http.Response{
			Body: io.NopCloser(strings.NewReader(`{"error":"bad sk-secret"}`)),
		}
		require.Equal(t, `{"error":"bad [redacted]"}`, httpx.ErrorSnippet(resp, "sk-secret"))
		_, err := resp.Body.Read(make([]byte, 1))
		require.ErrorIs(t, err, io.EOF)
	})

	t.Run("caps read bytes", func(t *testing.T) {
		t.Parallel()
		body := io.NopCloser(strings.NewReader(strings.Repeat("a", httpx.MaxErrorSnippetBytes*2)))
		got := httpx.ErrorSnippet(&http.Response{Body: body}, "")
		require.Len(t, got, httpx.MaxSnippetRunes)
	})

	t.Run("secret spanning read boundary is redacted", func(t *testing.T) {
		t.Parallel()
		const secret = "sk-boundary-secret-0123456789"
		const boundaryPrefix = 8
		filler := strings.Repeat(" ", httpx.MaxErrorSnippetBytes-boundaryPrefix)
		body := io.NopCloser(strings.NewReader(filler + secret))
		got := httpx.ErrorSnippet(&http.Response{Body: body}, secret)
		require.Equal(t, "[redacted]", got)
		for i := 1; i <= boundaryPrefix; i++ {
			require.NotContains(t, got, secret[:i])
		}
	})

	t.Run("empty secret keeps content near boundary", func(t *testing.T) {
		t.Parallel()
		const tail = 8
		content := strings.Repeat("a", httpx.MaxErrorSnippetBytes-tail) + strings.Repeat("b", tail)
		body := io.NopCloser(strings.NewReader(content))
		got := httpx.ErrorSnippet(&http.Response{Body: body}, "")
		require.Len(t, got, httpx.MaxSnippetRunes)
		require.Equal(t, strings.Repeat("a", httpx.MaxSnippetRunes), got)
	})

	t.Run("nil response", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, httpx.ErrorSnippet(nil, "sk-secret"))
		require.Empty(t, httpx.ErrorSnippet(&http.Response{}, "sk-secret"))
	})
}

func TestRedactSecret(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		input  string
		secret string
		want   string
	}{
		{name: "empty secret", input: "value", secret: "", want: "value"},
		{name: "no occurrence", input: "value", secret: "sk-secret", want: "value"},
		{name: "single occurrence", input: "Bearer sk-secret", secret: "sk-secret", want: "Bearer [redacted]"},
		{name: "multiple occurrences", input: "sk-secret/sk-secret", secret: "sk-secret", want: "[redacted]/[redacted]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, httpx.RedactSecret(tc.input, tc.secret))
		})
	}
}

func TestClientWithTimeout(t *testing.T) {
	t.Parallel()

	t.Run("nil client with timeout", func(t *testing.T) {
		t.Parallel()
		client := httpx.ClientWithTimeout(nil, 3*time.Second)
		require.NotNil(t, client)
		require.Equal(t, 3*time.Second, client.Timeout)
	})

	t.Run("nil client without timeout", func(t *testing.T) {
		t.Parallel()
		client := httpx.ClientWithTimeout(nil, 0)
		require.NotNil(t, client)
		require.Zero(t, client.Timeout)
	})

	t.Run("clones client and keeps options", func(t *testing.T) {
		t.Parallel()
		transport := &http.Transport{}
		original := &http.Client{Transport: transport}
		client := httpx.ClientWithTimeout(original, 5*time.Second)
		require.NotSame(t, original, client)
		require.Zero(t, original.Timeout)
		require.Equal(t, 5*time.Second, client.Timeout)
		require.Same(t, transport, client.Transport)
	})

	t.Run("non-positive timeout keeps client", func(t *testing.T) {
		t.Parallel()
		original := &http.Client{Timeout: time.Second}
		require.Same(t, original, httpx.ClientWithTimeout(original, 0))
		require.Same(t, original, httpx.ClientWithTimeout(original, -time.Second))
	})
}

func TestOrDefaultClientAndLogger(t *testing.T) {
	t.Parallel()

	require.NotNil(t, httpx.OrDefaultClient(nil))
	client := &http.Client{}
	require.Same(t, client, httpx.OrDefaultClient(client))
	require.Equal(t, slog.Default(), httpx.OrDefaultLogger(nil))
	logger := slog.New(slog.DiscardHandler)
	require.Same(t, logger, httpx.OrDefaultLogger(logger))
}

func TestRequestError(t *testing.T) {
	t.Parallel()

	unavailable := errors.New("provider unavailable")
	transportErr := errors.New("connection reset")

	t.Run("transport error wraps unavailable", func(t *testing.T) {
		t.Parallel()
		err := httpx.RequestError("openai: stream", context.Background(), unavailable, transportErr)
		require.ErrorIs(t, err, unavailable)
		require.ErrorIs(t, err, transportErr)
		require.Contains(t, err.Error(), "openai: stream")
	})

	t.Run("cancelled context wins", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := httpx.RequestError("openai: stream", ctx, unavailable, transportErr)
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, unavailable)
		require.NotErrorIs(t, err, transportErr)
	})
}
