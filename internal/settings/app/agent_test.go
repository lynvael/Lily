package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

func TestServiceAgentPreferencesAndSnapshots(t *testing.T) {
	ts := newTestService(t)
	ctx := context.Background()
	_, ok := ts.svc.MCPPreferencesSnapshot()
	require.False(t, ok)
	_, ok = ts.svc.InstructionsSnapshot()
	require.False(t, ok)

	require.NoError(t, ts.svc.Load(ctx))
	access, ok := ts.svc.ToolsAccessSnapshot()
	require.True(t, ok)
	require.True(t, access.Enabled)

	require.NoError(t, ts.svc.UpdateToolsEnabled(ctx, false))
	require.NoError(t, ts.svc.SetMCPServerEnabled(ctx, "local", false))
	require.NoError(t, ts.svc.SetMCPToolEnabled(ctx, "mcp__local__echo_12345678", false))
	require.NoError(t, ts.svc.SetMCPTrust(ctx, "local", "fingerprint"))
	access, ok = ts.svc.ToolsAccessSnapshot()
	require.True(t, ok)
	require.False(t, access.Enabled)
	prefs, ok := ts.svc.MCPPreferencesSnapshot()
	require.True(t, ok)
	require.False(t, prefs.Servers["local"])
	require.False(t, prefs.Tools["mcp__local__echo_12345678"])
	require.Equal(t, "fingerprint", prefs.Trust["local"])

	prefs.Servers["local"] = true
	again, _ := ts.svc.MCPPreferencesSnapshot()
	require.False(t, again.Servers["local"])

	require.NoError(t, ts.svc.DeleteMCPTrust(ctx, "local"))
	prefs, _ = ts.svc.MCPPreferencesSnapshot()
	_, exists := prefs.Trust["local"]
	require.False(t, exists)

	_, _, saved := ts.store.snapshot()
	require.False(t, saved.ToolsEnabled())
	require.False(t, saved.MCPServerEnabled("local"))
}

func TestServiceInstructionCRUDAndPreservesAgentSettingsOnCleanup(t *testing.T) {
	ts := newTestService(t)
	ctx := context.Background()
	base, err := settingsdomain.RestoreAgentConfig(
		settingsdomain.NewSettings(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)),
		settingsdomain.AgentConfig{
			ToolsEnabled: false,
			MCPServers:   map[string]bool{"local": false},
			MCPTrust:     map[string]string{"local": "fp"},
		},
	)
	require.NoError(t, err)
	profile := convdomain.ModelProfile{
		LLMProfile:   engines.ProfileID("missing-profile"),
		SystemPrompt: "You are Lily.",
		Params:       convdomain.DefaultGenerationParams(),
	}
	seeded, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel:        profile,
		PlaybackVolume:      1,
		BargeIn:             true,
		MicrophoneEnabled:   true,
		LilyVoiceEnabled:    true,
		NoiseSuppression:    true,
		NoiseSuppressionDb:  15,
		MicSensitivityDb:    -50,
		FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
		SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
		TTSPhraseLimitRunes: 120,
		PreserveThinking:    true,
		UpdatedAt:           time.Now(),
	})
	require.NoError(t, err)
	seeded, err = settingsdomain.RestoreAgentConfig(seeded, base.AgentConfig())
	require.NoError(t, err)
	ts.store.setSettings(seeded)

	require.NoError(t, ts.svc.Load(ctx))
	access, ok := ts.svc.ToolsAccessSnapshot()
	require.True(t, ok)
	require.False(t, access.Enabled)
	prefs, ok := ts.svc.MCPPreferencesSnapshot()
	require.True(t, ok)
	require.False(t, prefs.Servers["local"])
	require.Equal(t, "fp", prefs.Trust["local"])

	first, err := ts.svc.CreateInstruction(ctx, " First ", " One. ", true)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(first.ID, "ins_"))
	require.Equal(t, settingsdomain.Instruction{
		ID:      first.ID,
		Name:    "First",
		Content: "One.",
		Enabled: true,
	}, first)
	second, err := ts.svc.CreateInstruction(ctx, "Second", "Two.", false)
	require.NoError(t, err)

	require.NoError(t, ts.svc.UpdateInstruction(ctx, second.ID, "Second", "Two updated.", true))
	instructions, ok := ts.svc.InstructionsSnapshot()
	require.True(t, ok)
	require.Equal(t, first.ID, instructions[0].ID)
	require.Equal(t, second.ID, instructions[1].ID)
	require.Equal(t, "Two updated.", instructions[1].Content)
	require.True(t, instructions[1].Enabled)

	require.NoError(t, ts.svc.ReorderInstructions(ctx, []string{second.ID, first.ID}))
	listed, err := ts.svc.ListInstructions(ctx)
	require.NoError(t, err)
	require.Equal(t, second.ID, listed[0].ID)
	require.Equal(t, first.ID, listed[1].ID)

	require.ErrorIs(t, ts.svc.DeleteInstruction(ctx, "missing"), settingsdomain.ErrInstructionNotFound)
	require.NoError(t, ts.svc.DeleteInstruction(ctx, first.ID))
	listed, err = ts.svc.ListInstructions(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)

	_, _, saved := ts.store.snapshot()
	require.False(t, saved.ToolsEnabled())
	require.Len(t, saved.Instructions(), 1)
	require.Equal(t, second.ID, saved.Instructions()[0].ID)
}

func TestServiceToolsAccessGenerationCommitSemantics(t *testing.T) {
	ts := newTestService(t)
	ctx := context.Background()
	_, ok := ts.svc.ToolsAccessSnapshot()
	require.False(t, ok)

	require.NoError(t, ts.svc.Load(ctx))
	access, ok := ts.svc.ToolsAccessSnapshot()
	require.True(t, ok)
	require.True(t, access.Enabled)
	require.Equal(t, uint64(0), access.Generation)

	// No-op successful save keeps the committed generation.
	require.NoError(t, ts.svc.UpdateToolsEnabled(ctx, true))
	access, ok = ts.svc.ToolsAccessSnapshot()
	require.True(t, ok)
	require.Equal(t, uint64(0), access.Generation)

	// A failed save leaves the committed switch and generation unchanged.
	ts.store.saveErr = errors.New("disk full")
	err := ts.svc.UpdateToolsEnabled(ctx, false)
	require.ErrorContains(t, err, "disk full")
	access, ok = ts.svc.ToolsAccessSnapshot()
	require.True(t, ok)
	require.True(t, access.Enabled)
	require.Equal(t, uint64(0), access.Generation)
	_, _, persisted := ts.store.snapshot()
	require.True(t, persisted.ToolsEnabled())
	ts.store.saveErr = nil

	// A committed change advances the process-local generation.
	require.NoError(t, ts.svc.UpdateToolsEnabled(ctx, false))
	access, ok = ts.svc.ToolsAccessSnapshot()
	require.True(t, ok)
	require.False(t, access.Enabled)
	require.Equal(t, uint64(1), access.Generation)

	// Switching back on advances it again so earlier bindings stay stale.
	require.NoError(t, ts.svc.UpdateToolsEnabled(ctx, true))
	access, ok = ts.svc.ToolsAccessSnapshot()
	require.True(t, ok)
	require.True(t, access.Enabled)
	require.Equal(t, uint64(2), access.Generation)
}
