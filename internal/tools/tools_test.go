package tools_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/tools"
)

type testTool[Event any] struct {
	definition tools.Definition
	execute    func(ctx context.Context, call tools.Call) (tools.Result[Event], error)
}

func (t *testTool[Event]) Definition() tools.Definition { return t.definition }

func (t *testTool[Event]) Execute(
	ctx context.Context,
	call tools.Call,
) (tools.Result[Event], error) {
	if t.execute != nil {
		return t.execute(ctx, call)
	}
	return tools.Result[Event]{Content: `{"ok":true}`}, nil
}

func TestNewRegistry(t *testing.T) {
	first := &testTool[string]{definition: tools.Definition{Name: "dup", Description: "first"}}
	second := &testTool[string]{definition: tools.Definition{Name: "dup", Description: "second"}}
	unnamed := &testTool[string]{definition: tools.Definition{Description: "no name"}}
	other := &testTool[string]{definition: tools.Definition{Name: "other"}}
	registry := tools.NewRegistry(first, nil, second, unnamed, other)

	defs := registry.Definitions()
	require.Len(t, defs, 2)
	require.Equal(t, "dup", defs[0].Name)
	require.Equal(t, "first", defs[0].Description)
	require.Equal(t, "other", defs[1].Name)

	defs[0].Name = "mutated"
	require.Equal(t, "dup", registry.Definitions()[0].Name)

	tool, ok := registry.Lookup("dup")
	require.True(t, ok)
	require.Same(t, first, tool)
	_, ok = registry.Lookup("missing")
	require.False(t, ok)
}

func TestNewRegistryEmptyAndMetadata(t *testing.T) {
	empty := tools.NewRegistry[string]()
	require.Empty(t, empty.Definitions())
	_, ok := empty.Lookup("missing")
	require.False(t, ok)

	metadata := &tools.SemanticMetadata{
		Kind:  "custom_kind",
		Label: "Custom",
		Icon:  "icon",
		Group: "group",
	}
	custom := &testTool[string]{definition: tools.Definition{
		Name:        "custom",
		Description: "Custom tool",
		Parameters:  []byte(`{"type":"object"}`),
		Metadata:    metadata,
	}}
	registry := tools.NewRegistry[string](custom)
	defs := registry.Definitions()
	require.Len(t, defs, 1)
	require.Equal(t, "custom", defs[0].Name)
	require.Equal(t, metadata, defs[0].Metadata)
}
