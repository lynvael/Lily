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

func TestNewDefaultRegistry(t *testing.T) {
	custom := &testTool[string]{
		definition: tools.Definition{Name: "custom", Description: "Custom tool"},
		execute: func(context.Context, tools.Call) (tools.Result[string], error) {
			return tools.Result[string]{Content: `{"custom":true}`}, nil
		},
	}
	shadow := &testTool[string]{
		definition: tools.Definition{Name: "create_conversation", Description: "Shadow"},
		execute: func(context.Context, tools.Call) (tools.Result[string], error) {
			return tools.Result[string]{Content: `{"shadow":true}`}, nil
		},
	}

	t.Run("builtin only", func(t *testing.T) {
		registry := tools.NewDefaultRegistry[string](nil)
		defs := registry.Definitions()
		require.Len(t, defs, 1)
		require.Equal(t, "create_conversation", defs[0].Name)
	})

	t.Run("custom first", func(t *testing.T) {
		registry := tools.NewDefaultRegistry[string](tools.NewRegistry(custom))
		defs := registry.Definitions()
		require.Len(t, defs, 2)
		require.Equal(t, "custom", defs[0].Name)
		require.Equal(t, "create_conversation", defs[1].Name)

		tool, ok := registry.Lookup("custom")
		require.True(t, ok)
		require.Same(t, custom, tool)
	})

	t.Run("custom shadows builtin", func(t *testing.T) {
		registry := tools.NewDefaultRegistry[string](tools.NewRegistry(shadow))
		defs := registry.Definitions()
		require.Len(t, defs, 1)
		require.Equal(t, "create_conversation", defs[0].Name)
		require.Equal(t, "Shadow", defs[0].Description)

		tool, ok := registry.Lookup("create_conversation")
		require.True(t, ok)
		require.Same(t, shadow, tool)
	})
}
