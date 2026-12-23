package ports

import "errors"

// Provider errors adapters map HTTP statuses and provider failures onto.
var (
	ErrProviderUnavailable   = errors.New("provider unavailable")
	ErrProviderUnauthorized  = errors.New("provider unauthorized")
	ErrRateLimited           = errors.New("provider rate limited")
	ErrContextLengthExceeded = errors.New("context length exceeded")
	ErrInvalidRequest        = errors.New("invalid request")
	ErrUnsupportedCapability = errors.New("unsupported capability")
)
