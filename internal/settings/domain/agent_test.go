package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNewSettingsAgentDefaults(t *testing.T) {
	settings := NewSettings(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	require.True(t, settings.ToolsEnabled())
	require.True(t, settings.MCPServerEnabled("any"))
	require.True(t, settings.MCPToolEnabled("any"))
	_, ok := settings.MCPTrustFingerprint("any")
	require.False(t, ok)
	require.Empty(t, settings.Instructions())
}

func TestRestoreAgentConfigValidatesAndCopies(t *testing.T) {
	settings := NewSettings(time.Now())
	servers := map[string]bool{"s": false}
	tools := map[string]bool{"mcp__s__t": false}
	trust := map[string]string{"s": "fingerprint"}
	instructions := []Instruction{
		{ID: "ins_1", Name: " First ", Content: " Be brief. ", Enabled: true},
		{ID: "ins_2", Name: "Second", Content: "Think.", Enabled: false},
	}
	restored, err := RestoreAgentConfig(settings, AgentConfig{
		ToolsEnabled: false,
		MCPServers:   servers,
		MCPTools:     tools,
		MCPTrust:     trust,
		Instructions: instructions,
	})
	require.NoError(t, err)
	require.False(t, restored.ToolsEnabled())
	require.False(t, restored.MCPServerEnabled("s"))
	require.True(t, restored.MCPServerEnabled("missing"))
	require.False(t, restored.MCPToolEnabled("mcp__s__t"))
	require.True(t, restored.MCPToolEnabled("missing"))
	fp, ok := restored.MCPTrustFingerprint("s")
	require.True(t, ok)
	require.Equal(t, "fingerprint", fp)
	require.Equal(t, []Instruction{
		{ID: "ins_1", Name: "First", Content: "Be brief.", Enabled: true},
		{ID: "ins_2", Name: "Second", Content: "Think.", Enabled: false},
	}, restored.Instructions())

	servers["s"] = true
	trust["s"] = "changed"
	instructions[0].Name = "Changed"
	require.False(t, restored.MCPServerEnabled("s"))
	fp, _ = restored.MCPTrustFingerprint("s")
	require.Equal(t, "fingerprint", fp)
	require.Equal(t, "First", restored.Instructions()[0].Name)

	prefs := restored.MCPPreferences()
	prefs.Servers["s"] = true
	require.False(t, restored.MCPServerEnabled("s"))
}

func TestRestoreAgentConfigRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name    string
		cfg     AgentConfig
		wantErr error
	}{
		{
			name:    "empty instruction name",
			cfg:     AgentConfig{Instructions: []Instruction{{ID: "1", Name: " ", Content: "x"}}},
			wantErr: ErrInvalidInstruction,
		},
		{
			name:    "empty instruction content",
			cfg:     AgentConfig{Instructions: []Instruction{{ID: "1", Name: "n", Content: " "}}},
			wantErr: ErrInvalidInstruction,
		},
		{
			name:    "duplicate instruction id",
			cfg:     AgentConfig{Instructions: []Instruction{{ID: "1", Name: "a", Content: "x"}, {ID: "1", Name: "b", Content: "y"}}},
			wantErr: ErrInvalidInstruction,
		},
		{
			name:    "padded instruction id",
			cfg:     AgentConfig{Instructions: []Instruction{{ID: " 1", Name: "a", Content: "x"}}},
			wantErr: ErrInvalidInstruction,
		},
		{
			name:    "instruction content too large",
			cfg:     AgentConfig{Instructions: []Instruction{{ID: "1", Name: "a", Content: strings.Repeat("x", MaxInstructionContentBytes+1)}}},
			wantErr: ErrInvalidInstruction,
		},
		{
			name:    "too many instructions",
			cfg:     AgentConfig{Instructions: make([]Instruction, MaxInstructions+1)},
			wantErr: ErrInvalidInstruction,
		},
		{
			name:    "empty server switch key",
			cfg:     AgentConfig{MCPServers: map[string]bool{"": true}},
			wantErr: ErrInvalidMCPPreference,
		},
		{
			name:    "empty trust key",
			cfg:     AgentConfig{MCPTrust: map[string]string{"": "fp"}},
			wantErr: ErrInvalidMCPPreference,
		},
		{
			name:    "empty trust fingerprint",
			cfg:     AgentConfig{MCPTrust: map[string]string{"s": ""}},
			wantErr: ErrInvalidMCPPreference,
		},
		{
			name:    "too many trust entries",
			cfg:     AgentConfig{MCPTrust: tooManyTrustEntries()},
			wantErr: ErrInvalidMCPPreference,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := RestoreAgentConfig(NewSettings(time.Now()), tc.cfg)
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

func tooManyTrustEntries() map[string]string {
	out := make(map[string]string, MaxMCPPreferenceEntries+1)
	for i := 0; i <= MaxMCPPreferenceEntries; i++ {
		key := "s" + strings.Repeat("x", i)
		out[key] = "fp"
	}
	return out
}

func TestMCPPreferencesEnabledDefaults(t *testing.T) {
	prefs := MCPPreferences{
		Servers: map[string]bool{"off": false, "on": true},
		Tools:   map[string]bool{"off": false, "on": true},
	}
	require.False(t, prefs.ServerEnabled("off"))
	require.True(t, prefs.ServerEnabled("on"))
	require.True(t, prefs.ServerEnabled("missing"))
	require.False(t, prefs.ToolEnabled("off"))
	require.True(t, prefs.ToolEnabled("on"))
	require.True(t, prefs.ToolEnabled("missing"))
	empty := MCPPreferences{}
	require.True(t, empty.ServerEnabled("any"))
	require.True(t, empty.ToolEnabled("any"))
}

func TestAgentPreferenceUpdates(t *testing.T) {
	settings := NewSettings(time.Now())
	now := time.Now()
	require.NoError(t, settings.UpdateToolsEnabled(false, now))
	require.False(t, settings.ToolsEnabled())
	require.NoError(t, settings.SetMCPServerEnabled("s", false, now))
	require.False(t, settings.MCPServerEnabled("s"))
	require.NoError(t, settings.SetMCPToolEnabled("t", false, now))
	require.False(t, settings.MCPToolEnabled("t"))
	require.NoError(t, settings.SetMCPTrust("s", "fp", now))
	fp, ok := settings.MCPTrustFingerprint("s")
	require.True(t, ok)
	require.Equal(t, "fp", fp)
	require.NoError(t, settings.DeleteMCPTrust("s", now))
	_, ok = settings.MCPTrustFingerprint("s")
	require.False(t, ok)
	require.NoError(t, settings.DeleteMCPTrust("s", now))
	require.ErrorIs(t, settings.SetMCPServerEnabled("", false, now), ErrInvalidMCPPreference)
	require.ErrorIs(t, settings.SetMCPToolEnabled("", false, now), ErrInvalidMCPPreference)
	require.ErrorIs(t, settings.SetMCPTrust("s", "", now), ErrInvalidMCPPreference)
}

func TestInstructionCRUDAndOrder(t *testing.T) {
	settings := NewSettings(time.Now())
	now := time.Now()
	first, err := settings.CreateInstruction("ins_1", "First", "One", true, now)
	require.NoError(t, err)
	require.Equal(t, Instruction{ID: "ins_1", Name: "First", Content: "One", Enabled: true}, first)
	_, err = settings.CreateInstruction("ins_2", "Second", "Two", false, now)
	require.NoError(t, err)
	require.ErrorIs(t, func() error {
		_, err := settings.CreateInstruction("ins_1", "Dup", "Dup", true, now)
		return err
	}(), ErrInvalidInstruction)

	require.NoError(t, settings.UpdateInstruction("ins_2", "Updated", "Two updated", true, now))
	instructions := settings.Instructions()
	require.Equal(t, "Updated", instructions[1].Name)
	require.True(t, instructions[1].Enabled)
	require.ErrorIs(t, settings.UpdateInstruction("missing", "x", "y", true, now), ErrInstructionNotFound)

	require.NoError(t, settings.ReorderInstructions([]string{"ins_2", "ins_1"}, now))
	require.Equal(t, []string{"ins_2", "ins_1"}, []string{
		settings.Instructions()[0].ID,
		settings.Instructions()[1].ID,
	})
	require.ErrorIs(t, settings.ReorderInstructions([]string{"ins_2"}, now), ErrInvalidInstructionOrder)
	require.ErrorIs(t, settings.ReorderInstructions([]string{"ins_2", "missing"}, now), ErrInvalidInstructionOrder)
	require.ErrorIs(t, settings.ReorderInstructions([]string{"ins_2", "ins_2"}, now), ErrInvalidInstructionOrder)

	require.NoError(t, settings.DeleteInstruction("ins_1", now))
	require.Len(t, settings.Instructions(), 1)
	require.ErrorIs(t, settings.DeleteInstruction("ins_1", now), ErrInstructionNotFound)

	instructions = settings.Instructions()
	instructions[0].Name = "mutated"
	require.Equal(t, "Updated", settings.Instructions()[0].Name)
}

func TestAgentConfigReturnsCopy(t *testing.T) {
	settings, err := RestoreAgentConfig(NewSettings(time.Now()), AgentConfig{
		ToolsEnabled: true,
		MCPServers:   map[string]bool{"s": false},
		MCPTools:     map[string]bool{"t": false},
		MCPTrust:     map[string]string{"s": "fp"},
		Instructions: []Instruction{{ID: "1", Name: "n", Content: "c", Enabled: true}},
	})
	require.NoError(t, err)
	cfg := settings.AgentConfig()
	cfg.MCPServers["s"] = true
	cfg.MCPTools["t"] = true
	cfg.MCPTrust["s"] = "other"
	cfg.Instructions[0].Name = "changed"
	require.False(t, settings.MCPServerEnabled("s"))
	require.False(t, settings.MCPToolEnabled("t"))
	fp, _ := settings.MCPTrustFingerprint("s")
	require.Equal(t, "fp", fp)
	require.Equal(t, "n", settings.Instructions()[0].Name)
}
