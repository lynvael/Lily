package toolpool

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/tools"
)

type poolTestTool struct {
	definition tools.Definition
	execute    func(ctx context.Context, call tools.Call) (tools.Result[any], error)
}

func (t *poolTestTool) Definition() tools.Definition { return t.definition }

func (t *poolTestTool) Execute(
	ctx context.Context,
	call tools.Call,
) (tools.Result[any], error) {
	if t.execute != nil {
		return t.execute(ctx, call)
	}
	return tools.Result[any]{Content: `{"ok":true}`}, nil
}

type poolTestSource struct {
	id          string
	definitions []tools.Definition
	tools       map[string]tools.Tool[any]
	lookups     []string
	mu          sync.Mutex
}

func (s *poolTestSource) SourceID() string { return s.id }

func (s *poolTestSource) Definitions() []tools.Definition {
	return append([]tools.Definition(nil), s.definitions...)
}

func (s *poolTestSource) LookupBound(
	name, binding string,
) (tools.Tool[any], bool) {
	s.mu.Lock()
	s.lookups = append(s.lookups, name+"|"+binding)
	s.mu.Unlock()
	tool, ok := s.tools[name+"|"+binding]
	return tool, ok
}

type testAccess struct {
	mu    sync.Mutex
	value Access
	ok    bool
}

func newTestAccess(access Access, ok bool) *testAccess {
	return &testAccess{value: access, ok: ok}
}

func (a *testAccess) provider() (Access, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.value, a.ok
}

func (a *testAccess) set(access Access, ok bool) {
	a.mu.Lock()
	a.value = access
	a.ok = ok
	a.mu.Unlock()
}

func TestRegistryLocalToolsWithoutSources(t *testing.T) {
	var gotBinding string
	localDef := tools.Definition{
		Name:       "datetime",
		Parameters: json.RawMessage(`{"type":"object"}`),
		Binding:    "local-token",
		Metadata:   &tools.SemanticMetadata{Kind: "native", Label: "Time"},
	}
	local := &poolTestTool{
		definition: localDef,
		execute: func(_ context.Context, call tools.Call) (tools.Result[any], error) {
			gotBinding = call.Binding
			return tools.Result[any]{Content: `{"now":"yes"}`}, nil
		},
	}
	base := tools.NewRegistry[any](local)
	access := newTestAccess(Access{Enabled: true, Generation: 7}, true)
	registry := New(base, access.provider)

	defs := registry.Definitions()
	require.Len(t, defs, 1)
	require.Equal(t, "datetime", defs[0].Name)
	require.NotEqual(t, localDef.Binding, defs[0].Binding)
	require.Equal(t, localDef.Metadata, defs[0].Metadata)

	_, ok := registry.Lookup("datetime")
	require.False(t, ok)
	tool, ok := registry.LookupBound("datetime", defs[0].Binding)
	require.True(t, ok)
	require.Equal(t, defs[0], tool.Definition())

	result := tools.Execute(context.Background(), registry, tools.Call{
		Name: "datetime", Arguments: `{}`, Binding: defs[0].Binding,
	})
	require.False(t, result.IsError)
	require.Equal(t, `{"now":"yes"}`, result.Content)
	require.Equal(t, "local-token", gotBinding)
}

func TestRegistryFailsClosedBeforeLoadAndWhenDisabled(t *testing.T) {
	source := &poolTestSource{
		id: "peer",
		definitions: []tools.Definition{{
			Name: "remote", Parameters: json.RawMessage(`{"type":"object"}`), Binding: "peer-instance",
		}},
	}
	source.tools = map[string]tools.Tool[any]{
		"remote|peer-instance": &poolTestTool{definition: source.definitions[0]},
	}
	local := &poolTestTool{
		definition: tools.Definition{Name: "native", Parameters: json.RawMessage(`{"type":"object"}`)},
	}
	access := newTestAccess(Access{}, false)
	registry := New(tools.NewRegistry[any](local), access.provider, source)
	require.Empty(t, registry.Definitions())
	_, ok := registry.LookupBound("native", encodeBinding(0, localSourceID, ""))
	require.False(t, ok)
	_, ok = registry.LookupBound("remote", encodeBinding(0, "peer", "peer-instance"))
	require.False(t, ok)

	access.set(Access{Enabled: true, Generation: 0}, true)
	defs := registry.Definitions()
	require.Len(t, defs, 2)
	nativeBinding := defs[0].Binding
	require.False(t, tools.Execute(context.Background(), registry, tools.Call{
		Name: "native", Arguments: `{}`, Binding: nativeBinding,
	}).IsError)

	access.set(Access{Enabled: false, Generation: 0}, true)
	require.Empty(t, registry.Definitions())
	_, ok = registry.LookupBound("native", nativeBinding)
	require.False(t, ok)
	result := tools.Execute(context.Background(), registry, tools.Call{
		Name: "native", Arguments: `{}`, Binding: nativeBinding,
	})
	require.True(t, result.IsError)

	access.set(Access{Enabled: true, Generation: 1}, true)
	defs = registry.Definitions()
	require.Len(t, defs, 2)
	require.NotEqual(t, nativeBinding, defs[0].Binding)
	_, ok = registry.LookupBound("native", nativeBinding)
	require.False(t, ok)
	result = tools.Execute(context.Background(), registry, tools.Call{
		Name: "native", Arguments: `{}`, Binding: nativeBinding,
	})
	require.True(t, result.IsError)
	require.False(t, tools.Execute(context.Background(), registry, tools.Call{
		Name: "native", Arguments: `{}`, Binding: defs[0].Binding,
	}).IsError)
}

func TestRegistrySourceExecutionPreservesLocalBindingAndRechecks(t *testing.T) {
	var calls []tools.Call
	source := &poolTestSource{id: "mcp"}
	source.definitions = []tools.Definition{{
		Name:       "mcp__s__echo_12345678",
		Parameters: json.RawMessage(`{"type":"object"}`),
		Binding:    "mcp:server:fp:1",
	}}
	handleA := &poolTestTool{
		definition: source.definitions[0],
		execute: func(_ context.Context, call tools.Call) (tools.Result[any], error) {
			calls = append(calls, call)
			return tools.Result[any]{Content: `{"handle":"a"}`}, nil
		},
	}
	handleB := &poolTestTool{
		definition: source.definitions[0],
		execute: func(_ context.Context, call tools.Call) (tools.Result[any], error) {
			calls = append(calls, call)
			return tools.Result[any]{Content: `{"handle":"b"}`}, nil
		},
	}
	source.tools = map[string]tools.Tool[any]{
		source.definitions[0].Name + "|mcp:server:fp:1": handleA,
	}
	access := newTestAccess(Access{Enabled: true, Generation: 3}, true)
	registry := New[any](nil, access.provider, source)

	defs := registry.Definitions()
	require.Len(t, defs, 1)
	binding := defs[0].Binding

	tool, ok := registry.LookupBound(defs[0].Name, binding)
	require.True(t, ok)
	source.mu.Lock()
	source.tools[source.definitions[0].Name+"|mcp:server:fp:1"] = handleB
	source.mu.Unlock()
	result, err := tool.Execute(context.Background(), tools.Call{
		Name: defs[0].Name, Arguments: `{}`, Binding: binding,
	})
	require.NoError(t, err)
	require.Equal(t, `{"handle":"b"}`, result.Content)
	require.Len(t, calls, 1)
	require.Equal(t, "mcp:server:fp:1", calls[0].Binding)

	result = tools.Execute(context.Background(), registry, tools.Call{
		Name: defs[0].Name, Arguments: `{}`, Binding: binding,
	})
	require.False(t, result.IsError)
	require.Len(t, calls, 2)
	require.Equal(t, "mcp:server:fp:1", calls[1].Binding)

	source.mu.Lock()
	source.lookups = nil
	source.mu.Unlock()
	access.set(Access{Enabled: false, Generation: 3}, true)
	_, err = tool.Execute(context.Background(), tools.Call{
		Name: defs[0].Name, Arguments: `{}`, Binding: binding,
	})
	require.ErrorIs(t, err, ErrNotAvailable)
}

func TestRegistryRejectsInvalidStaleAndWrongSourceBindings(t *testing.T) {
	local := &poolTestTool{
		definition: tools.Definition{Name: "native", Parameters: json.RawMessage(`{"type":"object"}`)},
	}
	sourceA := &poolTestSource{
		id: "peer-a",
		definitions: []tools.Definition{{
			Name: "peer_tool", Parameters: json.RawMessage(`{"type":"object"}`), Binding: "instance-a",
		}},
	}
	sourceA.tools = map[string]tools.Tool[any]{
		"peer_tool|instance-a": &poolTestTool{definition: sourceA.definitions[0]},
	}
	sourceB := &poolTestSource{
		id: "peer-b",
		definitions: []tools.Definition{{
			Name: "peer_tool", Parameters: json.RawMessage(`{"type":"object"}`), Binding: "instance-b",
		}},
	}
	sourceB.tools = map[string]tools.Tool[any]{
		"peer_tool|instance-b": &poolTestTool{definition: sourceB.definitions[0]},
	}
	access := newTestAccess(Access{Enabled: true, Generation: 4}, true)
	registry := New(tools.NewRegistry[any](local), access.provider, sourceA, sourceB)
	defs := registry.Definitions()
	require.Len(t, defs, 2)
	nativeBinding := defs[0].Binding
	peerBinding := defs[1].Binding
	require.True(t, strings.HasPrefix(peerBinding, "v1:4:"))

	tests := []struct {
		name    string
		tool    string
		binding string
	}{
		{name: "empty", tool: "native", binding: ""},
		{name: "garbage", tool: "native", binding: "wrong"},
		{name: "wrong version", tool: "native", binding: "v2:4:bG9jYWw:"},
		{name: "invalid base64", tool: "native", binding: "v1:4:!!!!:"},
		{name: "leading zero generation", tool: "native", binding: "v1:04:bG9jYWw:"},
		{name: "stale generation", tool: "native", binding: encodeBinding(3, localSourceID, "")},
		{name: "future generation", tool: "native", binding: encodeBinding(5, localSourceID, "")},
		{name: "wrong local binding", tool: "native", binding: encodeBinding(4, localSourceID, "other")},
		{name: "wrong source on local", tool: "native", binding: encodeBinding(4, "peer-a", "")},
		{name: "wrong source on peer", tool: "peer_tool", binding: encodeBinding(4, "peer-b", "instance-a")},
		{name: "wrong peer local binding", tool: "peer_tool", binding: encodeBinding(4, "peer-a", "instance-b")},
		{name: "unknown source", tool: "peer_tool", binding: encodeBinding(4, "missing", "instance-a")},
		{name: "binding from another tool", tool: "native", binding: peerBinding},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := registry.LookupBound(tc.tool, tc.binding)
			require.False(t, ok)
		})
	}
	_, ok := registry.LookupBound("native", nativeBinding)
	require.True(t, ok)
	_, ok = registry.LookupBound("peer_tool", peerBinding)
	require.True(t, ok)

	// peer-b lost the deterministic collision to peer-a.
	require.Empty(t, sourceB.lookups)
	require.True(t, tools.Execute(context.Background(), registry, tools.Call{
		Name: "peer_tool", Arguments: `{}`, Binding: encodeBinding(4, "peer-b", "instance-b"),
	}).IsError)
}

func TestRegistryCollisionsAreDeterministic(t *testing.T) {
	buildTool := func(name, marker string) *poolTestTool {
		return &poolTestTool{
			definition: tools.Definition{Name: name, Parameters: json.RawMessage(`{"type":"object"}`), Binding: marker},
			execute: func(context.Context, tools.Call) (tools.Result[any], error) {
				return tools.Result[any]{Content: marker}, nil
			},
		}
	}
	local := buildTool("shared", "local")
	firstPeer := &poolTestSource{
		id: "first",
		definitions: []tools.Definition{
			{Name: "shared", Parameters: json.RawMessage(`{"type":"object"}`), Binding: "first"},
			{Name: "peer_shared", Parameters: json.RawMessage(`{"type":"object"}`), Binding: "first-peer"},
			{Name: "first_only", Parameters: json.RawMessage(`{"type":"object"}`), Binding: "first-only"},
		},
	}
	firstPeer.tools = map[string]tools.Tool[any]{
		"shared|first":           buildTool("shared", "first"),
		"peer_shared|first-peer": buildTool("peer_shared", "first-peer"),
		"first_only|first-only":  buildTool("first_only", "first-only"),
	}
	secondPeer := &poolTestSource{
		id: "second",
		definitions: []tools.Definition{
			{Name: "shared", Parameters: json.RawMessage(`{"type":"object"}`), Binding: "second"},
			{Name: "peer_shared", Parameters: json.RawMessage(`{"type":"object"}`), Binding: "second-peer"},
		},
	}
	secondPeer.tools = map[string]tools.Tool[any]{
		"shared|second":           buildTool("shared", "second"),
		"peer_shared|second-peer": buildTool("peer_shared", "second-peer"),
	}
	duplicate := &poolTestSource{
		id: "first",
		definitions: []tools.Definition{{
			Name: "duplicate_only", Parameters: json.RawMessage(`{"type":"object"}`), Binding: "dup",
		}},
	}
	duplicate.tools = map[string]tools.Tool[any]{
		"duplicate_only|dup": buildTool("duplicate_only", "dup"),
	}
	access := newTestAccess(Access{Enabled: true, Generation: 1}, true)
	registry := New(
		tools.NewRegistry[any](local),
		access.provider,
		firstPeer,
		secondPeer,
		duplicate,
	)
	defs := registry.Definitions()
	seen := map[string]tools.Definition{}
	for _, definition := range defs {
		seen[definition.Name] = definition
	}
	require.Len(t, defs, 3)
	require.Contains(t, seen, "shared")
	require.Contains(t, seen, "peer_shared")
	require.Contains(t, seen, "first_only")
	require.NotContains(t, seen, "duplicate_only")

	result := tools.Execute(context.Background(), registry, tools.Call{
		Name: "shared", Arguments: `{}`, Binding: seen["shared"].Binding,
	})
	require.False(t, result.IsError)
	require.Equal(t, "local", result.Content)

	result = tools.Execute(context.Background(), registry, tools.Call{
		Name: "peer_shared", Arguments: `{}`, Binding: seen["peer_shared"].Binding,
	})
	require.False(t, result.IsError)
	require.Equal(t, "first-peer", result.Content)
}

func TestDecodeBindingRejectsMalformed(t *testing.T) {
	valid := encodeBinding(9, "peer", "local-binding")
	parts, ok := decodeBinding(valid)
	require.True(t, ok)
	require.Equal(t, uint64(9), parts.generation)
	require.Equal(t, "peer", parts.source)
	require.Equal(t, "local-binding", parts.localBinding)

	for _, value := range []string{
		"",
		"v1",
		"v1:9:peer:local-binding",
		"v1:notnum:cGVlcg:bG9jYWwtYmluZGluZw",
		"v1:9::bG9jYWwtYmluZGluZw",
		"v1:9:cGVlcg:!!!",
		"v1:9:cGVlcg:bG9jYWwtYmluZGluZw:extra",
	} {
		_, ok := decodeBinding(value)
		require.False(t, ok, value)
	}
}
