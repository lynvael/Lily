package bootstrap

import (
	"errors"
	"fmt"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/lynvael/Lily/internal/ui"
)

const (
	journalWindowName    = "journal"
	journalWindowTitle   = "Journal — Lily"
	journalWindowURL     = "/journal.html"
	journalDefaultWidth  = 1040
	journalDefaultHeight = 720
	journalMinWidth      = 640
	journalMinHeight     = 420
)

// journalWindowHandle is the subset of application.Window the orchestrator
// operates on.
type journalWindowHandle interface {
	Restore()
	Focus()
	OnClosed(callback func())
}

// journalWindowOpener creates journal windows; implemented by wailsJournalHost
// over Wails.
type journalWindowOpener interface {
	Create(opts application.WebviewWindowOptions) (journalWindowHandle, error)
}

type journalWorkArea struct {
	X      int
	Y      int
	Width  int
	Height int
}

type journalScreenProvider interface {
	PrimaryWorkArea() (journalWorkArea, bool)
}

type journalMainWindow interface {
	OnClosing(callback func())
}

type journalWindowOrchestrator struct {
	mu       sync.Mutex
	windows  journalWindowOpener
	screens  journalScreenProvider
	quit     func()
	quitOnce sync.Once
	current  journalWindowHandle
	session  uint64
}

func newJournalWindowOrchestrator(
	windows journalWindowOpener,
	screens journalScreenProvider,
	quit func(),
) *journalWindowOrchestrator {
	return &journalWindowOrchestrator{windows: windows, screens: screens, quit: quit}
}

// Open creates the journal window or restores and focuses an existing one.
// Closing the window destroys it; a later Open creates a new one.
func (o *journalWindowOrchestrator) Open(bounds *ui.JournalBounds) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.windows == nil {
		return errors.New("journal window manager unavailable")
	}
	if o.current != nil {
		o.current.Restore()
		o.current.Focus()
		return nil
	}

	var (
		work    journalWorkArea
		hasWork bool
	)
	if o.screens != nil {
		work, hasWork = o.screens.PrimaryWorkArea()
	}
	x, y, width, height, centered := clampJournalBounds(bounds, work, hasWork)
	options := application.WebviewWindowOptions{
		Name:      journalWindowName,
		Title:     journalWindowTitle,
		URL:       journalWindowURL,
		Width:     width,
		Height:    height,
		MinWidth:  journalMinWidth,
		MinHeight: journalMinHeight,
	}
	if !centered {
		options.InitialPosition = application.WindowXY
		options.X = x
		options.Y = y
	}
	handle, err := o.windows.Create(options)
	if err != nil {
		return fmt.Errorf("create journal window: %w", err)
	}
	// Wails removes a closed window from its manager asynchronously, so a
	// GetByName lookup can return a destroyed handle; track the close hook
	// instead and clear the handle as soon as closing starts.
	o.session++
	session := o.session
	o.current = handle
	if handle != nil {
		handle.OnClosed(func() {
			o.mu.Lock()
			if o.session == session {
				o.current = nil
			}
			o.mu.Unlock()
		})
	}
	return nil
}

// AttachMainWindow makes closing the main window quit the whole application
// even while the journal window is open.
func (o *journalWindowOrchestrator) AttachMainWindow(main journalMainWindow) {
	if main == nil {
		return
	}
	main.OnClosing(func() {
		o.quitOnce.Do(func() {
			if o.quit != nil {
				o.quit()
			}
		})
	})
}

// clampJournalBounds applies defaults, minimum size and the primary display's
// work area to a requested window geometry.
func clampJournalBounds(
	bounds *ui.JournalBounds,
	work journalWorkArea,
	hasWork bool,
) (x, y, width, height int, centered bool) {
	width = journalDefaultWidth
	height = journalDefaultHeight
	centered = true
	if bounds != nil {
		if bounds.Width > 0 {
			width = bounds.Width
		}
		if bounds.Height > 0 {
			height = bounds.Height
		}
		if bounds.X != 0 || bounds.Y != 0 {
			x = bounds.X
			y = bounds.Y
			centered = false
		}
	}
	if width < journalMinWidth {
		width = journalMinWidth
	}
	if height < journalMinHeight {
		height = journalMinHeight
	}

	hasArea := hasWork && work.Width > 0 && work.Height > 0
	if hasArea {
		if width > work.Width {
			width = work.Width
		}
		if height > work.Height {
			height = work.Height
		}
	}
	if centered {
		return 0, 0, width, height, true
	}

	minX, minY := 0, 0
	if hasArea {
		minX, minY = work.X, work.Y
	}
	if x < minX {
		x = minX
	}
	if y < minY {
		y = minY
	}
	if hasArea {
		maxX := work.X + work.Width - width
		maxY := work.Y + work.Height - height
		if maxX < work.X {
			maxX = work.X
		}
		if maxY < work.Y {
			maxY = work.Y
		}
		if x > maxX {
			x = maxX
		}
		if y > maxY {
			y = maxY
		}
	}
	return x, y, width, height, false
}

// wailsJournalHost adapts the Wails application to the window, screen and quit
// ports. The app is bound after application.New.
type wailsJournalHost struct {
	mu  sync.Mutex
	app *application.App
}

func (h *wailsJournalHost) setApp(app *application.App) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.app = app
}

func (h *wailsJournalHost) currentApp() *application.App {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.app
}

func (h *wailsJournalHost) Create(
	options application.WebviewWindowOptions,
) (journalWindowHandle, error) {
	app := h.currentApp()
	if app == nil {
		return nil, errors.New("wails application is not ready")
	}
	window := app.Window.NewWithOptions(options)
	if window == nil {
		return nil, errors.New("wails created no window")
	}
	return &wailsJournalWindow{window: window}, nil
}

// wailsJournalWindow adapts *application.WebviewWindow to
// journalWindowHandle. Wails has no exported destroyed-state check, so the
// closing hook is the supported liveness signal.
type wailsJournalWindow struct {
	window *application.WebviewWindow
}

func (w *wailsJournalWindow) Restore() { w.window.Restore() }

func (w *wailsJournalWindow) Focus() { w.window.Focus() }

func (w *wailsJournalWindow) OnClosed(callback func()) {
	if w == nil || w.window == nil || callback == nil {
		return
	}
	w.window.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		callback()
	})
}

func (h *wailsJournalHost) PrimaryWorkArea() (journalWorkArea, bool) {
	app := h.currentApp()
	if app == nil || app.Screen == nil {
		return journalWorkArea{}, false
	}
	screen := app.Screen.GetPrimary()
	if screen == nil {
		return journalWorkArea{}, false
	}
	area := screen.WorkArea
	if area.Width <= 0 || area.Height <= 0 {
		return journalWorkArea{}, false
	}
	return journalWorkArea{X: area.X, Y: area.Y, Width: area.Width, Height: area.Height}, true
}

func (h *wailsJournalHost) Quit() {
	if app := h.currentApp(); app != nil {
		app.Quit()
	}
}

// wailsMainWindow registers the main window's closing hook.
type wailsMainWindow struct {
	window application.Window
}

func (w *wailsMainWindow) OnClosing(callback func()) {
	if w == nil || w.window == nil || callback == nil {
		return
	}
	w.window.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		callback()
	})
}
