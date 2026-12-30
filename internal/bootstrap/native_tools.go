package bootstrap

import (
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/nativetools"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	"github.com/lynvael/Lily/internal/toolpool"
	"github.com/lynvael/Lily/internal/tools"
)

// newToolAccessProvider adapts the committed settings snapshot to the neutral
// tools access provider. Before load it fails closed.
func newToolAccessProvider(settings *settingsapp.Service) toolpool.AccessProvider {
	return func() (toolpool.Access, bool) {
		access, ok := settings.ToolsAccessSnapshot()
		if !ok {
			return toolpool.Access{}, false
		}
		return toolpool.Access{
			Enabled:    access.Enabled,
			Generation: access.Generation,
		}, true
	}
}

// newBaseToolRegistry builds the built-in native tool registry.
func newBaseToolRegistry(
	workspaceRoot string,
	opts ...nativetools.Option,
) tools.Registry[conversationapp.ReplyEvent] {
	options := make([]nativetools.Option, 0, len(opts)+1)
	options = append(options, nativetools.WithWorkspace(workspaceRoot))
	options = append(options, opts...)
	return tools.NewRegistry(nativetools.Tools[conversationapp.ReplyEvent](options...)...)
}
