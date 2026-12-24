package bootstrap

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// shutdownWatcher bridges the bootstrap context to the Wails application.
// Wails calls ServiceStartup after the platform app exists, so a context
// canceled during or before Run still triggers a graceful Quit without racing
// a nil platform implementation.
type shutdownWatcher struct {
	ctx context.Context
	app *application.App
}

var _ application.ServiceStartup = (*shutdownWatcher)(nil)

func (w *shutdownWatcher) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if w == nil || w.app == nil {
		return nil
	}
	watchContext(w.ctx, w.app.Context(), w.app.Quit)
	return nil
}

// watchContext calls quit once when ctx is canceled before appCtx. The
// returned channel closes when the watcher exits.
func watchContext(ctx, appCtx context.Context, quit func()) <-chan struct{} {
	done := make(chan struct{})
	if ctx == nil || quit == nil {
		close(done)
		return done
	}
	if appCtx == nil {
		appCtx = context.Background()
	}
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			if appCtx.Err() == nil {
				quit()
			}
		case <-appCtx.Done():
		}
	}()
	return done
}
