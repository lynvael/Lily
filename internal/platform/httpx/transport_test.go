package httpx_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/httpx"
)

func TestDefaultTimeouts(t *testing.T) {
	t.Parallel()

	require.Equal(t, 10*time.Second, httpx.DefaultDialTimeout)
	require.Equal(t, 30*time.Second, httpx.DefaultKeepAlive)
	require.Equal(t, 10*time.Second, httpx.DefaultTLSHandshakeTimeout)
	require.Equal(t, 60*time.Second, httpx.DefaultResponseHeaderTimeout)
	require.Equal(t, 90*time.Second, httpx.DefaultIdleConnTimeout)
	require.Equal(t, 180*time.Second, httpx.DefaultRequestTimeout)
	require.Equal(t, 60*time.Second, httpx.DefaultStreamIdleTimeout)
}

func TestNewTransport(t *testing.T) {
	t.Parallel()

	base, ok := http.DefaultTransport.(*http.Transport)
	require.True(t, ok)

	transport := httpx.NewTransport()
	require.NotSame(t, base, transport)
	require.NotNil(t, transport.Proxy)
	require.NotNil(t, transport.DialContext)
	require.Equal(t, base.ForceAttemptHTTP2, transport.ForceAttemptHTTP2)
	require.Equal(t, base.MaxIdleConns, transport.MaxIdleConns)
	require.Equal(t, base.MaxIdleConnsPerHost, transport.MaxIdleConnsPerHost)
	require.Equal(t, base.ExpectContinueTimeout, transport.ExpectContinueTimeout)
	require.Equal(t, httpx.DefaultTLSHandshakeTimeout, transport.TLSHandshakeTimeout)
	require.Equal(t, httpx.DefaultResponseHeaderTimeout, transport.ResponseHeaderTimeout)
	require.Equal(t, httpx.DefaultIdleConnTimeout, transport.IdleConnTimeout)

	require.Zero(t, base.ResponseHeaderTimeout)
}

func TestNewClient(t *testing.T) {
	t.Parallel()

	client := httpx.NewClient()
	require.Zero(t, client.Timeout)
	transport, ok := client.Transport.(*http.Transport)
	require.True(t, ok)
	require.Equal(t, httpx.DefaultResponseHeaderTimeout, transport.ResponseHeaderTimeout)
	require.Equal(t, httpx.DefaultIdleConnTimeout, transport.IdleConnTimeout)
}
