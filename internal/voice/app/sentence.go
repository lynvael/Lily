package app

import (
	"fmt"
	"strings"
	"unicode"
)

// SentenceSplitterConfig configures phrase splitting for TTS.
type SentenceSplitterConfig struct {
	SoftLimitRunes int
}

// DefaultSentenceSplitterConfig returns the default soft limit.
func DefaultSentenceSplitterConfig() SentenceSplitterConfig {
	return SentenceSplitterConfig{SoftLimitRunes: 40}
}

// Validate checks the configured limit.
func (c SentenceSplitterConfig) Validate() error {
	if c.SoftLimitRunes <= 0 {
		return fmt.Errorf("%w: soft limit must be positive", ErrInvalidSentenceSplitConfig)
	}
	return nil
}

// SentenceSplitter accumulates streamed reply text and yields phrases at
// sentence boundaries (., !, ?, …, newline) or at comma/space once a fragment
// reaches the soft limit. Empty and whitespace-only fragments are never
// returned.
type SentenceSplitter struct {
	limit int
	buf   []rune
}

// NewSentenceSplitter builds a splitter with the given configuration.
func NewSentenceSplitter(cfg SentenceSplitterConfig) (*SentenceSplitter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &SentenceSplitter{limit: cfg.SoftLimitRunes}, nil
}

// Write appends a streamed delta and returns every phrase completed so far.
func (s *SentenceSplitter) Write(delta string) []string {
	if delta == "" {
		return nil
	}
	s.buf = append(s.buf, []rune(delta)...)
	return s.extract()
}

// Flush returns any remaining buffered text as a phrase and resets the buffer.
func (s *SentenceSplitter) Flush() []string {
	out := s.extract()
	rest := strings.TrimSpace(string(s.buf))
	s.buf = s.buf[:0]
	if rest != "" {
		out = append(out, rest)
	}
	return out
}

func (s *SentenceSplitter) extract() []string {
	var out []string
	for len(s.buf) > 0 {
		boundary := firstBoundary(s.buf)
		if boundary >= 0 && (len(s.buf) < s.limit || boundary <= s.limit) {
			end := boundary + 1
			if s.buf[boundary] != '\n' {
				for end < len(s.buf) && (isTerminator(s.buf[end]) || isClosingRune(s.buf[end])) {
					end++
				}
			}
			fragment := strings.TrimSpace(string(s.buf[:end]))
			s.buf = cloneRunes(s.buf[end:])
			if fragment != "" {
				out = append(out, fragment)
			}
			continue
		}
		if len(s.buf) < s.limit {
			break
		}
		cut := softCut(s.buf, s.limit)
		fragment := strings.TrimSpace(string(s.buf[:cut]))
		s.buf = cloneRunes(s.buf[cut:])
		if fragment != "" {
			out = append(out, fragment)
		}
	}
	return out
}

func firstBoundary(buf []rune) int {
	for i, r := range buf {
		if isTerminator(r) || r == '\n' {
			return i
		}
	}
	return -1
}

func softCut(buf []rune, limit int) int {
	if limit > len(buf) {
		limit = len(buf)
	}
	for i := limit - 1; i > 0; i-- {
		if buf[i] == ',' || unicode.IsSpace(buf[i]) {
			return i + 1
		}
	}
	return limit
}

func cloneRunes(src []rune) []rune {
	if len(src) == 0 {
		return nil
	}
	dst := make([]rune, len(src))
	copy(dst, src)
	return dst
}

func isTerminator(r rune) bool {
	switch r {
	case '.', '!', '?', '…':
		return true
	default:
		return false
	}
}

func isClosingRune(r rune) bool {
	switch r {
	case '"', '\'', ')', ']', '}', '»', '”', '’':
		return true
	default:
		return false
	}
}
