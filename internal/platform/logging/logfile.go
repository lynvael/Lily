package logging

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Source identifies which log file a reader operation targets.
const (
	SourceCurrent  = "current"
	SourcePrevious = "previous"
)

// Reader bounds. Tail keeps the newest complete lines within both caps; an
// oversized newest line is capped rather than dropped. Since reads at most
// MaxSinceBytes per call.
const (
	DefaultTailLines  = 1000
	MaxTailLines      = 5000
	DefaultTailBytes  = 1 << 20
	MaxTailBytes      = 1 << 20
	DefaultSinceBytes = 256 << 10
	MaxSinceBytes     = 1 << 20
)

const (
	readerRetryWindow   = 2 * time.Second
	readerRetryInterval = 25 * time.Millisecond
	tailScanSlack       = 1 << 20
	scanChunkSize       = 64 << 10
)

// FileStat reports whether a log source exists and its size; an existing empty
// file is distinct from a missing one.
type FileStat struct {
	Path   string
	Exists bool
	Size   int64
}

// TailResult is the last complete lines of a source plus the offset of the
// next unread byte.
type TailResult struct {
	Generation    string
	FileSizeBytes int64
	Truncated     bool
	Lines         []string
	NextOffset    int64
}

// SinceResult is an incremental read from a byte offset.
type SinceResult struct {
	Generation    string
	FileSizeBytes int64
	Lines         []string
	NextOffset    int64
	Rotated       bool
}

type generationEntry struct {
	token string
	info  os.FileInfo
}

// Reader reads the active log file and its .1 backup. It opens, reads and
// closes per call and keeps no file handles between calls; only the file
// identity behind each generation token is remembered in memory.
type Reader struct {
	path          string
	backupPath    string
	retryWindow   time.Duration
	retryInterval time.Duration

	salt string

	mu          sync.Mutex
	generations map[string]generationEntry
	seq         uint64
}

// NewReader returns a reader for path and its .1 backup.
func NewReader(path string) *Reader {
	saltBytes := make([]byte, 4)
	if _, err := rand.Read(saltBytes); err != nil {
		saltBytes = []byte(strconv.FormatInt(time.Now().UnixNano(), 16))
	}
	return &Reader{
		path:          path,
		backupPath:    path + ".1",
		retryWindow:   readerRetryWindow,
		retryInterval: readerRetryInterval,
		salt:          hex.EncodeToString(saltBytes),
		generations:   map[string]generationEntry{},
	}
}

// LogPath returns the active log file path.
func (r *Reader) LogPath() string { return r.path }

// BackupPath returns the rotated backup path.
func (r *Reader) BackupPath() string { return r.backupPath }

// Path resolves a source name to its file path.
func (r *Reader) Path(source string) (string, error) {
	switch source {
	case SourceCurrent:
		return r.path, nil
	case SourcePrevious:
		return r.backupPath, nil
	default:
		return "", fmt.Errorf("logging: unknown log source %q", source)
	}
}

// Stat reports existence and size for a source; a missing file is not an
// error.
func (r *Reader) Stat(source string) (FileStat, error) {
	path, err := r.Path(source)
	if err != nil {
		return FileStat{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return FileStat{Path: path}, nil
		}
		return FileStat{}, fmt.Errorf("logging: stat %s: %w", path, err)
	}
	return FileStat{Path: path, Exists: true, Size: info.Size()}, nil
}

// Tail returns the newest complete lines of source. Current reads stop at the
// last newline so a torn trailing line stays unread; previous (the rotated
// backup) is a snapshot and includes a final unterminated line. NextOffset is
// the byte offset after the returned lines (data end).
func (r *Reader) Tail(source string, maxLines int, maxBytes int64) (TailResult, error) {
	path, err := r.Path(source)
	if err != nil {
		return TailResult{}, err
	}
	maxLines, maxBytes = normalizeTailLimits(maxLines, maxBytes)

	file, err := r.openRetry(path)
	if err != nil {
		return TailResult{}, err
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return TailResult{}, fmt.Errorf("logging: stat %s: %w", path, err)
	}
	size := info.Size()
	generation := r.identify(source, info)
	result := TailResult{
		Generation:    generation,
		FileSizeBytes: size,
		Lines:         []string{},
	}
	if size == 0 {
		return result, nil
	}

	includeTrailing := source == SourcePrevious
	dataEnd := size
	if !includeTrailing {
		dataEnd, err = lastLineBoundary(file, size)
		if err != nil {
			return TailResult{}, fmt.Errorf("logging: read %s: %w", path, err)
		}
		if dataEnd == 0 {
			return result, nil
		}
	}

	lines, truncated, err := readTailLines(file, dataEnd, maxLines, maxBytes)
	if err != nil {
		return TailResult{}, fmt.Errorf("logging: read %s: %w", path, err)
	}
	result.Lines = lines
	result.Truncated = truncated
	result.NextOffset = dataEnd
	return result, nil
}

// Since returns complete lines starting at offset, at most maxBytes of file
// data per call. A trailing unterminated line stays unread at NextOffset. The
// result is Rotated with offset reset and a new generation when the file
// identity differs from generation or the file shrank below offset.
func (r *Reader) Since(
	source string,
	offset int64,
	generation string,
	maxBytes int64,
) (SinceResult, error) {
	path, err := r.Path(source)
	if err != nil {
		return SinceResult{}, err
	}
	maxBytes = normalizeSinceBytes(maxBytes)

	file, err := r.openRetry(path)
	if err != nil {
		return SinceResult{}, err
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return SinceResult{}, fmt.Errorf("logging: stat %s: %w", path, err)
	}
	size := info.Size()
	currentGeneration := r.identify(source, info)

	if offset < 0 {
		offset = 0
	}
	rotated := (generation != "" && generation != currentGeneration) ||
		(generation == "" && offset > 0) ||
		offset > size
	if rotated {
		if generation != "" && generation == currentGeneration {
			currentGeneration = r.forceNewGeneration(source, generation, size, info)
		}
		offset = 0
	}

	result := SinceResult{
		Generation:    currentGeneration,
		FileSizeBytes: size,
		Lines:         []string{},
		NextOffset:    offset,
		Rotated:       rotated,
	}
	if offset >= size {
		return result, nil
	}

	limit := size - offset
	if limit > maxBytes {
		limit = maxBytes
	}
	buf := make([]byte, limit)
	n, readErr := file.ReadAt(buf, offset)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return SinceResult{}, fmt.Errorf("logging: read %s: %w", path, readErr)
	}
	buf = buf[:n]
	if len(buf) == 0 {
		return result, nil
	}

	if idx := bytes.LastIndexByte(buf, '\n'); idx >= 0 {
		result.Lines = splitLines(buf[:idx])
		result.NextOffset = offset + int64(idx) + 1
		return result, nil
	}

	// No newline in the chunk: either the trailing line is incomplete or one
	// line exceeds maxBytes. Look ahead for its terminator so an oversized
	// line is capped and kept instead of blocking the stream.
	newlineAt, found, err := findNextNewline(file, offset+int64(n), size)
	if err != nil {
		return SinceResult{}, fmt.Errorf("logging: read %s: %w", path, err)
	}
	if !found {
		return result, nil
	}
	result.Lines = []string{string(buf)}
	result.NextOffset = newlineAt + 1
	return result, nil
}

func normalizeTailLimits(maxLines int, maxBytes int64) (int, int64) {
	if maxLines <= 0 {
		maxLines = DefaultTailLines
	}
	if maxLines > MaxTailLines {
		maxLines = MaxTailLines
	}
	if maxBytes <= 0 {
		maxBytes = DefaultTailBytes
	}
	if maxBytes > MaxTailBytes {
		maxBytes = MaxTailBytes
	}
	return maxLines, maxBytes
}

func normalizeSinceBytes(maxBytes int64) int64 {
	if maxBytes <= 0 {
		return DefaultSinceBytes
	}
	if maxBytes > MaxSinceBytes {
		return MaxSinceBytes
	}
	return maxBytes
}

func (r *Reader) openRetry(path string) (*os.File, error) {
	deadline := time.Now().Add(r.retryWindow)
	for {
		file, err := os.Open(path)
		if err == nil {
			return file, nil
		}
		if r.retryWindow <= 0 || !isTransientOpenError(err) || !time.Now().Before(deadline) {
			return nil, fmt.Errorf("logging: open %s: %w", path, err)
		}
		time.Sleep(r.retryInterval)
	}
}

func isTransientOpenError(err error) bool {
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(32)) {
		return true
	}
	return false
}

func (r *Reader) identify(source string, info os.FileInfo) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if entry, ok := r.generations[source]; ok && os.SameFile(info, entry.info) {
		return entry.token
	}
	return r.nextGenerationLocked(source, info)
}

func (r *Reader) forceNewGeneration(
	source string,
	previous string,
	size int64,
	info os.FileInfo,
) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Deterministic for a given previous token and shrunk size so concurrent
	// callers observing the same shrink converge on one generation token.
	token := previous + "-s" + strconv.FormatInt(size, 10)
	if entry, ok := r.generations[source]; ok && entry.token == token && os.SameFile(info, entry.info) {
		return entry.token
	}
	r.generations[source] = generationEntry{token: token, info: info}
	return token
}

func (r *Reader) nextGenerationLocked(source string, info os.FileInfo) string {
	r.seq++
	token := r.salt + "-" + strconv.FormatUint(r.seq, 36)
	r.generations[source] = generationEntry{token: token, info: info}
	return token
}

// lastLineBoundary returns the offset just after the last newline in
// [0,size), or 0 when the file has no newline.
func lastLineBoundary(file *os.File, size int64) (int64, error) {
	pos := size
	buf := make([]byte, scanChunkSize)
	for pos > 0 {
		start := pos - scanChunkSize
		if start < 0 {
			start = 0
		}
		n := int(pos - start)
		read, err := file.ReadAt(buf[:n], start)
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		if idx := bytes.LastIndexByte(buf[:read], '\n'); idx >= 0 {
			return start + int64(idx) + 1, nil
		}
		pos = start
	}
	return 0, nil
}

func findNextNewline(file *os.File, start, size int64) (int64, bool, error) {
	pos := start
	buf := make([]byte, scanChunkSize)
	for pos < size {
		n := size - pos
		if n > scanChunkSize {
			n = scanChunkSize
		}
		read, err := file.ReadAt(buf[:n], pos)
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, false, err
		}
		if idx := bytes.IndexByte(buf[:read], '\n'); idx >= 0 {
			return pos + int64(idx), true, nil
		}
		if read == 0 {
			break
		}
		pos += int64(read)
	}
	return 0, false, nil
}

func readTailLines(
	file *os.File,
	dataEnd int64,
	maxLines int,
	maxBytes int64,
) ([]string, bool, error) {
	readStart := dataEnd - (maxBytes + tailScanSlack)
	if readStart < 0 {
		readStart = 0
	}
	length := dataEnd - readStart
	buf := make([]byte, length)
	if _, err := io.ReadFull(io.NewSectionReader(file, readStart, length), buf); err != nil {
		return nil, false, err
	}

	text := string(buf)
	hasTrailingNewline := strings.HasSuffix(text, "\n")
	if hasTrailingNewline {
		text = strings.TrimSuffix(text, "\n")
	}
	partialStart := readStart > 0
	segments := strings.Split(text, "\n")
	if partialStart && len(segments) > 0 {
		segments = segments[1:]
	}
	if partialStart && len(segments) == 0 {
		// The tail window falls inside one huge line. Read the line's first
		// maxBytes so the cap direction matches the normal branch and Since.
		contentEnd := dataEnd
		if hasTrailingNewline {
			contentEnd--
		}
		lineStart, err := lastLineBoundary(file, contentEnd)
		if err != nil {
			return nil, false, err
		}
		lineBytes := contentEnd - lineStart
		if lineBytes <= 0 {
			return []string{}, true, nil
		}
		readLen := maxBytes
		if lineBytes < readLen {
			readLen = lineBytes
		}
		fragment := make([]byte, readLen)
		if _, err := io.ReadFull(io.NewSectionReader(file, lineStart, readLen), fragment); err != nil {
			return nil, false, err
		}
		return []string{string(fragment)}, true, nil
	}

	lines := make([]string, 0, min(len(segments), maxLines))
	budget := maxBytes
	remaining := len(segments)
	omitted := false
	for remaining > 0 && len(lines) < maxLines {
		line := strings.TrimSuffix(segments[remaining-1], "\r")
		lineLen := int64(len(line))
		if lineLen > budget {
			if len(lines) == 0 {
				lines = append(lines, line[:budget])
			}
			remaining--
			omitted = true
			break
		}
		lines = append(lines, line)
		budget -= lineLen
		remaining--
		if budget == 0 {
			break
		}
	}
	truncated := remaining > 0 || partialStart || omitted

	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	return lines, truncated, nil
}

func splitLines(raw []byte) []string {
	parts := strings.Split(string(raw), "\n")
	lines := make([]string, 0, len(parts))
	for _, part := range parts {
		lines = append(lines, strings.TrimSuffix(part, "\r"))
	}
	return lines
}
