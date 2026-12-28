package arbiter

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/lily/ports"
)

func TestDecisionFallbackPrecedence(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "no error", err: nil, want: "provider_error"},
		{name: "low confidence", err: ports.ErrDecisionLowConfidence, want: "low_confidence"},
		{name: "refused", err: fmt.Errorf("decision: %w", ports.ErrDecisionRefused), want: "refused"},
		{name: "invalid response", err: fmt.Errorf("decision: %w", ports.ErrInvalidDecisionResponse), want: "invalid_response"},
		{name: "rate limited", err: fmt.Errorf("decision: %w", ports.ErrRateLimited), want: "rate_limited"},
		{name: "unauthorized", err: fmt.Errorf("decision: %w", ports.ErrProviderUnauthorized), want: "unauthorized"},
		{name: "invalid request", err: fmt.Errorf("decision: %w", ports.ErrInvalidRequest), want: "invalid_request"},
		{name: "provider unavailable", err: fmt.Errorf("decision: %w", ports.ErrProviderUnavailable), want: "provider_error"},
		{name: "generic error", err: errors.New("unexpected"), want: "provider_error"},
		{name: "oversized config", err: ErrInvalidConfig, want: "provider_error"},
		{name: "deadline exceeded", err: fmt.Errorf("decision: %w", context.DeadlineExceeded), want: "timeout"},
		{
			name: "provider error joined with deadline maps to timeout",
			err: fmt.Errorf(
				"%w: %w",
				ports.ErrProviderUnavailable,
				context.DeadlineExceeded,
			),
			want: "timeout",
		},
		{name: "canceled", err: fmt.Errorf("decision: %w", context.Canceled), want: "cancelled"},
		{
			name: "canceled wins over deadline",
			err:  errors.Join(context.DeadlineExceeded, context.Canceled),
			want: "cancelled",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, decisionFallback(tc.err))
		})
	}
}
