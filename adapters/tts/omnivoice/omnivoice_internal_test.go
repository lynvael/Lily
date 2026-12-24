package omnivoice

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/httpx"
)

func TestTimeoutConfiguration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		opts           []Option
		wantTimeout    time.Duration
		wantStream     time.Duration
		wantStreamIdle time.Duration
	}{
		{
			name:           "defaults",
			wantTimeout:    httpx.DefaultRequestTimeout,
			wantStream:     0,
			wantStreamIdle: httpx.DefaultStreamIdleTimeout,
		},
		{
			name:           "explicit timeout bounds stream body",
			opts:           []Option{WithTimeout(5 * time.Second)},
			wantTimeout:    5 * time.Second,
			wantStream:     5 * time.Second,
			wantStreamIdle: httpx.DefaultStreamIdleTimeout,
		},
		{
			name:           "zero timeout disables one-shot default",
			opts:           []Option{WithTimeout(0)},
			wantTimeout:    0,
			wantStream:     0,
			wantStreamIdle: httpx.DefaultStreamIdleTimeout,
		},
		{
			name:           "stream idle timeout override",
			opts:           []Option{WithStreamIdleTimeout(25 * time.Millisecond)},
			wantTimeout:    httpx.DefaultRequestTimeout,
			wantStream:     0,
			wantStreamIdle: 25 * time.Millisecond,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synth, err := New(Config{Endpoint: "http://example.test"}, tc.opts...)
			require.NoError(t, err)
			require.Equal(t, tc.wantTimeout, synth.client.Timeout)
			require.Equal(t, tc.wantStream, synth.streamClient.Timeout)
			require.Equal(t, tc.wantStreamIdle, synth.streamIdleTimeout)
		})
	}

	t.Run("caller client is not mutated", func(t *testing.T) {
		t.Parallel()
		base := &http.Client{Timeout: 7 * time.Second}
		synth, err := New(
			Config{Endpoint: "http://example.test"},
			WithHTTPClient(base),
			WithTimeout(0),
		)
		require.NoError(t, err)
		require.Same(t, base, synth.client)
		require.Same(t, base, synth.streamClient)
		require.Equal(t, 7*time.Second, base.Timeout)
	})
}
