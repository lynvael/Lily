// Package toolpool composes core tools with access-gated peer sources. It
// imports only the standard library and internal/tools.
package toolpool

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"

	"github.com/lynvael/Lily/internal/tools"
)

const (
	bindingVersion = "v1"
	localSourceID  = "local"
)

// ErrNotAvailable reports that a bound tool is no longer offered or valid for
// the current access snapshot.
var ErrNotAvailable = errors.New("tool is not available")

// Access is the committed global tool switch snapshot injected into a pool.
type Access struct {
	Enabled    bool
	Generation uint64
}

// AccessProvider returns the current access snapshot; ok is false before the
// snapshot is loaded.
type AccessProvider func() (Access, bool)

// Source contributes tools from one peer integration without making the pool
// depend on that integration's runtime.
type Source[Event any] interface {
	SourceID() string
	Definitions() []tools.Definition
	LookupBound(name, binding string) (tools.Tool[Event], bool)
}

type sourceEntry[Event any] struct {
	id     string
	source Source[Event]
}

// Registry composes local tools with peer sources behind access-gated,
// source-scoped bindings. Discovery keeps the first owner of a name: local
// tools first, then sources in registration order.
type Registry[Event any] struct {
	base    tools.Registry[Event]
	access  AccessProvider
	sources []sourceEntry[Event]
}

var (
	_ tools.Registry[any] = (*Registry[any])(nil)
	_ interface {
		LookupBound(string, string) (tools.Tool[any], bool)
	} = (*Registry[any])(nil)
)

// New composes local tools with peer sources. Duplicate source ids, empty
// source ids and the reserved local source id are ignored deterministically
// after the first source.
func New[Event any](
	base tools.Registry[Event],
	access AccessProvider,
	sources ...Source[Event],
) *Registry[Event] {
	registry := &Registry[Event]{base: base, access: access}
	seenSources := map[string]struct{}{localSourceID: {}}
	for _, source := range sources {
		if source == nil {
			continue
		}
		id := source.SourceID()
		if id == "" {
			continue
		}
		if _, exists := seenSources[id]; exists {
			continue
		}
		seenSources[id] = struct{}{}
		registry.sources = append(registry.sources, sourceEntry[Event]{id: id, source: source})
	}
	return registry
}

type offeredTool struct {
	source       string
	localBinding string
	definition   tools.Definition
}

func (r *Registry[Event]) accessSnapshot() (Access, bool) {
	if r.access == nil {
		return Access{}, false
	}
	return r.access()
}

func (r *Registry[Event]) offered(access Access) []offeredTool {
	offered := make([]offeredTool, 0)
	seenNames := map[string]struct{}{}
	if r.base != nil {
		for _, definition := range r.base.Definitions() {
			if definition.Name == "" {
				continue
			}
			if _, exists := seenNames[definition.Name]; exists {
				continue
			}
			seenNames[definition.Name] = struct{}{}
			localBinding := definition.Binding
			definition.Binding = encodeBinding(access.Generation, localSourceID, localBinding)
			offered = append(offered, offeredTool{
				source:       localSourceID,
				localBinding: localBinding,
				definition:   definition,
			})
		}
	}
	for _, source := range r.sources {
		for _, definition := range source.source.Definitions() {
			if definition.Name == "" {
				continue
			}
			if _, exists := seenNames[definition.Name]; exists {
				continue
			}
			seenNames[definition.Name] = struct{}{}
			localBinding := definition.Binding
			definition.Binding = encodeBinding(access.Generation, source.id, localBinding)
			offered = append(offered, offeredTool{
				source:       source.id,
				localBinding: localBinding,
				definition:   definition,
			})
		}
	}
	return offered
}

func (r *Registry[Event]) Definitions() []tools.Definition {
	access, ok := r.accessSnapshot()
	if !ok || !access.Enabled {
		return []tools.Definition{}
	}
	offered := r.offered(access)
	definitions := make([]tools.Definition, 0, len(offered))
	for _, item := range offered {
		definitions = append(definitions, item.definition)
	}
	return definitions
}

// Lookup stays bound-only so unbound callers cannot bypass access generation
// and source bindings.
func (r *Registry[Event]) Lookup(string) (tools.Tool[Event], bool) {
	return nil, false
}

func (r *Registry[Event]) LookupBound(
	name, binding string,
) (tools.Tool[Event], bool) {
	access, ok := r.accessSnapshot()
	if !ok || !access.Enabled {
		return nil, false
	}
	resolved, err := r.resolve(access, name, binding)
	if err != nil {
		return nil, false
	}
	return &boundTool[Event]{
		registry:   r,
		name:       name,
		binding:    binding,
		definition: resolved.definition,
	}, true
}

type resolvedTool[Event any] struct {
	tool         tools.Tool[Event]
	localBinding string
	definition   tools.Definition
}

func (r *Registry[Event]) resolve(
	access Access,
	name, binding string,
) (resolvedTool[Event], error) {
	parts, ok := decodeBinding(binding)
	if !ok || parts.generation != access.Generation {
		return resolvedTool[Event]{}, ErrNotAvailable
	}
	var offered offeredTool
	found := false
	for _, item := range r.offered(access) {
		if item.definition.Name == name {
			offered = item
			found = true
			break
		}
	}
	if !found ||
		offered.source != parts.source ||
		offered.localBinding != parts.localBinding ||
		offered.definition.Binding != binding {
		return resolvedTool[Event]{}, ErrNotAvailable
	}
	if offered.source == localSourceID {
		if r.base == nil {
			return resolvedTool[Event]{}, ErrNotAvailable
		}
		tool, ok := r.base.Lookup(name)
		if !ok || tool == nil ||
			tool.Definition().Name != name ||
			tool.Definition().Binding != offered.localBinding {
			return resolvedTool[Event]{}, ErrNotAvailable
		}
		return resolvedTool[Event]{
			tool:         tool,
			localBinding: offered.localBinding,
			definition:   offered.definition,
		}, nil
	}
	var source *sourceEntry[Event]
	for i := range r.sources {
		if r.sources[i].id == offered.source {
			source = &r.sources[i]
			break
		}
	}
	if source == nil {
		return resolvedTool[Event]{}, ErrNotAvailable
	}
	tool, ok := source.source.LookupBound(name, offered.localBinding)
	if !ok || tool == nil {
		return resolvedTool[Event]{}, ErrNotAvailable
	}
	return resolvedTool[Event]{
		tool:         tool,
		localBinding: offered.localBinding,
		definition:   offered.definition,
	}, nil
}

type boundTool[Event any] struct {
	registry   *Registry[Event]
	name       string
	binding    string
	definition tools.Definition
}

var _ tools.Tool[any] = (*boundTool[any])(nil)

func (t *boundTool[Event]) Definition() tools.Definition {
	return t.definition
}

func (t *boundTool[Event]) Execute(
	ctx context.Context,
	call tools.Call,
) (tools.Result[Event], error) {
	if call.Name != t.name {
		return tools.Result[Event]{}, ErrNotAvailable
	}
	access, ok := t.registry.accessSnapshot()
	if !ok || !access.Enabled {
		return tools.Result[Event]{}, ErrNotAvailable
	}
	resolved, err := t.registry.resolve(access, t.name, t.binding)
	if err != nil {
		return tools.Result[Event]{}, err
	}
	localCall := call
	localCall.Binding = resolved.localBinding
	return resolved.tool.Execute(ctx, localCall)
}

type bindingParts struct {
	generation   uint64
	source       string
	localBinding string
}

func encodeBinding(generation uint64, source, localBinding string) string {
	return bindingVersion + ":" +
		strconv.FormatUint(generation, 10) + ":" +
		base64.RawURLEncoding.EncodeToString([]byte(source)) + ":" +
		base64.RawURLEncoding.EncodeToString([]byte(localBinding))
}

func decodeBinding(value string) (bindingParts, bool) {
	parts := strings.Split(value, ":")
	if len(parts) != 4 || parts[0] != bindingVersion {
		return bindingParts{}, false
	}
	generation, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return bindingParts{}, false
	}
	source, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(source) == 0 {
		return bindingParts{}, false
	}
	localBinding, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		return bindingParts{}, false
	}
	return bindingParts{
		generation:   generation,
		source:       string(source),
		localBinding: string(localBinding),
	}, true
}
