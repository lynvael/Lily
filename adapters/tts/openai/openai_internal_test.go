package openai

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/httpx"
)

func TestRequestTimeoutConfiguration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		opts []Option
		want time.Duration
	}{
		{name: "default 180 seconds", want: httpx.DefaultRequestTimeout},
		{name: "explicit override", opts: []Option{WithTimeout(5 * time.Second)}, want: 5 * time.Second},
		{name: "explicit zero disables", opts: []Option{WithTimeout(0)}, want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synth, err := New(
				Config{Endpoint: "http://example.test", Model: "tts-1"},
				tc.opts...,
			)
			require.NoError(t, err)
			require.Equal(t, tc.want, synth.client.Timeout)
		})
	}

	t.Run("caller client is not mutated", func(t *testing.T) {
		t.Parallel()
		base := &http.Client{Timeout: 7 * time.Second}
		synth, err := New(
			Config{Endpoint: "http://example.test", Model: "tts-1"},
			WithHTTPClient(base),
		)
		require.NoError(t, err)
		require.Equal(t, httpx.DefaultRequestTimeout, synth.client.Timeout)
		require.Equal(t, 7*time.Second, base.Timeout)
		require.NotSame(t, base, synth.client)
	})
}
