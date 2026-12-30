// Package toolprefs coordinates the committed neutral tool switch with
// post-save peer reconciliation.
package toolprefs

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

// Store persists the neutral switch and exposes the committed access snapshot.
type Store interface {
	UpdateToolsEnabled(ctx context.Context, enabled bool) error
	ToolsAccessSnapshot() (settingsdomain.ToolsAccess, bool)
}

// Reconciler applies the committed switch to tool peers.
type Reconciler interface {
	ReconcileTools(ctx context.Context) error
}

// ErrNotLoaded reports a read before the settings snapshot is loaded.
var ErrNotLoaded = errors.New("toolprefs: settings not loaded")

// Coordinator serializes neutral switch writes and reconciles peers after
// each successful save.
type Coordinator struct {
	mu         sync.Mutex
	store      Store
	reconciler Reconciler
	logger     *slog.Logger
}

func New(store Store, reconciler Reconciler, logger *slog.Logger) *Coordinator {
	if logger == nil {
		logger = slog.Default()
	}
	return &Coordinator{store: store, reconciler: reconciler, logger: logger}
}

func (c *Coordinator) GetToolsEnabled(ctx context.Context) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	access, ok := c.store.ToolsAccessSnapshot()
	if !ok {
		return false, ErrNotLoaded
	}
	return access.Enabled, nil
}

func (c *Coordinator) SetToolsEnabled(ctx context.Context, enabled bool) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.store.UpdateToolsEnabled(ctx, enabled); err != nil {
		return false, err
	}
	access, ok := c.store.ToolsAccessSnapshot()
	if !ok {
		return false, ErrNotLoaded
	}
	if c.reconciler != nil {
		if err := c.reconciler.ReconcileTools(ctx); err != nil {
			c.logger.Warn("bootstrap: reconcile tools", "error", err)
		}
	}
	return access.Enabled, nil
}
