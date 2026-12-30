package journal

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/lynvael/Lily/internal/platform/config"
	"github.com/lynvael/Lily/internal/ui"
)

type fakeJournalWindow struct {
	restoreCalls int
	focusCalls   int
	closed       bool
	onClosed     func()
}

func (f *fakeJournalWindow) Restore() { f.restoreCalls++ }
func (f *fakeJournalWindow) Focus()   { f.focusCalls++ }

func (f *fakeJournalWindow) OnClosed(callback func()) {
	f.onClosed = callback
}

func (f *fakeJournalWindow) triggerClose() {
	if f.closed {
		return
	}
	f.closed = true
	if f.onClosed != nil {
		f.onClosed()
	}
}

type fakeJournalWindows struct {
	openWindows map[string]*fakeJournalWindow
	created     []application.WebviewWindowOptions
	createErr   error
}

func newFakeJournalWindows() *fakeJournalWindows {
	return &fakeJournalWindows{openWindows: map[string]*fakeJournalWindow{}}
}

func (f *fakeJournalWindows) Create(
	options application.WebviewWindowOptions,
) (journalWindowHandle, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	f.created = append(f.created, options)
	window := &fakeJournalWindow{}
	f.openWindows[options.Name] = window
	return window, nil
}

// closeWithoutRemoval mimics Wails, where the closed window stays in the
// manager map for a short while after its closing event.
func (f *fakeJournalWindows) closeWithoutRemoval(name string) {
	if window, ok := f.openWindows[name]; ok {
		window.triggerClose()
	}
}

type fakeJournalScreens struct {
	area journalWorkArea
	ok   bool
}

func (f *fakeJournalScreens) PrimaryWorkArea() (journalWorkArea, bool) {
	return f.area, f.ok
}

func TestJournalOrchestratorCreateFocusReopen(t *testing.T) {
	windows := newFakeJournalWindows()
	screens := &fakeJournalScreens{}
	orchestrator := newJournalWindowOrchestrator(windows, screens, nil)

	require.NoError(t, orchestrator.Open(nil))
	require.Len(t, windows.created, 1)
	options := windows.created[0]
	require.Equal(t, journalWindowName, options.Name)
	require.Equal(t, journalWindowTitle, options.Title)
	require.Equal(t, journalWindowURL, options.URL)
	require.Equal(t, 1040, options.Width)
	require.Equal(t, 720, options.Height)
	require.Equal(t, 640, options.MinWidth)
	require.Equal(t, 420, options.MinHeight)
	require.Equal(t, application.WindowCentered, options.InitialPosition)

	require.NoError(t, orchestrator.Open(&ui.JournalBounds{Width: 800, Height: 500}))
	require.Len(t, windows.created, 1)
	window := windows.openWindows[journalWindowName]
	require.Equal(t, 1, window.restoreCalls)
	require.Equal(t, 1, window.focusCalls)

	// The closed window is still in the manager map; the close hook must
	// still force a fresh window instead of focusing the dead handle.
	windows.closeWithoutRemoval(journalWindowName)
	require.Contains(t, windows.openWindows, journalWindowName)
	require.NoError(t, orchestrator.Open(nil))
	require.Len(t, windows.created, 2)
	reopened := windows.openWindows[journalWindowName]
	require.NotSame(t, window, reopened)
	require.Zero(t, reopened.restoreCalls)

	require.NoError(t, orchestrator.Open(nil))
	require.Len(t, windows.created, 2)
	require.Equal(t, 1, reopened.restoreCalls)
	require.Equal(t, 1, reopened.focusCalls)
}

func TestJournalOrchestratorOpenBounds(t *testing.T) {
	windows := newFakeJournalWindows()
	screens := &fakeJournalScreens{area: journalWorkArea{Width: 1920, Height: 1080}, ok: true}
	orchestrator := newJournalWindowOrchestrator(windows, screens, nil)

	bounds := &ui.JournalBounds{Width: 900, Height: 600, X: 100, Y: 50}
	require.NoError(t, orchestrator.Open(bounds))
	require.Len(t, windows.created, 1)
	options := windows.created[0]
	require.Equal(t, 900, options.Width)
	require.Equal(t, 600, options.Height)
	require.Equal(t, application.WindowXY, options.InitialPosition)
	require.Equal(t, 100, options.X)
	require.Equal(t, 50, options.Y)
}

func TestJournalOrchestratorCreateError(t *testing.T) {
	windows := newFakeJournalWindows()
	windows.createErr = errors.New("create failed")
	orchestrator := newJournalWindowOrchestrator(windows, nil, nil)

	err := orchestrator.Open(nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "create journal window: create failed")

	noWindows := newJournalWindowOrchestrator(nil, nil, nil)
	require.Error(t, noWindows.Open(nil))
}

func TestClampJournalBounds(t *testing.T) {
	work := journalWorkArea{Width: 1920, Height: 1080}
	offsetWork := journalWorkArea{X: 100, Y: 50, Width: 1920, Height: 1080}
	tests := []struct {
		name       string
		bounds     *ui.JournalBounds
		work       journalWorkArea
		hasWork    bool
		wantX      int
		wantY      int
		wantWidth  int
		wantHeight int
		centered   bool
	}{
		{
			name:       "nil bounds default centered",
			wantWidth:  1040,
			wantHeight: 720,
			centered:   true,
		},
		{
			name:       "zero bounds default centered",
			bounds:     &ui.JournalBounds{},
			wantWidth:  1040,
			wantHeight: 720,
			centered:   true,
		},
		{
			name:       "below minimum clamps up",
			bounds:     &ui.JournalBounds{Width: 100, Height: 100, X: 10, Y: 20},
			wantX:      10,
			wantY:      20,
			wantWidth:  640,
			wantHeight: 420,
		},
		{
			name:       "negative position clamps to zero without screens",
			bounds:     &ui.JournalBounds{Width: 700, Height: 500, X: -10, Y: -20},
			wantX:      0,
			wantY:      0,
			wantWidth:  700,
			wantHeight: 500,
		},
		{
			name:       "negative dimensions use defaults",
			bounds:     &ui.JournalBounds{Width: -5, Height: -5},
			wantWidth:  1040,
			wantHeight: 720,
			centered:   true,
		},
		{
			name:       "oversized centered clamps to work area",
			bounds:     &ui.JournalBounds{Width: 4000, Height: 3000},
			work:       work,
			hasWork:    true,
			wantWidth:  1920,
			wantHeight: 1080,
			centered:   true,
		},
		{
			name:       "oversized positioned clamps size and position",
			bounds:     &ui.JournalBounds{Width: 4000, Height: 3000, X: 500, Y: 500},
			work:       work,
			hasWork:    true,
			wantX:      0,
			wantY:      0,
			wantWidth:  1920,
			wantHeight: 1080,
		},
		{
			name:       "position past right and bottom clamps",
			bounds:     &ui.JournalBounds{Width: 700, Height: 500, X: 5000, Y: 5000},
			work:       work,
			hasWork:    true,
			wantX:      1220,
			wantY:      580,
			wantWidth:  700,
			wantHeight: 500,
		},
		{
			name:       "negative position clamps to work origin",
			bounds:     &ui.JournalBounds{Width: 700, Height: 500, X: -50, Y: -10},
			work:       offsetWork,
			hasWork:    true,
			wantX:      100,
			wantY:      50,
			wantWidth:  700,
			wantHeight: 500,
		},
		{
			name:       "offset work area position clamps within it",
			bounds:     &ui.JournalBounds{Width: 700, Height: 500, X: 5000, Y: 5000},
			work:       offsetWork,
			hasWork:    true,
			wantX:      1320,
			wantY:      630,
			wantWidth:  700,
			wantHeight: 500,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			x, y, width, height, centered := clampJournalBounds(tc.bounds, tc.work, tc.hasWork)
			require.Equal(t, tc.wantX, x)
			require.Equal(t, tc.wantY, y)
			require.Equal(t, tc.wantWidth, width)
			require.Equal(t, tc.wantHeight, height)
			require.Equal(t, tc.centered, centered)
		})
	}
}

type fakeMainWindow struct {
	callback func()
}

func (f *fakeMainWindow) OnClosing(callback func()) {
	f.callback = callback
}

// fakeApplicationWindow embeds application.Window for its unexported methods
// and overrides only the event hook the main window wrapper registers.
type fakeApplicationWindow struct {
	application.Window
	eventType events.WindowEventType
	callback  func(*application.WindowEvent)
}

func (f *fakeApplicationWindow) OnWindowEvent(
	eventType events.WindowEventType,
	callback func(*application.WindowEvent),
) func() {
	f.eventType = eventType
	f.callback = callback
	return func() {}
}

func TestBackendAttachMainWindowRegistersQuitOnce(t *testing.T) {
	host := &wailsJournalHost{}
	quitCalls := 0
	orchestrator := newJournalWindowOrchestrator(host, host, func() {
		quitCalls++
	})
	backend := newBackend(nil, nil, config.LogLevelSourceDefault, host, orchestrator)
	window := &fakeApplicationWindow{}

	backend.AttachMainWindow(window)

	require.Equal(t, events.Common.WindowClosing, window.eventType)
	require.NotNil(t, window.callback)
	window.callback(nil)
	window.callback(nil)
	require.Equal(t, 1, quitCalls)
}

func TestJournalOrchestratorMainCloseQuitsOnce(t *testing.T) {
	windows := newFakeJournalWindows()
	quitCalls := 0
	orchestrator := newJournalWindowOrchestrator(windows, nil, func() {
		quitCalls++
	})
	mainWindow := &fakeMainWindow{}
	orchestrator.AttachMainWindow(mainWindow)
	require.NotNil(t, mainWindow.callback)

	// Opening/focusing the journal does not quit.
	require.NoError(t, orchestrator.Open(nil))
	require.NoError(t, orchestrator.Open(nil))
	require.Zero(t, quitCalls)

	mainWindow.callback()
	mainWindow.callback()
	require.Equal(t, 1, quitCalls)

	orchestrator.AttachMainWindow(nil)
	require.Equal(t, 1, quitCalls)
}
