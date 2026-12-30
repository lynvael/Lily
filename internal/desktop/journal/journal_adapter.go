// Package journal owns the desktop journal backend and its window lifecycle.
package journal

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/lynvael/Lily/internal/platform/config"
	"github.com/lynvael/Lily/internal/platform/logging"
	"github.com/lynvael/Lily/internal/ui"
)

type journalOpener interface {
	Open(bounds *ui.JournalBounds) error
}

// Backend connects the UI journal service to the platform log reader,
// live logger level, config writer and journal window.
type Backend struct {
	mu          sync.Mutex
	reader      *logging.Reader
	level       *logging.Level
	levelSource string
	opener      journalOpener
	writeLevel  func(string) error
	reveal      func(string) error
	maxFileSize int64

	host         *wailsJournalHost
	orchestrator *journalWindowOrchestrator
}

var _ ui.JournalBackend = (*Backend)(nil)

// New creates the desktop journal backend over the platform log reader and
// live logger level. The Wails application and main window attach afterward.
func New(
	reader *logging.Reader,
	level *logging.Level,
	levelSource string,
) *Backend {
	host := &wailsJournalHost{}
	return newBackend(
		reader,
		level,
		levelSource,
		host,
		newJournalWindowOrchestrator(host, host, host.Quit),
	)
}

func newBackend(
	reader *logging.Reader,
	level *logging.Level,
	levelSource string,
	host *wailsJournalHost,
	orchestrator *journalWindowOrchestrator,
) *Backend {
	return &Backend{
		reader:       reader,
		level:        level,
		levelSource:  levelSource,
		opener:       orchestrator,
		writeLevel:   config.WriteLogLevel,
		reveal:       revealLogPath,
		maxFileSize:  logging.DefaultMaxFileSize,
		host:         host,
		orchestrator: orchestrator,
	}
}

// AttachApp binds the Wails application used by later journal window opens.
func (b *Backend) AttachApp(app *application.App) {
	if b.host != nil {
		b.host.setApp(app)
	}
}

// AttachMainWindow makes closing the main window quit the whole application
// even while the journal window is open.
func (b *Backend) AttachMainWindow(window application.Window) {
	if b.orchestrator == nil {
		return
	}
	b.orchestrator.AttachMainWindow(&wailsMainWindow{window: window})
}

func (b *Backend) OpenJournal(bounds *ui.JournalBounds) error {
	if b.opener == nil {
		return errors.New("bootstrap: journal: window opener unavailable")
	}
	if err := b.opener.Open(bounds); err != nil {
		return fmt.Errorf("bootstrap: journal: open window: %w", err)
	}
	return nil
}

func (b *Backend) GetJournalInfo() (ui.JournalInfo, error) {
	reader, err := b.logReader()
	if err != nil {
		return ui.JournalInfo{}, err
	}
	current, err := reader.Stat(logging.SourceCurrent)
	if err != nil {
		return ui.JournalInfo{}, fmt.Errorf("bootstrap: journal: stat log: %w", err)
	}
	backup, err := reader.Stat(logging.SourcePrevious)
	if err != nil {
		return ui.JournalInfo{}, fmt.Errorf("bootstrap: journal: stat backup log: %w", err)
	}
	lockedReason := b.levelLockedReason()
	return ui.JournalInfo{
		LogPath:           reader.LogPath(),
		BackupPath:        reader.BackupPath(),
		FileSizeBytes:     current.Size,
		MaxFileSizeBytes:  b.maxFileSize,
		BackupAvailable:   backup.Exists,
		RecordingLevel:    b.level.String(),
		LevelEditable:     lockedReason == "",
		LevelLockedReason: lockedReason,
		AppliesLive:       true,
		RestartRequired:   false,
	}, nil
}

func (b *Backend) ReadJournalTail(req ui.JournalTailRequest) (ui.JournalTail, error) {
	reader, err := b.logReader()
	if err != nil {
		return ui.JournalTail{}, err
	}
	result, err := reader.Tail(req.Source, req.MaxLines, req.MaxBytes)
	if err != nil {
		return ui.JournalTail{}, fmt.Errorf("bootstrap: journal: read tail: %w", err)
	}
	lines := result.Lines
	if lines == nil {
		lines = []string{}
	}
	return ui.JournalTail{
		Source:        req.Source,
		Generation:    result.Generation,
		FileSizeBytes: result.FileSizeBytes,
		Truncated:     result.Truncated,
		Lines:         lines,
		NextOffset:    result.NextOffset,
	}, nil
}

func (b *Backend) ReadJournalSince(req ui.JournalSinceRequest) (ui.JournalBatch, error) {
	reader, err := b.logReader()
	if err != nil {
		return ui.JournalBatch{}, err
	}
	result, err := reader.Since(req.Source, req.OffsetBytes, req.Generation, req.MaxBytes)
	if err != nil {
		return ui.JournalBatch{}, fmt.Errorf("bootstrap: journal: read since: %w", err)
	}
	lines := result.Lines
	if lines == nil {
		lines = []string{}
	}
	return ui.JournalBatch{
		Generation:    result.Generation,
		FileSizeBytes: result.FileSizeBytes,
		Lines:         lines,
		NextOffset:    result.NextOffset,
		Rotated:       result.Rotated,
	}, nil
}

func (b *Backend) SetRecordingLevel(level string) (ui.RecordingLevelResult, error) {
	canonical, err := logging.CanonicalLevel(level)
	if err != nil {
		return ui.RecordingLevelResult{}, fmt.Errorf("bootstrap: journal: %w", err)
	}
	// Serialize persist and live apply so concurrent changes cannot leave the
	// config file and the running logger disagreeing.
	b.mu.Lock()
	defer b.mu.Unlock()
	if lockedReason := b.levelLockedReason(); lockedReason != "" {
		return ui.RecordingLevelResult{}, fmt.Errorf(
			"bootstrap: journal: %w (%s overrides config.json)",
			config.ErrLogLevelLocked,
			lockedReason,
		)
	}
	if b.level == nil {
		return ui.RecordingLevelResult{}, errors.New("bootstrap: journal: logger level unavailable")
	}
	// Persist first so a failed write leaves the running level untouched.
	if err := b.writeLevel(canonical); err != nil {
		return ui.RecordingLevelResult{}, fmt.Errorf("bootstrap: journal: persist log level: %w", err)
	}
	if err := b.level.Set(canonical); err != nil {
		return ui.RecordingLevelResult{}, fmt.Errorf("bootstrap: journal: apply log level: %w", err)
	}
	return ui.RecordingLevelResult{
		RecordingLevel: b.level.String(),
		Persisted:      true,
		AppliedLive:    true,
	}, nil
}

func (b *Backend) OpenJournalLocation(source string) error {
	reader, err := b.logReader()
	if err != nil {
		return err
	}
	path, err := reader.Path(source)
	if err != nil {
		return fmt.Errorf("bootstrap: journal: %w", err)
	}
	if b.reveal == nil {
		return errors.New("bootstrap: journal: reveal unavailable")
	}
	if err := b.reveal(path); err != nil {
		return fmt.Errorf("bootstrap: journal: reveal log location: %w", err)
	}
	return nil
}

func (b *Backend) logReader() (*logging.Reader, error) {
	if b.reader == nil {
		return nil, errors.New("bootstrap: journal: log file path unavailable")
	}
	return b.reader, nil
}

func (b *Backend) levelLockedReason() string {
	switch b.levelSource {
	case config.LogLevelSourceEnv:
		return "env"
	case config.LogLevelSourceDotEnv:
		return "dotenv"
	default:
		return ""
	}
}

// revealLogPath opens the log file in Explorer with the file selected.
// Non-Windows builds compile and return an unsupported error.
func revealLogPath(path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("log file %s: %w", path, err)
	}
	if runtime.GOOS != "windows" {
		return errors.New("opening the log location is supported on Windows only")
	}
	cmd := exec.Command("explorer.exe", "/select,"+path) //nolint:noctx // Explorer is detached from the request and must outlive it
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start explorer: %w", err)
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}
