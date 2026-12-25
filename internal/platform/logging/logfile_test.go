package logging

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testReader(path string) *Reader {
	reader := NewReader(path)
	reader.retryWindow = 0
	return reader
}

func writeLog(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestReaderStatAndPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lily.log")
	reader := testReader(path)

	currentPath, err := reader.Path(SourceCurrent)
	require.NoError(t, err)
	require.Equal(t, path, currentPath)
	previousPath, err := reader.Path(SourcePrevious)
	require.NoError(t, err)
	require.Equal(t, path+".1", previousPath)
	_, err = reader.Path("bogus")
	require.Error(t, err)

	missing, err := reader.Stat(SourceCurrent)
	require.NoError(t, err)
	require.False(t, missing.Exists)
	require.Zero(t, missing.Size)
	require.Equal(t, path, missing.Path)

	writeLog(t, path, "")
	empty, err := reader.Stat(SourceCurrent)
	require.NoError(t, err)
	require.True(t, empty.Exists)
	require.Zero(t, empty.Size)

	writeLog(t, path, "line\n")
	filled, err := reader.Stat(SourceCurrent)
	require.NoError(t, err)
	require.True(t, filled.Exists)
	require.EqualValues(t, 5, filled.Size)

	backup, err := reader.Stat(SourcePrevious)
	require.NoError(t, err)
	require.False(t, backup.Exists)
	require.Equal(t, path+".1", backup.Path)
}

func TestReaderTail(t *testing.T) {
	const content = "a\nb\nc\nd\n"
	tests := []struct {
		name      string
		maxLines  int
		maxBytes  int64
		wantLines []string
		wantNext  int64
		wantTrunc bool
	}{
		{
			name:      "last N lines truncated",
			maxLines:  2,
			maxBytes:  1024,
			wantLines: []string{"c", "d"},
			wantNext:  int64(len(content)),
			wantTrunc: true,
		},
		{
			name:      "all lines fit",
			maxLines:  10,
			maxBytes:  1024,
			wantLines: []string{"a", "b", "c", "d"},
			wantNext:  int64(len(content)),
		},
		{
			name:      "exact line cap not truncated",
			maxLines:  4,
			maxBytes:  1024,
			wantLines: []string{"a", "b", "c", "d"},
			wantNext:  int64(len(content)),
		},
		{
			name:      "byte cap keeps newest lines",
			maxLines:  10,
			maxBytes:  2,
			wantLines: []string{"c", "d"},
			wantNext:  int64(len(content)),
			wantTrunc: true,
		},
		{
			name:      "zero values default",
			maxLines:  0,
			maxBytes:  0,
			wantLines: []string{"a", "b", "c", "d"},
			wantNext:  int64(len(content)),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "lily.log")
			writeLog(t, path, content)
			reader := testReader(path)

			tail, err := reader.Tail(SourceCurrent, tc.maxLines, tc.maxBytes)
			require.NoError(t, err)
			require.Equal(t, tc.wantLines, tail.Lines)
			require.Equal(t, tc.wantNext, tail.NextOffset)
			require.EqualValues(t, len(content), tail.FileSizeBytes)
			require.Equal(t, tc.wantTrunc, tail.Truncated)
			require.NotEmpty(t, tail.Generation)
		})
	}
}

func TestReaderTailEmptyMissingAndTorn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lily.log")
	reader := testReader(path)

	_, err := reader.Tail(SourceCurrent, 10, 1024)
	require.ErrorIs(t, err, fs.ErrNotExist)

	writeLog(t, path, "")
	empty, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)
	require.NotNil(t, empty.Lines)
	require.Empty(t, empty.Lines)
	require.Zero(t, empty.NextOffset)
	require.Zero(t, empty.FileSizeBytes)
	require.NotEmpty(t, empty.Generation)

	writeLog(t, path, "a\npartial")
	torn, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)
	require.Equal(t, []string{"a"}, torn.Lines)
	require.EqualValues(t, 2, torn.NextOffset)
	require.EqualValues(t, len("a\npartial"), torn.FileSizeBytes)
	require.False(t, torn.Truncated)

	writeLog(t, path, "only-partial")
	onlyPartial, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)
	require.Empty(t, onlyPartial.Lines)
	require.Zero(t, onlyPartial.NextOffset)
}

func TestReaderTailOversizeLineCappedNotDropped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	long := strings.Repeat("x", 100)
	writeLog(t, path, "old\n"+long+"\n")
	reader := testReader(path)

	tail, err := reader.Tail(SourceCurrent, 10, 16)
	require.NoError(t, err)
	require.Len(t, tail.Lines, 1)
	require.Len(t, tail.Lines[0], 16)
	require.Equal(t, long[:16], tail.Lines[0])
	require.True(t, tail.Truncated)
	require.EqualValues(t, len("old\n"+long+"\n"), tail.NextOffset)
}

func TestReaderTailHugeLineCapsFromLineStart(t *testing.T) {
	const maxBytes = int64(64)
	huge := strings.Repeat("H", int(maxBytes+tailScanSlack+100))
	tests := []struct {
		name    string
		source  string
		content string
		backup  bool
	}{
		{
			name:    "current complete huge line",
			source:  SourceCurrent,
			content: huge + "\n",
		},
		{
			name:    "previous unterminated huge line",
			source:  SourcePrevious,
			content: huge,
			backup:  true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "lily.log")
			target := path
			if tc.backup {
				target = path + ".1"
			}
			writeLog(t, target, tc.content)
			reader := testReader(path)

			tail, err := reader.Tail(tc.source, 10, maxBytes)
			require.NoError(t, err)
			require.Len(t, tail.Lines, 1)
			require.Equal(t, huge[:maxBytes], tail.Lines[0])
			require.True(t, tail.Truncated)
			require.EqualValues(t, len(tc.content), tail.NextOffset)
			require.EqualValues(t, len(tc.content), tail.FileSizeBytes)
		})
	}
}

func TestReaderTailPreviousSnapshotIncludesUnterminated(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lily.log")
	backup := path + ".1"
	writeLog(t, backup, "prev-1\nprev-2")
	reader := testReader(path)

	tail, err := reader.Tail(SourcePrevious, 10, 1024)
	require.NoError(t, err)
	require.Equal(t, []string{"prev-1", "prev-2"}, tail.Lines)
	require.EqualValues(t, len("prev-1\nprev-2"), tail.NextOffset)
	require.EqualValues(t, len("prev-1\nprev-2"), tail.FileSizeBytes)
	require.False(t, tail.Truncated)

	_, err = reader.Tail(SourceCurrent, 10, 1024)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestReaderLegacyTextPassedThroughVerbatim(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	content := "plain legacy line\r\n{not json at all}\n{\"msg\":\"old\"}\n"
	writeLog(t, path, content)
	reader := testReader(path)

	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)
	require.Equal(t, []string{"plain legacy line", "{not json at all}", `{"msg":"old"}`}, tail.Lines)
	require.EqualValues(t, len(content), tail.NextOffset)

	batch, err := reader.Since(SourceCurrent, 0, tail.Generation, 1024)
	require.NoError(t, err)
	require.Equal(t, tail.Lines, batch.Lines)
	require.EqualValues(t, len(content), batch.NextOffset)
	require.False(t, batch.Rotated)
}

func TestReaderSinceChunksOutOfOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	content := "one\ntwo\nthree\nfour\nfive\n"
	writeLog(t, path, content)
	reader := testReader(path)

	tail, err := reader.Tail(SourceCurrent, 1, 1024)
	require.NoError(t, err)
	generation := tail.Generation

	offset := int64(0)
	var lines []string
	for range 20 {
		batch, err := reader.Since(SourceCurrent, offset, generation, 6)
		require.NoError(t, err)
		require.False(t, batch.Rotated)
		require.Equal(t, generation, batch.Generation)
		lines = append(lines, batch.Lines...)
		if batch.NextOffset == offset {
			break
		}
		require.Greater(t, batch.NextOffset, offset)
		offset = batch.NextOffset
	}
	require.EqualValues(t, len(content), offset)
	require.Equal(t, []string{"one", "two", "three", "four", "five"}, lines)
}

func TestReaderSinceBackfillChunks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	content := "aa\nbb\ncc\n"
	writeLog(t, path, content)
	reader := testReader(path)
	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)

	first, err := reader.Since(SourceCurrent, 0, tail.Generation, 4)
	require.NoError(t, err)
	require.Equal(t, []string{"aa"}, first.Lines)
	require.EqualValues(t, 3, first.NextOffset)

	second, err := reader.Since(SourceCurrent, first.NextOffset, tail.Generation, 4)
	require.NoError(t, err)
	require.Equal(t, []string{"bb"}, second.Lines)
	require.EqualValues(t, 6, second.NextOffset)

	third, err := reader.Since(SourceCurrent, second.NextOffset, tail.Generation, 4)
	require.NoError(t, err)
	require.Equal(t, []string{"cc"}, third.Lines)
	require.EqualValues(t, 9, third.NextOffset)
}

func TestReaderSinceTornLineThenCompleted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	writeLog(t, path, "done\npartial")
	reader := testReader(path)
	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)
	require.Equal(t, []string{"done"}, tail.Lines)
	require.EqualValues(t, 5, tail.NextOffset)

	first, err := reader.Since(SourceCurrent, tail.NextOffset, tail.Generation, 1024)
	require.NoError(t, err)
	require.NotNil(t, first.Lines)
	require.Empty(t, first.Lines)
	require.Equal(t, tail.NextOffset, first.NextOffset)
	require.False(t, first.Rotated)

	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = file.WriteString("\nnext\n")
	require.NoError(t, err)
	require.NoError(t, file.Close())

	second, err := reader.Since(SourceCurrent, tail.NextOffset, tail.Generation, 1024)
	require.NoError(t, err)
	require.Equal(t, []string{"partial", "next"}, second.Lines)
	require.EqualValues(t, len("done\npartial\nnext\n"), second.NextOffset)
	require.False(t, second.Rotated)
}

func TestReaderSinceAppendThenRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	writeLog(t, path, "line-1\n")
	reader := testReader(path)
	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)

	batch, err := reader.Since(SourceCurrent, tail.NextOffset, tail.Generation, 1024)
	require.NoError(t, err)
	require.Empty(t, batch.Lines)
	require.Equal(t, tail.NextOffset, batch.NextOffset)

	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = file.WriteString("line-2\nline-3\n")
	require.NoError(t, err)
	require.NoError(t, file.Close())

	batch, err = reader.Since(SourceCurrent, tail.NextOffset, tail.Generation, 1024)
	require.NoError(t, err)
	require.Equal(t, []string{"line-2", "line-3"}, batch.Lines)
	require.EqualValues(t, len("line-1\nline-2\nline-3\n"), batch.NextOffset)
	require.EqualValues(t, batch.NextOffset, batch.FileSizeBytes)
	require.False(t, batch.Rotated)
}

func TestReaderSinceRotationBetweenCalls(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lily.log")
	writeLog(t, path, "old-line\n")
	reader := testReader(path)
	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)
	require.EqualValues(t, len("old-line\n"), tail.NextOffset)

	require.NoError(t, os.Rename(path, path+".1"))
	writeLog(t, path, "new-line-1\nnew-line-2\n")

	batch, err := reader.Since(SourceCurrent, tail.NextOffset, tail.Generation, 1024)
	require.NoError(t, err)
	require.True(t, batch.Rotated)
	require.NotEqual(t, tail.Generation, batch.Generation)
	require.Equal(t, []string{"new-line-1", "new-line-2"}, batch.Lines)
	require.EqualValues(t, len("new-line-1\nnew-line-2\n"), batch.NextOffset)
	require.EqualValues(t, len("new-line-1\nnew-line-2\n"), batch.FileSizeBytes)

	// The backup source has its own generation.
	previous, err := reader.Tail(SourcePrevious, 10, 1024)
	require.NoError(t, err)
	require.NotEqual(t, batch.Generation, previous.Generation)
	require.Equal(t, []string{"old-line"}, previous.Lines)
}

func TestReaderSinceShrinkResetsWithNewGeneration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	writeLog(t, path, "aaaa\nbbbb\n")
	reader := testReader(path)
	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)
	offset := tail.NextOffset

	writeLog(t, path, "x\n")
	batch, err := reader.Since(SourceCurrent, offset, tail.Generation, 1024)
	require.NoError(t, err)
	require.True(t, batch.Rotated)
	require.NotEqual(t, tail.Generation, batch.Generation)
	require.Equal(t, []string{"x"}, batch.Lines)
	require.EqualValues(t, 2, batch.NextOffset)
}

func TestReaderSinceConcurrentShrinkConvergesGeneration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	writeLog(t, path, "aaaa\nbbbb\n")
	reader := testReader(path)
	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)
	offset := tail.NextOffset

	writeLog(t, path, "x\n")
	const workers = 8
	results := make([]SinceResult, workers)
	errs := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[i], errs[i] = reader.Since(SourceCurrent, offset, tail.Generation, 1024)
		}()
	}
	close(start)
	wg.Wait()

	for i := range workers {
		require.NoError(t, errs[i])
		require.True(t, results[i].Rotated)
		require.Equal(t, results[0].Generation, results[i].Generation)
		require.Equal(t, []string{"x"}, results[i].Lines)
		require.EqualValues(t, 2, results[i].NextOffset)
	}

	next, err := reader.Since(SourceCurrent, 2, results[0].Generation, 1024)
	require.NoError(t, err)
	require.False(t, next.Rotated)
	require.Equal(t, results[0].Generation, next.Generation)
}

func TestReaderSinceUnknownGenerationRotates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	writeLog(t, path, "first\nsecond\n")
	reader := testReader(path)

	batch, err := reader.Since(SourceCurrent, 6, "stale-generation", 1024)
	require.NoError(t, err)
	require.True(t, batch.Rotated)
	require.NotEmpty(t, batch.Generation)
	require.NotEqual(t, "stale-generation", batch.Generation)
	require.Equal(t, []string{"first", "second"}, batch.Lines)
	require.EqualValues(t, len("first\nsecond\n"), batch.NextOffset)
}

func TestReaderSinceOversizeLineCappedNotDropped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	long := strings.Repeat("y", 100)
	writeLog(t, path, long+"\ntail\n")
	reader := testReader(path)
	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)

	first, err := reader.Since(SourceCurrent, 0, tail.Generation, 10)
	require.NoError(t, err)
	require.Len(t, first.Lines, 1)
	require.Len(t, first.Lines[0], 10)
	require.Equal(t, long[:10], first.Lines[0])
	require.EqualValues(t, 101, first.NextOffset)

	second, err := reader.Since(SourceCurrent, first.NextOffset, tail.Generation, 10)
	require.NoError(t, err)
	require.Equal(t, []string{"tail"}, second.Lines)
	require.EqualValues(t, 106, second.NextOffset)
}

func TestReaderSinceIncompleteOversizeLineWaits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	long := strings.Repeat("z", 20)
	writeLog(t, path, long)
	reader := testReader(path)
	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)

	first, err := reader.Since(SourceCurrent, 0, tail.Generation, 10)
	require.NoError(t, err)
	require.Empty(t, first.Lines)
	require.Zero(t, first.NextOffset)

	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = file.WriteString("\n")
	require.NoError(t, err)
	require.NoError(t, file.Close())

	second, err := reader.Since(SourceCurrent, 0, tail.Generation, 10)
	require.NoError(t, err)
	require.Equal(t, []string{long[:10]}, second.Lines)
	require.EqualValues(t, 21, second.NextOffset)
}

func TestReaderSinceEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	writeLog(t, path, "")
	reader := testReader(path)

	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)
	batch, err := reader.Since(SourceCurrent, 0, tail.Generation, 1024)
	require.NoError(t, err)
	require.NotNil(t, batch.Lines)
	require.Empty(t, batch.Lines)
	require.Zero(t, batch.NextOffset)
	require.False(t, batch.Rotated)
	require.Equal(t, tail.Generation, batch.Generation)
}

func TestReaderRetriesTransientMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	reader := NewReader(path)
	reader.retryWindow = 2 * time.Second
	reader.retryInterval = 5 * time.Millisecond

	// Publish the file atomically so the reader cannot open it between create
	// and write and observe an empty file.
	go func() {
		time.Sleep(30 * time.Millisecond)
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte("late\n"), 0o600); err != nil {
			return
		}
		_ = os.Rename(tmp, path)
	}()

	tail, err := reader.Tail(SourceCurrent, 10, 1024)
	require.NoError(t, err)
	require.Equal(t, []string{"late"}, tail.Lines)
}

func TestReaderMissingFileReturnsNotExist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent", "lily.log")
	reader := testReader(path)

	_, err := reader.Tail(SourceCurrent, 10, 1024)
	require.True(t, errors.Is(err, fs.ErrNotExist))
	_, err = reader.Since(SourceCurrent, 0, "", 1024)
	require.True(t, errors.Is(err, fs.ErrNotExist))
}

func TestReaderInvalidSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	writeLog(t, path, "x\n")
	reader := testReader(path)

	_, err := reader.Stat("nope")
	require.Error(t, err)
	_, err = reader.Tail("nope", 10, 1024)
	require.Error(t, err)
	_, err = reader.Since("nope", 0, "", 1024)
	require.Error(t, err)
}
