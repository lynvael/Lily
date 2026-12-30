package ui

import (
	"context"
	"errors"
	"fmt"
)

// ToolsBackend is the neutral global tool switch backend.
type ToolsBackend interface {
	GetToolsEnabled(ctx context.Context) (bool, error)
	SetToolsEnabled(ctx context.Context, enabled bool) (bool, error)
}

// ToolsService binds the neutral global tool switch to the UI.
type ToolsService struct {
	backend ToolsBackend
}

func NewToolsService(backend ToolsBackend) *ToolsService {
	return &ToolsService{backend: backend}
}

// GetToolsEnabled returns the committed global tool switch.
func (s *ToolsService) GetToolsEnabled() (bool, error) {
	if s == nil || s.backend == nil {
		return false, errors.New("ui: get tools enabled: tools backend unavailable")
	}
	enabled, err := s.backend.GetToolsEnabled(context.Background())
	if err != nil {
		return false, fmt.Errorf("ui: get tools enabled: %w", err)
	}
	return enabled, nil
}

// SetToolsEnabled persists the global tool switch and returns the committed
// value. Peer reconcile or refresh failures do not fail the save.
func (s *ToolsService) SetToolsEnabled(enabled bool) (bool, error) {
	if s == nil || s.backend == nil {
		return false, errors.New("ui: set tools enabled: tools backend unavailable")
	}
	committed, err := s.backend.SetToolsEnabled(context.Background(), enabled)
	if err != nil {
		return false, fmt.Errorf("ui: set tools enabled: %w", err)
	}
	return committed, nil
}
