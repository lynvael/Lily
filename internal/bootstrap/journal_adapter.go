package bootstrap

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"

	"github.com/lynvael/Lily/internal/platform/config"
	"github.com/lynvael/Lily/internal/platform/logging"
	"github.com/lynvael/Lily/internal/ui"
)

type journalOpener interface {
	Open(bounds *ui.JournalBounds) error
}

// journalAdapter connects the UI journal service to the platform log reader,
// live logger level, config writer and journal window opener.
type journalAdapter struct {
	mu          sync.Mutex
	reader      *logging.Reader
	level       *logging.Level
	levelSource string
	opener      journalOpener
	writeLevel  func(string) error
	reveal      func(string) error
	maxFileSize int64
}

var _ ui.JournalBackend = (*journalAdapter)(nil)

func newJournalAdapter(
	reader *logging.Reader,
	level *logging.Level,
	levelSource string,
	opener journalOpener,
) *journalAdapter {
	return &journalAdapter{
		reader:      reader,
		level:       level,
		levelSource: levelSource,
		opener:      opener,
		writeLevel:  config.WriteLogLevel,
		reveal:      revealLogPath,
		maxFileSize: logging.DefaultMaxFileSize,
	}
}

func (a *journalAdapter) OpenJournal(bounds *ui.JournalBounds) error {
	if a.opener == nil {
		return errors.New("bootstrap: journal: window opener unavailable")
	}
	if err := a.opener.Open(bounds); err != nil {
		return fmt.Errorf("bootstrap: journal: open window: %w", err)
	}
	return nil
}

func (a *journalAdapter) GetJournalInfo() (ui.JournalInfo, error) {
	reader, err := a.logReader()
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
	lockedReason := a.levelLockedReason()
	return ui.JournalInfo{
		LogPath:           reader.LogPath(),
		BackupPath:        reader.BackupPath(),
		FileSizeBytes:     current.Size,
		MaxFileSizeBytes:  a.maxFileSize,
		BackupAvailable:   backup.Exists,
		RecordingLevel:    a.level.String(),
		LevelEditable:     lockedReason == "",
		LevelLockedReason: lockedReason,
		AppliesLive:       true,
		RestartRequired:   false,
	}, nil
}

func (a *journalAdapter) ReadJournalTail(req ui.JournalTailRequest) (ui.JournalTail, error) {
	reader, err := a.logReader()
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

func (a *journalAdapter) ReadJournalSince(req ui.JournalSinceRequest) (ui.JournalBatch, error) {
	reader, err := a.logReader()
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

func (a *journalAdapter) SetRecordingLevel(level string) (ui.RecordingLevelResult, error) {
	canonical, err := logging.CanonicalLevel(level)
	if err != nil {
		return ui.RecordingLevelResult{}, fmt.Errorf("bootstrap: journal: %w", err)
	}
	// Serialize persist and live apply so concurrent changes cannot leave the
	// config file and the running logger disagreeing.
	a.mu.Lock()
	defer a.mu.Unlock()
	if lockedReason := a.levelLockedReason(); lockedReason != "" {
		return ui.RecordingLevelResult{}, fmt.Errorf(
			"bootstrap: journal: %w (%s overrides config.json)",
			config.ErrLogLevelLocked,
			lockedReason,
		)
	}
	if a.level == nil {
		return ui.RecordingLevelResult{}, errors.New("bootstrap: journal: logger level unavailable")
	}
	// Persist first so a failed write leaves the running level untouched.
	if err := a.writeLevel(canonical); err != nil {
		return ui.RecordingLevelResult{}, fmt.Errorf("bootstrap: journal: persist log level: %w", err)
	}
	if err := a.level.Set(canonical); err != nil {
		return ui.RecordingLevelResult{}, fmt.Errorf("bootstrap: journal: apply log level: %w", err)
	}
	return ui.RecordingLevelResult{
		RecordingLevel: a.level.String(),
		Persisted:      true,
		AppliedLive:    true,
	}, nil
}

func (a *journalAdapter) OpenJournalLocation(source string) error {
	reader, err := a.logReader()
	if err != nil {
		return err
	}
	path, err := reader.Path(source)
	if err != nil {
		return fmt.Errorf("bootstrap: journal: %w", err)
	}
	if a.reveal == nil {
		return errors.New("bootstrap: journal: reveal unavailable")
	}
	if err := a.reveal(path); err != nil {
		return fmt.Errorf("bootstrap: journal: reveal log location: %w", err)
	}
	return nil
}

func (a *journalAdapter) logReader() (*logging.Reader, error) {
	if a.reader == nil {
		return nil, errors.New("bootstrap: journal: log file path unavailable")
	}
	return a.reader, nil
}

func (a *journalAdapter) levelLockedReason() string {
	switch a.levelSource {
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
