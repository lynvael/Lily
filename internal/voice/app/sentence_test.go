package app

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSentenceSplitterConfigValidate(t *testing.T) {
	require.NoError(t, DefaultSentenceSplitterConfig().Validate())
	require.ErrorIs(t, (SentenceSplitterConfig{}).Validate(), ErrInvalidSentenceSplitConfig)
	require.ErrorIs(t, (SentenceSplitterConfig{SoftLimitRunes: -1}).Validate(), ErrInvalidSentenceSplitConfig)
}

func TestSentenceSplitter(t *testing.T) {
	tests := []struct {
		name      string
		limit     int
		deltas    []string
		want      []string
		wantFlush []string
	}{
		{
			name:   "two sentences in one delta",
			limit:  40,
			deltas: []string{"Hello! How are you?"},
			want:   []string{"Hello!", "How are you?"},
		},
		{
			name:   "ellipsis and grouped punctuation",
			limit:  40,
			deltas: []string{"Wait... what? Yes."},
			want:   []string{"Wait...", "what?", "Yes."},
		},
		{
			name:   "closing quote stays with sentence",
			limit:  40,
			deltas: []string{`He said "Hi!" Then left.`},
			want:   []string{`He said "Hi!"`, "Then left."},
		},
		{
			name:   "newline boundary",
			limit:  40,
			deltas: []string{"Line one\nLine two"},
			want:   []string{"Line one"},
			wantFlush: []string{
				"Line two",
			},
		},
		{
			name:   "repeated newlines skip empty fragments",
			limit:  40,
			deltas: []string{"A\n\n\nB"},
			want:   []string{"A"},
			wantFlush: []string{
				"B",
			},
		},
		{
			name:      "whitespace only is not emitted",
			limit:     40,
			deltas:    []string{"   \n  "},
			want:      nil,
			wantFlush: nil,
		},
		{
			name:   "unicode sentence",
			limit:  40,
			deltas: []string{"Привет, мир! Как дела?"},
			want:   []string{"Привет, мир!", "Как дела?"},
		},
		{
			name:      "unicode rune soft limit",
			limit:     7,
			deltas:    []string{"привет", " мир"},
			want:      []string{"привет"},
			wantFlush: []string{"мир"},
		},
		{
			name:   "soft limit comma",
			limit:  10,
			deltas: []string{"abcd,efghij"},
			want:   []string{"abcd,"},
			wantFlush: []string{
				"efghij",
			},
		},
		{
			name:   "soft limit space",
			limit:  10,
			deltas: []string{"hello world"},
			want:   []string{"hello"},
			wantFlush: []string{
				"world",
			},
		},
		{
			name:   "soft limit hard cut without separator",
			limit:  10,
			deltas: []string{"abcdefghijklmnopqrstuvwxyz"},
			want:   []string{"abcdefghij", "klmnopqrst"},
			wantFlush: []string{
				"uvwxyz",
			},
		},
		{
			name:   "closing brackets and quotes stay grouped",
			limit:  40,
			deltas: []string{`Is it (ready?) "Yes!" Done.`},
			want:   []string{"Is it (ready?)", `"Yes!"`, "Done."},
		},
		{
			name:   "official bracket after ellipsis",
			limit:  40,
			deltas: []string{"Wait[...] Next."},
			want:   []string{"Wait[...]", "Next."},
		},
		{
			name:      "soft limit boundary keeps terminator at limit edge",
			limit:     5,
			deltas:    []string{"Hello!"},
			want:      []string{"Hello!"},
			wantFlush: nil,
		},
		{
			name:      "soft limit comma at boundary",
			limit:     5,
			deltas:    []string{"abcd,ef"},
			want:      []string{"abcd,"},
			wantFlush: []string{"ef"},
		},
		{
			name:      "flush remaining after boundary",
			limit:     40,
			deltas:    []string{"First. tail"},
			want:      []string{"First."},
			wantFlush: []string{"tail"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			splitter, err := NewSentenceSplitter(SentenceSplitterConfig{SoftLimitRunes: tc.limit})
			require.NoError(t, err)
			var got []string
			for _, delta := range tc.deltas {
				got = append(got, splitter.Write(delta)...)
			}
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.wantFlush, splitter.Flush())
			require.Nil(t, splitter.Flush())
		})
	}
}

func TestSentenceSplitterEmptyDelta(t *testing.T) {
	splitter, err := NewSentenceSplitter(DefaultSentenceSplitterConfig())
	require.NoError(t, err)
	require.Nil(t, splitter.Write(""))
	require.Nil(t, splitter.Flush())
}

func TestSentenceSplitterFirstPhraseImmediate(t *testing.T) {
	splitter, err := NewSentenceSplitter(DefaultSentenceSplitterConfig())
	require.NoError(t, err)
	require.Equal(t, []string{"Hi!"}, splitter.Write("Hi!"))
	require.Nil(t, splitter.Write(" Still"))
	require.Equal(t, []string{"Still"}, splitter.Flush())
}

func TestSentenceSplitterStreamRuneByRune(t *testing.T) {
	splitter, err := NewSentenceSplitter(DefaultSentenceSplitterConfig())
	require.NoError(t, err)
	input := "Hi! Ok."
	var got []string
	for _, r := range input {
		got = append(got, splitter.Write(string(r))...)
	}
	got = append(got, splitter.Flush()...)
	require.Equal(t, []string{"Hi!", "Ok."}, got)
}

func TestSentenceSplitterLongStreamIsBounded(t *testing.T) {
	splitter, err := NewSentenceSplitter(SentenceSplitterConfig{SoftLimitRunes: 40})
	require.NoError(t, err)
	input := strings.Repeat("abcd ", 200)
	var got []string
	for _, r := range input {
		got = append(got, splitter.Write(string(r))...)
	}
	got = append(got, splitter.Flush()...)
	require.NotEmpty(t, got)
	words := 0
	for _, phrase := range got {
		require.NotEmpty(t, phrase)
		require.LessOrEqual(t, len([]rune(phrase)), 40)
		words += len(strings.Fields(phrase))
	}
	require.Equal(t, 200, words)
}
