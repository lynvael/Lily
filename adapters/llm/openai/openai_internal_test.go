package openai

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/httpx"
)

func TestStreamTimeoutConfiguration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		opts           []Option
		wantTimeout    time.Duration
		wantStreamIdle time.Duration
	}{
		{
			name:           "defaults have no total timeout",
			wantTimeout:    0,
			wantStreamIdle: httpx.DefaultStreamIdleTimeout,
		},
		{
			name:           "explicit total timeout preserved",
			opts:           []Option{WithTimeout(5 * time.Second)},
			wantTimeout:    5 * time.Second,
			wantStreamIdle: httpx.DefaultStreamIdleTimeout,
		},
		{
			name:           "stream idle timeout override",
			opts:           []Option{WithStreamIdleTimeout(25 * time.Millisecond)},
			wantTimeout:    0,
			wantStreamIdle: 25 * time.Millisecond,
		},
		{
			name:           "zero disables stream idle timeout",
			opts:           []Option{WithStreamIdleTimeout(0)},
			wantTimeout:    0,
			wantStreamIdle: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model, err := New(
				Config{Endpoint: "http://example.test", Model: "m"},
				tc.opts...,
			)
			require.NoError(t, err)
			require.Equal(t, tc.wantTimeout, model.client.Timeout)
			require.Equal(t, tc.wantStreamIdle, model.streamIdleTimeout)
		})
	}

	t.Run("caller client is not mutated", func(t *testing.T) {
		t.Parallel()
		base := &http.Client{Timeout: 7 * time.Second}
		model, err := New(
			Config{Endpoint: "http://example.test", Model: "m"},
			WithHTTPClient(base),
			WithTimeout(5*time.Second),
		)
		require.NoError(t, err)
		require.Equal(t, 5*time.Second, model.client.Timeout)
		require.Equal(t, 7*time.Second, base.Timeout)
		require.NotSame(t, base, model.client)
	})
}
