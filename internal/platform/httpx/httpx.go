// Package httpx holds small shared helpers for HTTP provider adapters:
// secret-safe error snippets, HTTP client and logger defaults, and transport
// error mapping. It has no knowledge of contexts or provider ports.
package httpx

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const (
	// MaxErrorSnippetBytes bounds how much of a provider error body is read.
	MaxErrorSnippetBytes = 4096
	// MaxSnippetRunes bounds the error snippet embedded in returned errors.
	MaxSnippetRunes = 400
)

// SafeSnippet trims raw, redacts secret and caps the result at MaxSnippetRunes
// runes. The secret is redacted before and after truncation so neither a full
// occurrence nor a value completed by the cut can leak.
func SafeSnippet(raw, secret string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = RedactSecret(trimmed, secret)
	runes := []rune(trimmed)
	if len(runes) > MaxSnippetRunes {
		trimmed = string(runes[:MaxSnippetRunes])
	}
	return RedactSecret(trimmed, secret)
}

// ErrorSnippet reads up to MaxErrorSnippetBytes plus len(secret) bytes of
// resp.Body, closes the body and returns SafeSnippet of the content. The
// extra secret-length window captures a secret echoed across the read boundary
// so it is redacted instead of leaving a partial prefix after trimming.
func ErrorSnippet(resp *http.Response, secret string) string {
	if resp == nil || resp.Body == nil {
		return ""
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, errorReadLimit(secret)))
	_ = resp.Body.Close()
	return SafeSnippet(string(body), secret)
}

func errorReadLimit(secret string) int64 {
	return int64(MaxErrorSnippetBytes) + int64(len(secret))
}

// RedactSecret replaces occurrences of secret in s with "[redacted]". An empty
// secret leaves s unchanged.
func RedactSecret(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "[redacted]")
}

// ClientWithTimeout returns a copy of client with Timeout set, preserving its
// Transport, CheckRedirect, Jar and other fields without mutating the caller's
// client. A nil client yields a default client; a non-positive timeout leaves
// the client's own timeout untouched.
func ClientWithTimeout(client *http.Client, timeout time.Duration) *http.Client {
	if client == nil {
		client = &http.Client{}
	}
	if timeout <= 0 {
		return client
	}
	clone := *client
	clone.Timeout = timeout
	return &clone
}

// OrDefaultClient returns client or a new default client when nil.
func OrDefaultClient(client *http.Client) *http.Client {
	if client == nil {
		return &http.Client{}
	}
	return client
}

// OrDefaultLogger returns logger or slog.Default when nil.
func OrDefaultLogger(logger *slog.Logger) *slog.Logger {
	if logger == nil {
		return slog.Default()
	}
	return logger
}

// RequestError maps a transport failure: context cancellation wins over the
// provider-unavailable wrap, matching the adapters' error contract.
func RequestError(op string, ctx context.Context, unavailable, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("%s: %w", op, ctxErr)
	}
	return fmt.Errorf("%s: %w: %w", op, unavailable, err)
}
