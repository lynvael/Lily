// Package conversationprefs adapts settings/app to conversation's profile and
// reply-preference ports.
package conversationprefs

import (
	"context"
	"fmt"
	"time"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
)

// Provider adapts settings/app to conversation/ports.ProfileProvider and
// conversation/ports.ReplyPreferences.
type Provider struct {
	settings *settingsapp.Service
}

var (
	_ convports.ProfileProvider  = (*Provider)(nil)
	_ convports.ReplyPreferences = (*Provider)(nil)
)

// New creates the conversation preferences provider over settings.
func New(settings *settingsapp.Service) *Provider {
	return &Provider{settings: settings}
}

func (p *Provider) ActiveModelProfile(ctx context.Context) (convdomain.ModelProfile, error) {
	settings, err := p.settings.Get(ctx)
	if err != nil {
		return convdomain.ModelProfile{}, fmt.Errorf("bootstrap: active model profile: %w", err)
	}
	return settings.DefaultModel(), nil
}

const preserveThinkingTimeout = 2 * time.Second

// PreserveThinking reads the committed snapshot first and only falls back to a
// bounded settings read before the first load.
func (p *Provider) PreserveThinking(ctx context.Context) (bool, error) {
	if preserve, ok := p.settings.PreserveThinkingSnapshot(); ok {
		return preserve, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, preserveThinkingTimeout)
		defer cancel()
	}
	// The snapshot covers every loaded service; this fallback only runs before
	// the first load and stays bounded by the context deadline.
	type result struct {
		preserve bool
		err      error
	}
	done := make(chan result, 1)
	go func() {
		settings, err := p.settings.Get(ctx)
		if err != nil {
			done <- result{err: fmt.Errorf("bootstrap: preserve thinking preference: %w", err)}
			return
		}
		done <- result{preserve: settings.PreserveThinking()}
	}()
	select {
	case res := <-done:
		return res.preserve, res.err
	case <-ctx.Done():
		return false, fmt.Errorf("bootstrap: preserve thinking preference: %w", ctx.Err())
	}
}
