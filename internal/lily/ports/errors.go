package ports

import "errors"

// Decision-port sentinel errors checked with errors.Is.
var (
	ErrInvalidRequest          = errors.New("lily: invalid decision request")
	ErrProviderUnavailable     = errors.New("lily: decision provider unavailable")
	ErrProviderUnauthorized    = errors.New("lily: decision provider unauthorized")
	ErrRateLimited             = errors.New("lily: decision provider rate limited")
	ErrInvalidDecisionResponse = errors.New("lily: invalid decision response")
	ErrDecisionRefused         = errors.New("lily: decision refused")
	ErrDecisionLowConfidence   = errors.New("lily: decision confidence below threshold")
)
