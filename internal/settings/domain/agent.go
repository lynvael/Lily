package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// DefaultToolsEnabled enables offered tools by default.
	DefaultToolsEnabled = true
	// MaxInstructionNameRunes bounds an instruction name.
	MaxInstructionNameRunes = 100
	// MaxInstructionContentBytes bounds one instruction body.
	MaxInstructionContentBytes = 16 << 10
	// MaxInstructions bounds the ordered instruction list.
	MaxInstructions = 64
	// MaxMCPPreferenceEntries bounds each MCP preference map.
	MaxMCPPreferenceEntries = 256
	// MaxMCPIdentifierLength bounds MCP server ids, tool ids and fingerprints.
	MaxMCPIdentifierLength = 128

	FieldToolsEnabled     = "toolsEnabled"
	FieldMCPServerEnabled = "mcpServerEnabled"
	FieldMCPToolEnabled   = "mcpToolEnabled"
	FieldMCPTrust         = "mcpTrust"
	FieldInstructions     = "instructions"
)

// Instruction is one ordered, named, toggleable system instruction.
type Instruction struct {
	ID      string
	Name    string
	Content string
	Enabled bool
}

// ToolsAccess is the neutral committed global tool access snapshot.
// Generation is process-local and changes only with a committed switch change.
type ToolsAccess struct {
	Enabled    bool
	Generation uint64
}

// MCPPreferences is the snapshot of MCP server/tool switches and trust.
type MCPPreferences struct {
	Servers map[string]bool
	Tools   map[string]bool
	Trust   map[string]string
}

// AgentConfig groups the settings persisted for agent instructions and tools.
type AgentConfig struct {
	ToolsEnabled bool
	MCPServers   map[string]bool
	MCPTools     map[string]bool
	MCPTrust     map[string]string
	Instructions []Instruction
}

func (s Settings) ToolsEnabled() bool { return s.toolsEnabled }

func (s Settings) MCPServerEnabled(id string) bool {
	return serverEnabled(s.mcpServers, id)
}

func (s Settings) MCPToolEnabled(toolID string) bool {
	return toolEnabled(s.mcpTools, toolID)
}

// ServerEnabled reports the per-server switch, defaulting to enabled.
func (p MCPPreferences) ServerEnabled(id string) bool {
	return serverEnabled(p.Servers, id)
}

// ToolEnabled reports the per-tool switch, defaulting to enabled.
func (p MCPPreferences) ToolEnabled(toolID string) bool {
	return toolEnabled(p.Tools, toolID)
}

func serverEnabled(servers map[string]bool, id string) bool {
	if enabled, ok := servers[id]; ok {
		return enabled
	}
	return true
}

func toolEnabled(tools map[string]bool, toolID string) bool {
	if enabled, ok := tools[toolID]; ok {
		return enabled
	}
	return true
}

func (s Settings) MCPTrustFingerprint(id string) (string, bool) {
	fingerprint, ok := s.mcpTrust[id]
	return fingerprint, ok
}

// MCPPreferences returns a copy of the MCP switches and trust map.
func (s Settings) MCPPreferences() MCPPreferences {
	return MCPPreferences{
		Servers: cloneBoolMap(s.mcpServers),
		Tools:   cloneBoolMap(s.mcpTools),
		Trust:   cloneStringMap(s.mcpTrust),
	}
}

// Instructions returns a copy of the ordered instructions.
func (s Settings) Instructions() []Instruction {
	out := make([]Instruction, len(s.instructions))
	copy(out, s.instructions)
	return out
}

// AgentConfig returns a copy of the agent settings.
func (s Settings) AgentConfig() AgentConfig {
	return AgentConfig{
		ToolsEnabled: s.toolsEnabled,
		MCPServers:   cloneBoolMap(s.mcpServers),
		MCPTools:     cloneBoolMap(s.mcpTools),
		MCPTrust:     cloneStringMap(s.mcpTrust),
		Instructions: s.Instructions(),
	}
}

// RestoreAgentConfig validates and attaches agent settings to a restored
// aggregate without producing events.
func RestoreAgentConfig(s Settings, cfg AgentConfig) (Settings, error) {
	instructions, err := validateInstructions(cfg.Instructions)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	servers, err := validateBoolPreferenceMap(cfg.MCPServers)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	tools, err := validateBoolPreferenceMap(cfg.MCPTools)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	trust, err := validateTrustMap(cfg.MCPTrust)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	s.toolsEnabled = cfg.ToolsEnabled
	s.mcpServers = servers
	s.mcpTools = tools
	s.mcpTrust = trust
	s.instructions = instructions
	return s, nil
}

func (s *Settings) UpdateToolsEnabled(enabled bool, now time.Time) error {
	s.toolsEnabled = enabled
	s.touch(FieldToolsEnabled, now)
	return nil
}

func (s *Settings) SetMCPServerEnabled(id string, enabled bool, now time.Time) error {
	if err := validateMCPIdentifier(id); err != nil {
		return fmt.Errorf("settings: set mcp server enabled: %w", err)
	}
	if len(s.mcpServers) >= MaxMCPPreferenceEntries {
		if _, exists := s.mcpServers[id]; !exists {
			return fmt.Errorf("settings: set mcp server enabled: %w: too many entries", ErrInvalidMCPPreference)
		}
	}
	s.mcpServers = cloneBoolMap(s.mcpServers)
	s.mcpServers[id] = enabled
	s.touch(FieldMCPServerEnabled, now)
	return nil
}

func (s *Settings) SetMCPToolEnabled(toolID string, enabled bool, now time.Time) error {
	if err := validateMCPIdentifier(toolID); err != nil {
		return fmt.Errorf("settings: set mcp tool enabled: %w", err)
	}
	if len(s.mcpTools) >= MaxMCPPreferenceEntries {
		if _, exists := s.mcpTools[toolID]; !exists {
			return fmt.Errorf("settings: set mcp tool enabled: %w: too many entries", ErrInvalidMCPPreference)
		}
	}
	s.mcpTools = cloneBoolMap(s.mcpTools)
	s.mcpTools[toolID] = enabled
	s.touch(FieldMCPToolEnabled, now)
	return nil
}

func (s *Settings) SetMCPTrust(id, fingerprint string, now time.Time) error {
	if err := validateMCPIdentifier(id); err != nil {
		return fmt.Errorf("settings: set mcp trust: %w", err)
	}
	if err := validateMCPIdentifier(fingerprint); err != nil {
		return fmt.Errorf("settings: set mcp trust: fingerprint: %w", err)
	}
	if len(s.mcpTrust) >= MaxMCPPreferenceEntries {
		if _, exists := s.mcpTrust[id]; !exists {
			return fmt.Errorf("settings: set mcp trust: %w: too many entries", ErrInvalidMCPPreference)
		}
	}
	s.mcpTrust = cloneStringMap(s.mcpTrust)
	s.mcpTrust[id] = fingerprint
	s.touch(FieldMCPTrust, now)
	return nil
}

// DeleteMCPTrust removes trust for a server; a missing entry is a no-op.
func (s *Settings) DeleteMCPTrust(id string, now time.Time) error {
	if err := validateMCPIdentifier(id); err != nil {
		return fmt.Errorf("settings: delete mcp trust: %w", err)
	}
	if _, exists := s.mcpTrust[id]; !exists {
		return nil
	}
	s.mcpTrust = cloneStringMap(s.mcpTrust)
	delete(s.mcpTrust, id)
	s.touch(FieldMCPTrust, now)
	return nil
}

func (s *Settings) CreateInstruction(
	id, name, content string,
	enabled bool,
	now time.Time,
) (Instruction, error) {
	if len(s.instructions) >= MaxInstructions {
		return Instruction{}, fmt.Errorf(
			"settings: create instruction: %w: at most %d instructions",
			ErrInvalidInstruction,
			MaxInstructions,
		)
	}
	instruction, err := normalizeInstruction(Instruction{
		ID:      id,
		Name:    name,
		Content: content,
		Enabled: enabled,
	})
	if err != nil {
		return Instruction{}, fmt.Errorf("settings: create instruction: %w", err)
	}
	for _, existing := range s.instructions {
		if existing.ID == instruction.ID {
			return Instruction{}, fmt.Errorf(
				"settings: create instruction: %w: duplicate id %q",
				ErrInvalidInstruction,
				instruction.ID,
			)
		}
	}
	next := make([]Instruction, len(s.instructions), len(s.instructions)+1)
	copy(next, s.instructions)
	next = append(next, instruction)
	s.instructions = next
	s.touch(FieldInstructions, now)
	return instruction, nil
}

func (s *Settings) UpdateInstruction(
	id, name, content string,
	enabled bool,
	now time.Time,
) error {
	next, err := normalizeInstruction(Instruction{
		ID:      id,
		Name:    name,
		Content: content,
		Enabled: enabled,
	})
	if err != nil {
		return fmt.Errorf("settings: update instruction: %w", err)
	}
	for i, existing := range s.instructions {
		if existing.ID != id {
			continue
		}
		updated := make([]Instruction, len(s.instructions))
		copy(updated, s.instructions)
		updated[i] = next
		s.instructions = updated
		s.touch(FieldInstructions, now)
		return nil
	}
	return fmt.Errorf("settings: update instruction %q: %w", id, ErrInstructionNotFound)
}

func (s *Settings) DeleteInstruction(id string, now time.Time) error {
	for i, existing := range s.instructions {
		if existing.ID != id {
			continue
		}
		updated := make([]Instruction, 0, len(s.instructions)-1)
		updated = append(updated, s.instructions[:i]...)
		updated = append(updated, s.instructions[i+1:]...)
		s.instructions = updated
		s.touch(FieldInstructions, now)
		return nil
	}
	return fmt.Errorf("settings: delete instruction %q: %w", id, ErrInstructionNotFound)
}

// ReorderInstructions replaces the instruction order with an exact permutation
// of the existing ids.
func (s *Settings) ReorderInstructions(ids []string, now time.Time) error {
	if len(ids) != len(s.instructions) {
		return fmt.Errorf(
			"settings: reorder instructions: %w: got %d ids for %d instructions",
			ErrInvalidInstructionOrder,
			len(ids),
			len(s.instructions),
		)
	}
	byID := make(map[string]Instruction, len(s.instructions))
	for _, instruction := range s.instructions {
		byID[instruction.ID] = instruction
	}
	reordered := make([]Instruction, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		instruction, ok := byID[id]
		if !ok {
			return fmt.Errorf(
				"settings: reorder instructions: %w: unknown id %q",
				ErrInvalidInstructionOrder,
				id,
			)
		}
		if _, duplicate := seen[id]; duplicate {
			return fmt.Errorf(
				"settings: reorder instructions: %w: duplicate id %q",
				ErrInvalidInstructionOrder,
				id,
			)
		}
		seen[id] = struct{}{}
		reordered = append(reordered, instruction)
	}
	s.instructions = reordered
	s.touch(FieldInstructions, now)
	return nil
}

func validateInstructions(values []Instruction) ([]Instruction, error) {
	if len(values) > MaxInstructions {
		return nil, fmt.Errorf(
			"%w: at most %d instructions",
			ErrInvalidInstruction,
			MaxInstructions,
		)
	}
	out := make([]Instruction, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		normalized, err := normalizeInstruction(value)
		if err != nil {
			return nil, err
		}
		if _, duplicate := seen[normalized.ID]; duplicate {
			return nil, fmt.Errorf("%w: duplicate id %q", ErrInvalidInstruction, normalized.ID)
		}
		seen[normalized.ID] = struct{}{}
		out = append(out, normalized)
	}
	return out, nil
}

func normalizeInstruction(value Instruction) (Instruction, error) {
	if err := validateMCPIdentifier(value.ID); err != nil {
		return Instruction{}, fmt.Errorf("%w: id: %w", ErrInvalidInstruction, err)
	}
	name := strings.TrimSpace(value.Name)
	if name == "" {
		return Instruction{}, fmt.Errorf("%w: name is empty", ErrInvalidInstruction)
	}
	if utf8.RuneCountInString(name) > MaxInstructionNameRunes {
		return Instruction{}, fmt.Errorf(
			"%w: name longer than %d characters",
			ErrInvalidInstruction,
			MaxInstructionNameRunes,
		)
	}
	content := strings.TrimSpace(value.Content)
	if content == "" {
		return Instruction{}, fmt.Errorf("%w: content is empty", ErrInvalidInstruction)
	}
	if len(content) > MaxInstructionContentBytes {
		return Instruction{}, fmt.Errorf(
			"%w: content longer than %d bytes",
			ErrInvalidInstruction,
			MaxInstructionContentBytes,
		)
	}
	return Instruction{
		ID:      value.ID,
		Name:    name,
		Content: content,
		Enabled: value.Enabled,
	}, nil
}

func validateMCPIdentifier(value string) error {
	if value == "" || strings.TrimSpace(value) != value {
		return fmt.Errorf("%w: identifier is empty or padded", ErrInvalidMCPPreference)
	}
	if len(value) > MaxMCPIdentifierLength {
		return fmt.Errorf(
			"%w: identifier longer than %d bytes",
			ErrInvalidMCPPreference,
			MaxMCPIdentifierLength,
		)
	}
	if !utf8.ValidString(value) {
		return fmt.Errorf("%w: identifier is not valid UTF-8", ErrInvalidMCPPreference)
	}
	return nil
}

func validateBoolPreferenceMap(values map[string]bool) (map[string]bool, error) {
	if len(values) > MaxMCPPreferenceEntries {
		return nil, fmt.Errorf("%w: too many entries", ErrInvalidMCPPreference)
	}
	out := make(map[string]bool, len(values))
	for key, value := range values {
		if err := validateMCPIdentifier(key); err != nil {
			return nil, fmt.Errorf("%w: key: %w", ErrInvalidMCPPreference, err)
		}
		out[key] = value
	}
	return out, nil
}

func validateTrustMap(values map[string]string) (map[string]string, error) {
	if len(values) > MaxMCPPreferenceEntries {
		return nil, fmt.Errorf("%w: too many trust entries", ErrInvalidMCPPreference)
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		if err := validateMCPIdentifier(key); err != nil {
			return nil, fmt.Errorf("%w: trust key: %w", ErrInvalidMCPPreference, err)
		}
		if err := validateMCPIdentifier(value); err != nil {
			return nil, fmt.Errorf("%w: trust fingerprint: %w", ErrInvalidMCPPreference, err)
		}
		out[key] = value
	}
	return out, nil
}

func cloneBoolMap(values map[string]bool) map[string]bool {
	out := make(map[string]bool, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func cloneStringMap(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}
