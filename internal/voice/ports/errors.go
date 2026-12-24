package ports

import "errors"

// Port sentinel errors checked with errors.Is. Adapters map provider HTTP
// statuses and failures onto these values.
var (
	ErrInvalidRequest        = errors.New("voice: invalid request")
	ErrUnsupportedCapability = errors.New("voice: unsupported capability")
	ErrProviderUnavailable   = errors.New("voice: provider unavailable")
	ErrProviderUnauthorized  = errors.New("voice: provider unauthorized")
	ErrRateLimited           = errors.New("voice: provider rate limited")
	ErrContextLengthExceeded = errors.New("voice: context length exceeded")
	ErrNoActiveProfile       = errors.New("voice: no active audio profile")
	ErrDialogueNotFound      = errors.New("voice: dialogue not found")
	ErrInvalidDevice         = errors.New("voice: invalid audio device")
	ErrDeviceUnavailable     = errors.New("voice: audio device unavailable")

	ErrInvalidDecisionResponse = errors.New("voice: invalid decision response")
	ErrDecisionRefused         = errors.New("voice: decision refused")
	ErrDecisionLowConfidence   = errors.New("voice: decision confidence below threshold")
)
