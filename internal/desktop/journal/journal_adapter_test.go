package journal

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/lynvael/Lily/internal/platform/config"
	"github.com/lynvael/Lily/internal/platform/logging"
	"github.com/lynvael/Lily/internal/ui"
)

type fakeJournalOpener struct {
	bounds []*ui.JournalBounds
	err    error
}

func (f *fakeJournalOpener) Open(bounds *ui.JournalBounds) error {
	f.bounds = append(f.bounds, bounds)
	return f.err
}

func newAdapterForTest(
	t *testing.T,
	levelText string,
	source string,
) (*Backend, *logging.Reader, *logging.Level, string) {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "lily.log")
	reader := logging.NewReader(logPath)
	_, level := logging.New(levelText)
	return &Backend{
		reader:      reader,
		level:       level,
		levelSource: source,
		writeLevel:  config.WriteLogLevel,
		reveal:      revealLogPath,
		maxFileSize: logging.DefaultMaxFileSize,
	}, reader, level, logPath
}

func TestNewRoutesOpenJournalThroughHost(t *testing.T) {
	_, level := logging.New("info")
	backend := New(nil, level, config.LogLevelSourceDefault)
	require.Implements(t, (*ui.JournalBackend)(nil), backend)
	require.NotNil(t, backend.writeLevel)
	require.NotNil(t, backend.reveal)
	require.Equal(t, logging.DefaultMaxFileSize, backend.maxFileSize)

	require.Equal(t, backend.orchestrator, backend.opener)
	windows, ok := backend.orchestrator.windows.(*wailsJournalHost)
	require.True(t, ok)
	require.Same(t, backend.host, windows)
	screens, ok := backend.orchestrator.screens.(*wailsJournalHost)
	require.True(t, ok)
	require.Same(t, backend.host, screens)

	err := backend.OpenJournal(nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "wails application is not ready")

	require.NotPanics(t, func() { backend.AttachMainWindow(nil) })
}

func TestBackendAttachAppBindsHost(t *testing.T) {
	backend := New(nil, nil, config.LogLevelSourceDefault)
	app := &application.App{}

	backend.AttachApp(app)

	require.Same(t, app, backend.host.currentApp())
	windows, ok := backend.orchestrator.windows.(*wailsJournalHost)
	require.True(t, ok)
	require.Same(t, app, windows.currentApp())
}

func TestJournalAdapterGetJournalInfo(t *testing.T) {
	adapter, _, _, logPath := newAdapterForTest(t, "debug", config.LogLevelSourceDefault)

	info, err := adapter.GetJournalInfo()
	require.NoError(t, err)
	require.Equal(t, logPath, info.LogPath)
	require.Equal(t, logPath+".1", info.BackupPath)
	require.Zero(t, info.FileSizeBytes)
	require.False(t, info.BackupAvailable)
	require.EqualValues(t, 25<<20, info.MaxFileSizeBytes)
	require.Equal(t, "debug", info.RecordingLevel)
	require.True(t, info.LevelEditable)
	require.Empty(t, info.LevelLockedReason)
	require.True(t, info.AppliesLive)
	require.False(t, info.RestartRequired)

	require.NoError(t, os.WriteFile(logPath, []byte("12345"), 0o600))
	require.NoError(t, os.WriteFile(logPath+".1", []byte("abc"), 0o600))
	info, err = adapter.GetJournalInfo()
	require.NoError(t, err)
	require.EqualValues(t, 5, info.FileSizeBytes)
	require.True(t, info.BackupAvailable)
}

func TestJournalAdapterGetJournalInfoLockState(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		editable   bool
		lockedText string
	}{
		{name: "config", source: config.LogLevelSourceConfig, editable: true},
		{name: "default", source: config.LogLevelSourceDefault, editable: true},
		{name: "env", source: config.LogLevelSourceEnv, editable: false, lockedText: "env"},
		{name: "dotenv", source: config.LogLevelSourceDotEnv, editable: false, lockedText: "dotenv"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			adapter, _, _, _ := newAdapterForTest(t, "warn", tc.source)
			info, err := adapter.GetJournalInfo()
			require.NoError(t, err)
			require.Equal(t, "warn", info.RecordingLevel)
			require.Equal(t, tc.editable, info.LevelEditable)
			require.Equal(t, tc.lockedText, info.LevelLockedReason)
		})
	}
}

func TestJournalAdapterGetJournalInfoWithoutReader(t *testing.T) {
	adapter := &Backend{level: nil}
	_, err := adapter.GetJournalInfo()
	require.Error(t, err)
}

func TestJournalAdapterReadJournalTailAndSince(t *testing.T) {
	adapter, _, _, logPath := newAdapterForTest(t, "debug", config.LogLevelSourceDefault)
	require.NoError(t, os.WriteFile(logPath, []byte("line-1\nline-2\n"), 0o600))
	require.NoError(t, os.WriteFile(logPath+".1", []byte("prev-1\nprev-2"), 0o600))

	tail, err := adapter.ReadJournalTail(ui.JournalTailRequest{
		Source:   logging.SourceCurrent,
		MaxLines: 10,
		MaxBytes: 1024,
	})
	require.NoError(t, err)
	require.Equal(t, logging.SourceCurrent, tail.Source)
	require.Equal(t, []string{"line-1", "line-2"}, tail.Lines)
	require.EqualValues(t, len("line-1\nline-2\n"), tail.NextOffset)
	require.EqualValues(t, len("line-1\nline-2\n"), tail.FileSizeBytes)
	require.NotEmpty(t, tail.Generation)
	require.False(t, tail.Truncated)

	previous, err := adapter.ReadJournalTail(ui.JournalTailRequest{
		Source:   logging.SourcePrevious,
		MaxLines: 10,
		MaxBytes: 1024,
	})
	require.NoError(t, err)
	require.Equal(t, logging.SourcePrevious, previous.Source)
	require.Equal(t, []string{"prev-1", "prev-2"}, previous.Lines)
	require.NotEqual(t, tail.Generation, previous.Generation)

	file, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = file.WriteString("line-3\n")
	require.NoError(t, err)
	require.NoError(t, file.Close())

	batch, err := adapter.ReadJournalSince(ui.JournalSinceRequest{
		Source:      logging.SourceCurrent,
		OffsetBytes: tail.NextOffset,
		Generation:  tail.Generation,
		MaxBytes:    1024,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"line-3"}, batch.Lines)
	require.Equal(t, tail.Generation, batch.Generation)
	require.False(t, batch.Rotated)
	require.EqualValues(t, len("line-1\nline-2\nline-3\n"), batch.NextOffset)

	require.NoError(t, os.Rename(logPath, logPath+".1"))
	require.NoError(t, os.WriteFile(logPath, []byte("fresh\n"), 0o600))
	rotated, err := adapter.ReadJournalSince(ui.JournalSinceRequest{
		Source:      logging.SourceCurrent,
		OffsetBytes: batch.NextOffset,
		Generation:  batch.Generation,
		MaxBytes:    1024,
	})
	require.NoError(t, err)
	require.True(t, rotated.Rotated)
	require.NotEqual(t, batch.Generation, rotated.Generation)
	require.Equal(t, []string{"fresh"}, rotated.Lines)
	require.EqualValues(t, len("fresh\n"), rotated.NextOffset)
}

func TestJournalAdapterReadErrors(t *testing.T) {
	adapter, _, _, _ := newAdapterForTest(t, "debug", config.LogLevelSourceDefault)

	_, err := adapter.ReadJournalTail(ui.JournalTailRequest{Source: "bogus"})
	require.Error(t, err)
	_, err = adapter.ReadJournalSince(ui.JournalSinceRequest{Source: "bogus"})
	require.Error(t, err)

	noReader := &Backend{}
	_, err = noReader.ReadJournalTail(ui.JournalTailRequest{Source: logging.SourceCurrent})
	require.Error(t, err)
	_, err = noReader.ReadJournalSince(ui.JournalSinceRequest{Source: logging.SourceCurrent})
	require.Error(t, err)
}

func TestJournalAdapterSetRecordingLevel(t *testing.T) {
	adapter, _, level, logPath := newAdapterForTest(t, "info", config.LogLevelSourceDefault)
	_ = logPath
	configPath := filepath.Join(t.TempDir(), "config.json")
	original := `{"dbPath":"keep.db","engines":{"llm":[]},"logLevel":"info"}`
	require.NoError(t, os.WriteFile(configPath, []byte(original), 0o600))
	t.Setenv("LILY_CONFIG", configPath)

	result, err := adapter.SetRecordingLevel("WARNING")
	require.NoError(t, err)
	require.Equal(t, "warn", result.RecordingLevel)
	require.True(t, result.Persisted)
	require.True(t, result.AppliedLive)
	require.Equal(t, "warn", level.String())

	data, err := os.ReadFile(configPath)
	require.NoError(t, err)
	var stored map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &stored))
	var storedLevel string
	require.NoError(t, json.Unmarshal(stored["logLevel"], &storedLevel))
	require.Equal(t, "warn", storedLevel)
	require.JSONEq(t, `"keep.db"`, string(stored["dbPath"]))
	require.JSONEq(t, `{"llm":[]}`, string(stored["engines"]))
}

func TestJournalAdapterSetRecordingLevelLocked(t *testing.T) {
	for _, source := range []string{config.LogLevelSourceEnv, config.LogLevelSourceDotEnv} {
		t.Run(source, func(t *testing.T) {
			adapter, _, level, _ := newAdapterForTest(t, "debug", source)
			configPath := filepath.Join(t.TempDir(), "config.json")
			t.Setenv("LILY_CONFIG", configPath)

			_, err := adapter.SetRecordingLevel("warn")
			require.ErrorIs(t, err, config.ErrLogLevelLocked)
			require.Equal(t, "debug", level.String())
			_, statErr := os.Stat(configPath)
			require.ErrorIs(t, statErr, fs.ErrNotExist)
		})
	}
}

func TestJournalAdapterSetRecordingLevelInvalid(t *testing.T) {
	adapter, _, level, _ := newAdapterForTest(t, "debug", config.LogLevelSourceDefault)
	configPath := filepath.Join(t.TempDir(), "config.json")
	original := `{"logLevel":"debug"}`
	require.NoError(t, os.WriteFile(configPath, []byte(original), 0o600))
	t.Setenv("LILY_CONFIG", configPath)

	_, err := adapter.SetRecordingLevel("bogus")
	require.ErrorIs(t, err, logging.ErrInvalidLevel)
	require.Equal(t, "debug", level.String())
	data, readErr := os.ReadFile(configPath)
	require.NoError(t, readErr)
	require.Equal(t, original, string(data))
}

func TestJournalAdapterSetRecordingLevelPersistFailureLeavesLevel(t *testing.T) {
	adapter, _, level, _ := newAdapterForTest(t, "debug", config.LogLevelSourceDefault)
	configPath := filepath.Join(t.TempDir(), "config.json")
	broken := `{"logLevel": `
	require.NoError(t, os.WriteFile(configPath, []byte(broken), 0o600))
	t.Setenv("LILY_CONFIG", configPath)

	_, err := adapter.SetRecordingLevel("error")
	require.Error(t, err)
	require.Equal(t, "debug", level.String())
	data, readErr := os.ReadFile(configPath)
	require.NoError(t, readErr)
	require.Equal(t, broken, string(data))
}

func TestJournalAdapterSetRecordingLevelConcurrent(t *testing.T) {
	adapter, _, level, _ := newAdapterForTest(t, "info", config.LogLevelSourceDefault)
	var mu sync.Mutex
	persisted := "info"
	adapter.writeLevel = func(canonical string) error {
		mu.Lock()
		persisted = canonical
		mu.Unlock()
		time.Sleep(2 * time.Millisecond)
		return nil
	}

	levels := []string{"warn", "error"}
	const workers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _ = adapter.SetRecordingLevel(levels[i%len(levels)])
		}()
	}
	close(start)
	wg.Wait()

	mu.Lock()
	finalPersisted := persisted
	mu.Unlock()
	require.Equal(t, finalPersisted, level.String())
}

func TestJournalAdapterOpenJournalLocation(t *testing.T) {
	adapter, _, _, logPath := newAdapterForTest(t, "debug", config.LogLevelSourceDefault)
	require.NoError(t, os.WriteFile(logPath, []byte("x\n"), 0o600))
	require.NoError(t, os.WriteFile(logPath+".1", []byte("y\n"), 0o600))

	var revealed []string
	adapter.reveal = func(path string) error {
		revealed = append(revealed, path)
		return nil
	}
	require.NoError(t, adapter.OpenJournalLocation("current"))
	require.NoError(t, adapter.OpenJournalLocation("previous"))
	require.Equal(t, []string{logPath, logPath + ".1"}, revealed)

	require.Error(t, adapter.OpenJournalLocation("bogus"))
	require.Len(t, revealed, 2)

	boom := errors.New("boom")
	adapter.reveal = func(string) error { return boom }
	require.ErrorIs(t, adapter.OpenJournalLocation("current"), boom)

	noReader := &Backend{}
	require.Error(t, noReader.OpenJournalLocation("current"))
}

func TestJournalAdapterOpenJournalLocationMissingFile(t *testing.T) {
	adapter, _, _, _ := newAdapterForTest(t, "debug", config.LogLevelSourceDefault)
	err := adapter.OpenJournalLocation("current")
	require.ErrorIs(t, err, fs.ErrNotExist)

	err = revealLogPath(filepath.Join(t.TempDir(), "absent.log"))
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestJournalAdapterOpenJournal(t *testing.T) {
	adapter, _, _, _ := newAdapterForTest(t, "debug", config.LogLevelSourceDefault)
	opener := &fakeJournalOpener{}
	adapter.opener = opener

	bounds := &ui.JournalBounds{Width: 900, Height: 700}
	require.NoError(t, adapter.OpenJournal(bounds))
	require.NoError(t, adapter.OpenJournal(nil))
	require.Len(t, opener.bounds, 2)
	require.Same(t, bounds, opener.bounds[0])
	require.Nil(t, opener.bounds[1])

	boom := errors.New("boom")
	opener.err = boom
	require.ErrorIs(t, adapter.OpenJournal(nil), boom)

	adapter.opener = nil
	require.Error(t, adapter.OpenJournal(nil))
}
