package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

// ErrInvalidInstructionRequest reports a malformed instruction request.
var ErrInvalidInstructionRequest = errors.New("ui: invalid instruction request")

// SystemInstruction is one ordered named system instruction.
type SystemInstruction struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Enabled bool   `json:"enabled"`
}

// InstructionsBackend is the settings instruction API consumed by
// InstructionsService.
type InstructionsBackend interface {
	ListInstructions(ctx context.Context) ([]settingsdomain.Instruction, error)
	CreateInstruction(ctx context.Context, name, content string, enabled bool) (settingsdomain.Instruction, error)
	UpdateInstruction(ctx context.Context, id, name, content string, enabled bool) error
	DeleteInstruction(ctx context.Context, id string) error
	ReorderInstructions(ctx context.Context, ids []string) error
}

// InstructionsService binds system instruction CRUD and ordering to the UI.
type InstructionsService struct {
	backend InstructionsBackend
}

func NewInstructionsService(backend InstructionsBackend) *InstructionsService {
	return &InstructionsService{backend: backend}
}

// GetInstructions returns the ordered instructions.
func (s *InstructionsService) GetInstructions() ([]SystemInstruction, error) {
	return s.list()
}

// CreateInstruction appends one instruction and returns the updated order.
func (s *InstructionsService) CreateInstruction(
	name string,
	content string,
	enabled bool,
) ([]SystemInstruction, error) {
	if _, err := s.backend.CreateInstruction(context.Background(), name, content, enabled); err != nil {
		return nil, fmt.Errorf("ui: create instruction: %w", err)
	}
	return s.list()
}

// UpdateInstruction replaces one instruction and returns the updated order.
func (s *InstructionsService) UpdateInstruction(
	id string,
	name string,
	content string,
	enabled bool,
) ([]SystemInstruction, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("ui: update instruction: %w: id is required", ErrInvalidInstructionRequest)
	}
	if err := s.backend.UpdateInstruction(context.Background(), id, name, content, enabled); err != nil {
		return nil, fmt.Errorf("ui: update instruction: %w", err)
	}
	return s.list()
}

// DeleteInstruction removes one instruction and returns the updated order.
func (s *InstructionsService) DeleteInstruction(id string) ([]SystemInstruction, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("ui: delete instruction: %w: id is required", ErrInvalidInstructionRequest)
	}
	if err := s.backend.DeleteInstruction(context.Background(), id); err != nil {
		return nil, fmt.Errorf("ui: delete instruction: %w", err)
	}
	return s.list()
}

// ReorderInstructions applies an exact permutation of instruction ids and
// returns the updated order.
func (s *InstructionsService) ReorderInstructions(ids []string) ([]SystemInstruction, error) {
	if err := s.backend.ReorderInstructions(context.Background(), ids); err != nil {
		return nil, fmt.Errorf("ui: reorder instructions: %w", err)
	}
	return s.list()
}

func (s *InstructionsService) list() ([]SystemInstruction, error) {
	instructions, err := s.backend.ListInstructions(context.Background())
	if err != nil {
		return nil, fmt.Errorf("ui: list instructions: %w", err)
	}
	out := make([]SystemInstruction, 0, len(instructions))
	for _, instruction := range instructions {
		out = append(out, SystemInstruction{
			ID:      instruction.ID,
			Name:    instruction.Name,
			Content: instruction.Content,
			Enabled: instruction.Enabled,
		})
	}
	return out, nil
}
