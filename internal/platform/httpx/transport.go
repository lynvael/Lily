package httpx

import (
	"net"
	"net/http"
	"time"
)

const (
	// DefaultDialTimeout bounds dialing a provider connection.
	DefaultDialTimeout = 10 * time.Second
	// DefaultKeepAlive is the TCP keep-alive interval for provider connections.
	DefaultKeepAlive = 30 * time.Second
	// DefaultTLSHandshakeTimeout bounds the TLS handshake with a provider.
	DefaultTLSHandshakeTimeout = 10 * time.Second
	// DefaultResponseHeaderTimeout bounds waiting for response headers.
	DefaultResponseHeaderTimeout = 60 * time.Second
	// DefaultIdleConnTimeout bounds how long an idle pooled connection is kept.
	DefaultIdleConnTimeout = 90 * time.Second
	// DefaultRequestTimeout bounds one-shot provider requests.
	DefaultRequestTimeout = 180 * time.Second
	// DefaultStreamIdleTimeout bounds the gap between streamed body reads.
	DefaultStreamIdleTimeout = 60 * time.Second
)

// NewClient returns the shared provider HTTP client: no whole-request Timeout
// and a transport with bounded dial, header and idle connection timeouts.
func NewClient() *http.Client {
	return &http.Client{Transport: NewTransport()}
}

// NewTransport clones http.DefaultTransport, preserving its Proxy and other
// settings, and applies the shared provider timeouts.
func NewTransport() *http.Transport {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		base = &http.Transport{Proxy: http.ProxyFromEnvironment}
	} else {
		base = base.Clone()
	}
	base.DialContext = (&net.Dialer{
		Timeout:   DefaultDialTimeout,
		KeepAlive: DefaultKeepAlive,
	}).DialContext
	base.TLSHandshakeTimeout = DefaultTLSHandshakeTimeout
	base.ResponseHeaderTimeout = DefaultResponseHeaderTimeout
	base.IdleConnTimeout = DefaultIdleConnTimeout
	return base
}
