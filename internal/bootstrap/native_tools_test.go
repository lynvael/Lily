package bootstrap

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/nativetools"
	"github.com/lynvael/Lily/internal/toolprefs"
	"github.com/lynvael/Lily/internal/tools"
)

type nativeTestClipboard struct{}

func (nativeTestClipboard) ReadText(context.Context) (string, error) { return "test", nil }
func (nativeTestClipboard) WriteText(context.Context, string) error  { return nil }

type nativeTestLauncher struct{}

func (nativeTestLauncher) Launch(context.Context, string) error { return nil }

type nativeTestProbe struct{}

func (nativeTestProbe) Info(context.Context) (nativetools.SystemInfo, error) {
	return nativetools.SystemInfo{OS: "test", Arch: "test", CPUs: 1}, nil
}

func nativeTestOptions(fixed time.Time) []nativetools.Option {
	return []nativetools.Option{
		nativetools.WithClock(func() time.Time { return fixed }),
		nativetools.WithClipboard(nativeTestClipboard{}),
		nativetools.WithLauncher(nativeTestLauncher{}),
		nativetools.WithSystemProbe(nativeTestProbe{}),
	}
}

func TestBaseToolRegistryRegistersNativeToolsBehindGlobalGate(t *testing.T) {
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	fixed := time.Date(2026, time.December, 30, 14, 5, 6, 0, time.UTC)
	base := newBaseToolRegistry(t.TempDir(), nativeTestOptions(fixed)...)
	registry := newBoundToolRegistry(t, base, manager, settings)
	coordinator := toolprefs.New(settings, manager, discardLogger())

	definitions := registry.Definitions()
	require.Len(t, definitions, 6)
	names := make([]string, 0, len(definitions))
	for _, definition := range definitions {
		names = append(names, definition.Name)
		require.NotEmpty(t, definition.Binding)
	}
	require.ElementsMatch(t, []string{
		"datetime",
		"read_file",
		"list_directory",
		"open_application",
		"clipboard",
		"system_info",
	}, names)
	firstBinding := definitions[0].Binding

	ctx := context.Background()
	result := tools.Execute(ctx, registry, tools.Call{
		ID: "call_1", Name: "datetime", Arguments: `{}`, Binding: firstBinding,
	})
	require.False(t, result.IsError)
	var datetime map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content), &datetime))
	require.Equal(t, "2026-12-30T14:05:06Z", datetime["utc"])

	_, err := coordinator.SetToolsEnabled(ctx, false)
	require.NoError(t, err)
	require.Empty(t, registry.Definitions())
	result = tools.Execute(ctx, registry, tools.Call{
		ID: "call_2", Name: "datetime", Arguments: `{}`, Binding: firstBinding,
	})
	require.True(t, result.IsError)
	require.Contains(t, result.Content, "unknown tool")

	_, err = coordinator.SetToolsEnabled(ctx, true)
	require.NoError(t, err)
	definitions = registry.Definitions()
	require.Len(t, definitions, 6)
	secondBinding := definitions[0].Binding
	require.NotEqual(t, firstBinding, secondBinding)
	result = tools.Execute(ctx, registry, tools.Call{
		ID: "call_3", Name: "datetime", Arguments: `{}`, Binding: firstBinding,
	})
	require.True(t, result.IsError)
	result = tools.Execute(ctx, registry, tools.Call{
		ID: "call_4", Name: "datetime", Arguments: `{}`, Binding: secondBinding,
	})
	require.False(t, result.IsError)
}
