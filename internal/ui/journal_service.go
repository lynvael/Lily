package ui

import "fmt"

const (
	journalSourceCurrent  = "current"
	journalSourcePrevious = "previous"

	// Bounds mirror platform/logging's reader limits; the reader enforces them
	// again defensively.
	journalDefaultTailLines  = 1000
	journalMaxTailLines      = 5000
	journalDefaultTailBytes  = int64(1 << 20)
	journalMaxTailBytes      = int64(1 << 20)
	journalDefaultSinceBytes = int64(256 << 10)
	journalMaxSinceBytes     = int64(1 << 20)
)

// JournalBackend is the journal backend consumed by JournalService.
type JournalBackend interface {
	OpenJournal(bounds *JournalBounds) error
	GetJournalInfo() (JournalInfo, error)
	ReadJournalTail(req JournalTailRequest) (JournalTail, error)
	ReadJournalSince(req JournalSinceRequest) (JournalBatch, error)
	SetRecordingLevel(level string) (RecordingLevelResult, error)
	OpenJournalLocation(source string) error
}

// JournalService binds the log journal window and recording level to the
// frontend.
type JournalService struct {
	backend JournalBackend
}

func NewJournalService(backend JournalBackend) *JournalService {
	return &JournalService{backend: backend}
}

// OpenJournal opens the journal window or focuses it when already open.
func (s *JournalService) OpenJournal(bounds *JournalBounds) error {
	if err := s.backend.OpenJournal(bounds); err != nil {
		return fmt.Errorf("ui: open journal: %w", err)
	}
	return nil
}

// GetJournalInfo returns log file metadata and the recording level state.
func (s *JournalService) GetJournalInfo() (JournalInfo, error) {
	info, err := s.backend.GetJournalInfo()
	if err != nil {
		return JournalInfo{}, fmt.Errorf("ui: get journal info: %w", err)
	}
	return info, nil
}

// ReadJournalTail returns the last lines of a log source.
func (s *JournalService) ReadJournalTail(req JournalTailRequest) (JournalTail, error) {
	source, err := normalizeJournalSource(req.Source)
	if err != nil {
		return JournalTail{}, fmt.Errorf("ui: read journal tail: %w", err)
	}
	req.Source = source
	req.MaxLines = normalizeTailLines(req.MaxLines)
	req.MaxBytes = normalizeTailBytes(req.MaxBytes)

	tail, err := s.backend.ReadJournalTail(req)
	if err != nil {
		return JournalTail{}, fmt.Errorf("ui: read journal tail: %w", err)
	}
	if tail.Lines == nil {
		tail.Lines = []string{}
	}
	return tail, nil
}

// ReadJournalSince returns complete lines appended after an offset.
func (s *JournalService) ReadJournalSince(req JournalSinceRequest) (JournalBatch, error) {
	source, err := normalizeJournalSource(req.Source)
	if err != nil {
		return JournalBatch{}, fmt.Errorf("ui: read journal since: %w", err)
	}
	req.Source = source
	if req.OffsetBytes < 0 {
		req.OffsetBytes = 0
	}
	req.MaxBytes = normalizeSinceBytes(req.MaxBytes)

	batch, err := s.backend.ReadJournalSince(req)
	if err != nil {
		return JournalBatch{}, fmt.Errorf("ui: read journal since: %w", err)
	}
	if batch.Lines == nil {
		batch.Lines = []string{}
	}
	return batch, nil
}

// SetRecordingLevel persists and applies a new recording level live.
func (s *JournalService) SetRecordingLevel(level string) (RecordingLevelResult, error) {
	result, err := s.backend.SetRecordingLevel(level)
	if err != nil {
		return RecordingLevelResult{}, fmt.Errorf("ui: set recording level: %w", err)
	}
	return result, nil
}

// OpenJournalLocation reveals a log file in the OS file manager.
func (s *JournalService) OpenJournalLocation(source string) error {
	normalized, err := normalizeJournalSource(source)
	if err != nil {
		return fmt.Errorf("ui: open journal location: %w", err)
	}
	if err := s.backend.OpenJournalLocation(normalized); err != nil {
		return fmt.Errorf("ui: open journal location: %w", err)
	}
	return nil
}

func normalizeJournalSource(source string) (string, error) {
	switch source {
	case journalSourceCurrent, journalSourcePrevious:
		return source, nil
	default:
		return "", fmt.Errorf("invalid source %q (want current or previous)", source)
	}
}

func normalizeTailLines(maxLines int) int {
	if maxLines <= 0 {
		return journalDefaultTailLines
	}
	if maxLines > journalMaxTailLines {
		return journalMaxTailLines
	}
	return maxLines
}

func normalizeTailBytes(maxBytes int64) int64 {
	if maxBytes <= 0 {
		return journalDefaultTailBytes
	}
	if maxBytes > journalMaxTailBytes {
		return journalMaxTailBytes
	}
	return maxBytes
}

func normalizeSinceBytes(maxBytes int64) int64 {
	if maxBytes <= 0 {
		return journalDefaultSinceBytes
	}
	if maxBytes > journalMaxSinceBytes {
		return journalMaxSinceBytes
	}
	return maxBytes
}
