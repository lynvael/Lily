// Package events forwards UI events to the Wails application once it exists.
package events

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Emitter is the shared UI event emitter created before the Wails app exists.
type Emitter struct {
	mu   sync.Mutex
	emit func(name string, data any)
}

// New creates an unattached event emitter; emits are dropped until AttachApp.
func New() *Emitter {
	return &Emitter{}
}

// AttachApp binds the Wails application and its event manager.
func (e *Emitter) AttachApp(app *application.App) {
	var emit func(name string, data any)
	if app != nil && app.Event != nil {
		emit = func(name string, data any) {
			app.Event.Emit(name, data)
		}
	}
	e.mu.Lock()
	e.emit = emit
	e.mu.Unlock()
}

// Emit forwards an event outside the lock; unattached emitters drop it.
func (e *Emitter) Emit(name string, data any) {
	e.mu.Lock()
	emit := e.emit
	e.mu.Unlock()
	if emit != nil {
		emit(name, data)
	}
}
