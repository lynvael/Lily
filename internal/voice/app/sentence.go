package app

import (
	"fmt"
	"strings"
)

// SentenceSplitterConfig configures phrase splitting for TTS.
type SentenceSplitterConfig struct {
	SoftLimitRunes int
}

// DefaultSentenceSplitterConfig returns the default soft limit.
func DefaultSentenceSplitterConfig() SentenceSplitterConfig {
	return SentenceSplitterConfig{SoftLimitRunes: 120}
}

// Validate checks the configured limit.
func (c SentenceSplitterConfig) Validate() error {
	if c.SoftLimitRunes <= 0 {
		return fmt.Errorf("%w: soft limit must be positive", ErrInvalidSentenceSplitConfig)
	}
	return nil
}

// SentenceSplitter accumulates streamed reply text and yields phrases only once
// the buffered text reaches the soft limit: a phrase ends at the first sentence
// boundary (., !, ?, …, newline) whose end position is at or beyond the limit.
// Text below the limit stays buffered; Flush emits whatever remains. Empty and
// whitespace-only fragments are never returned.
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

// Flush returns all remaining buffered text as one phrase and resets the buffer.
func (s *SentenceSplitter) Flush() []string {
	rest := strings.TrimSpace(string(s.buf))
	s.buf = s.buf[:0]
	if rest == "" {
		return nil
	}
	return []string{rest}
}

func (s *SentenceSplitter) extract() []string {
	var out []string
	for len(s.buf) > 0 {
		end := phraseEnd(s.buf, s.limit)
		if end < 0 {
			break
		}
		fragment := strings.TrimSpace(string(s.buf[:end]))
		s.buf = cloneRunes(s.buf[end:])
		if fragment != "" {
			out = append(out, fragment)
		}
	}
	return out
}

// phraseEnd returns the end index of the first sentence boundary whose end
// position reaches limit, or -1 when no boundary qualifies.
func phraseEnd(buf []rune, limit int) int {
	for i := 0; i < len(buf); i++ {
		r := buf[i]
		if r != '\n' && !isTerminator(r) {
			continue
		}
		end := i + 1
		if r != '\n' {
			for end < len(buf) && (isTerminator(buf[end]) || isClosingRune(buf[end])) {
				end++
			}
		}
		if end >= limit {
			return end
		}
	}
	return -1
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
