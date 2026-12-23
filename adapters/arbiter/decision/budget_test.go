package decision

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		name string
		text string
		want int
	}{
		{name: "empty", text: "", want: 0},
		{name: "one rune", text: "a", want: 1},
		{name: "two runes", text: "ab", want: 1},
		{name: "three runes", text: "abc", want: 2},
		{name: "multibyte runes", text: "\u044f\u044f\u044f", want: 2},
		{name: "longer", text: strings.Repeat("x", 101), want: 51},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, estimateTokens(tc.text))
		})
	}
}

func TestAllocateRuneBudgets(t *testing.T) {
	tests := []struct {
		name       string
		usable     int
		demands    stateRunes
		want       stateRunes
		wantUnused bool
	}{
		{
			name:    "exact shares",
			usable:  1000,
			demands: stateRunes{systemPrompt: 5000, context: 5000, currentReply: 5000, userPhrase: 5000},
			want:    stateRunes{systemPrompt: 150, context: 350, currentReply: 250, userPhrase: 250},
		},
		{
			name:    "floor leftover goes to user phrase first",
			usable:  1001,
			demands: stateRunes{systemPrompt: 5000, context: 5000, currentReply: 5000, userPhrase: 5000},
			want:    stateRunes{systemPrompt: 150, context: 350, currentReply: 250, userPhrase: 251},
		},
		{
			name:    "short user phrase and empty system prompt give leftover to current reply",
			usable:  1000,
			demands: stateRunes{systemPrompt: 0, context: 5000, currentReply: 5000, userPhrase: 20},
			want:    stateRunes{systemPrompt: 0, context: 350, currentReply: 630, userPhrase: 20},
		},
		{
			name:    "leftover moves to context after reply saturates",
			usable:  1000,
			demands: stateRunes{systemPrompt: 0, context: 5000, currentReply: 30, userPhrase: 10},
			want:    stateRunes{systemPrompt: 0, context: 960, currentReply: 30, userPhrase: 10},
		},
		{
			name:    "system prompt is filled last",
			usable:  1000,
			demands: stateRunes{systemPrompt: 5000, context: 10, currentReply: 10, userPhrase: 10},
			want:    stateRunes{systemPrompt: 970, context: 10, currentReply: 10, userPhrase: 10},
		},
		{
			name:       "all short demands leave budget unused",
			usable:     1000,
			demands:    stateRunes{systemPrompt: 10, context: 10, currentReply: 10, userPhrase: 10},
			want:       stateRunes{systemPrompt: 10, context: 10, currentReply: 10, userPhrase: 10},
			wantUnused: true,
		},
		{
			name:    "tiny budget goes to user phrase",
			usable:  2,
			demands: stateRunes{systemPrompt: 10, context: 10, currentReply: 10, userPhrase: 10},
			want:    stateRunes{userPhrase: 2},
		},
		{
			name:    "zero usable",
			usable:  0,
			demands: stateRunes{systemPrompt: 10, context: 10, currentReply: 10, userPhrase: 10},
			want:    stateRunes{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := allocateRuneBudgets(tc.usable, tc.demands)
			require.Equal(t, tc.want, got)
			total := got.systemPrompt + got.context + got.currentReply + got.userPhrase
			require.LessOrEqual(t, total, tc.usable)
			if tc.wantUnused {
				require.Less(t, total, tc.usable)
			}
		})
	}
}

func TestTruncateRunes(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		limit int
		head  string
		tail  string
	}{
		{name: "empty", text: "", limit: 5, head: "", tail: ""},
		{name: "zero limit", text: "hello", limit: 0, head: "", tail: ""},
		{name: "negative limit", text: "hello", limit: -1, head: "", tail: ""},
		{name: "fits", text: "hello", limit: 5, head: "hello", tail: "hello"},
		{name: "ascii head and tail", text: "hello", limit: 3, head: "hel", tail: "llo"},
		{
			name:  "utf8 head and tail",
			text:  "\u043f\u0440\u0438\u0432\u0435\u0442",
			limit: 3,
			head:  "\u043f\u0440\u0438",
			tail:  "\u0432\u0435\u0442",
		},
		{
			name:  "utf8 limit one",
			text:  "\u044f\u044f\u044f",
			limit: 1,
			head:  "\u044f",
			tail:  "\u044f",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			head := truncateHeadRunes(tc.text, tc.limit)
			tail := truncateTailRunes(tc.text, tc.limit)
			require.Equal(t, tc.head, head)
			require.Equal(t, tc.tail, tail)
			require.True(t, utf8.ValidString(head))
			require.True(t, utf8.ValidString(tail))
		})
	}
}

func TestTruncateContextTail(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		limit int
		want  string
	}{
		{name: "empty", text: "", limit: 5, want: ""},
		{name: "fits", text: "a\nb\nc", limit: 5, want: "a\nb\nc"},
		{name: "drops whole oldest lines", text: "old1\nold2\nnewest", limit: 11, want: "old2\nnewest"},
		{name: "does not partially fill from older line", text: "old1\nold2\nnewest", limit: 10, want: "newest"},
		{name: "newest line longer than limit keeps tail", text: "old\nabcdefghij", limit: 4, want: "ghij"},
		{
			name:  "utf8 lines",
			text:  "\u0441\u0442\u0430\u0440\u043e\u0435\n\u043d\u043e\u0432\u043e\u0435",
			limit: 10,
			want:  "\u043d\u043e\u0432\u043e\u0435",
		},
		{
			name:  "utf8 newest line tail",
			text:  "old\n\u043f\u0440\u0438\u0432\u0435\u0442",
			limit: 3,
			want:  "\u0432\u0435\u0442",
		},
		{name: "zero limit", text: "a\nb", limit: 0, want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := truncateContextTail(tc.text, tc.limit)
			require.Equal(t, tc.want, got)
			require.LessOrEqual(t, utf8.RuneCountInString(got), tc.limit)
			require.True(t, utf8.ValidString(got))
		})
	}
}

func TestTrimStateToWindow(t *testing.T) {
	t.Run("instructions too large", func(t *testing.T) {
		_, err := trimStateToWindow(1024, strings.Repeat("x", 1300), stateInputs{userPhrase: "go"})
		require.ErrorIs(t, err, ErrInvalidConfig)
		require.Contains(t, err.Error(), "context window")
		require.Contains(t, err.Error(), "instructions")
	})

	t.Run("exact shares and leftover to user phrase", func(t *testing.T) {
		in := stateInputs{
			systemPrompt: "SYS-HEAD:" + strings.Repeat("\u044f", 5000),
			context:      strings.Repeat("\u043a", 5000) + "CONTEXT-END",
			currentReply: "REPLY-START" + strings.Repeat("\u0440", 5000) + "REPLY-END",
			userPhrase:   "PHRASE-START" + strings.Repeat("\u0443", 5000) + "PHRASE-END",
		}
		got, err := trimStateToWindow(1024, "rule", in)
		require.NoError(t, err)
		require.Len(t, []rune(got.systemPrompt), 191)
		require.True(t, strings.HasPrefix(got.systemPrompt, "SYS-HEAD:"))
		require.Len(t, []rune(got.context), 446)
		require.True(t, strings.HasSuffix(got.context, "CONTEXT-END"))
		require.Len(t, []rune(got.currentReply), 319)
		require.True(t, strings.HasSuffix(got.currentReply, "REPLY-END"))
		require.False(t, strings.HasPrefix(got.currentReply, "REPLY-START"))
		require.Len(t, []rune(got.userPhrase), 320)
		require.True(t, strings.HasPrefix(got.userPhrase, "PHRASE-START"))
		require.False(t, strings.HasSuffix(got.userPhrase, "PHRASE-END"))
		total := utf8.RuneCountInString(got.systemPrompt) +
			utf8.RuneCountInString(got.context) +
			utf8.RuneCountInString(got.currentReply) +
			utf8.RuneCountInString(got.userPhrase)
		require.Equal(t, 1276, total)
	})
}
