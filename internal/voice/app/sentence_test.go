package app

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSentenceSplitterConfigValidate(t *testing.T) {
	require.NoError(t, DefaultSentenceSplitterConfig().Validate())
	require.ErrorIs(t, (SentenceSplitterConfig{}).Validate(), ErrInvalidSentenceSplitConfig)
	require.ErrorIs(t, (SentenceSplitterConfig{SoftLimitRunes: -1}).Validate(), ErrInvalidSentenceSplitConfig)
}

type splitterWrite struct {
	delta string
	want  []string
}

func TestSentenceSplitter(t *testing.T) {
	tests := []struct {
		name      string
		limit     int
		writes    []splitterWrite
		wantFlush []string
	}{
		{
			name:  "below limit accumulates short sentences",
			limit: 20,
			writes: []splitterWrite{
				{delta: "Hi! ", want: nil},
				{delta: "Are you there? ", want: nil},
				{delta: "Yes.", want: []string{"Hi! Are you there? Yes."}},
			},
		},
		{
			name:  "boundary before limit does not emit at buffered length",
			limit: 10,
			writes: []splitterWrite{
				{delta: "One. ", want: nil},
				{delta: "Two. ", want: nil},
				{delta: "Three.", want: []string{"One. Two. Three."}},
			},
		},
		{
			name:      "boundary exactly at limit emits",
			limit:     12,
			writes:    []splitterWrite{{delta: "Hello world!", want: []string{"Hello world!"}}},
			wantFlush: nil,
		},
		{
			name:      "boundary below limit stays buffered",
			limit:     13,
			writes:    []splitterWrite{{delta: "Hello world!", want: nil}},
			wantFlush: []string{"Hello world!"},
		},
		{
			name:      "sentence crossing limit is included whole",
			limit:     10,
			writes:    []splitterWrite{{delta: "Short. A much longer sentence.", want: []string{"Short. A much longer sentence."}}},
			wantFlush: nil,
		},
		{
			name:      "large delta emits multiple phrases and flush tail",
			limit:     5,
			writes:    []splitterWrite{{delta: "Hello! Hi. See you later! Ok.", want: []string{"Hello!", "Hi. See you later!"}}},
			wantFlush: []string{"Ok."},
		},
		{
			name:      "newline boundary",
			limit:     6,
			writes:    []splitterWrite{{delta: "Line one\nLine two", want: []string{"Line one"}}},
			wantFlush: []string{"Line two"},
		},
		{
			name:      "repeated newlines skip empty fragments",
			limit:     2,
			writes:    []splitterWrite{{delta: "A\n\n\nB", want: []string{"A"}}},
			wantFlush: []string{"B"},
		},
		{
			name:      "grouped ellipsis and repeated terminators",
			limit:     4,
			writes:    []splitterWrite{{delta: "Wait... what? Yes.", want: []string{"Wait...", "what?", "Yes."}}},
			wantFlush: nil,
		},
		{
			name:      "closing quotes and brackets stay with sentence",
			limit:     4,
			writes:    []splitterWrite{{delta: `Is it (ready?) "Yes!" Done.`, want: []string{"Is it (ready?)", `"Yes!"`, "Done."}}},
			wantFlush: nil,
		},
		{
			name:      "closing bracket after ellipsis reaches limit",
			limit:     9,
			writes:    []splitterWrite{{delta: "Wait[...] Next.", want: []string{"Wait[...]"}}},
			wantFlush: []string{"Next."},
		},
		{
			name:  "unicode rune counting",
			limit: 8,
			writes: []splitterWrite{
				{delta: "Привет, ", want: nil},
				{delta: "мир! Как дела?", want: []string{"Привет, мир!", "Как дела?"}},
			},
		},
		{
			name:  "boundary-less long fragment has no soft cut",
			limit: 10,
			writes: []splitterWrite{
				{delta: "one, two, three, ", want: nil},
				{delta: "four, five, six, seven, eight, nine, ten", want: nil},
			},
			wantFlush: []string{"one, two, three, four, five, six, seven, eight, nine, ten"},
		},
		{
			name:  "empty and whitespace-only fragments are not emitted",
			limit: 3,
			writes: []splitterWrite{
				{delta: "", want: nil},
				{delta: "   ", want: nil},
				{delta: "\n  ", want: nil},
			},
			wantFlush: nil,
		},
		{
			name:      "flush emits short remainder below limit",
			limit:     20,
			writes:    []splitterWrite{{delta: "Hi there", want: nil}},
			wantFlush: []string{"Hi there"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			splitter, err := NewSentenceSplitter(SentenceSplitterConfig{SoftLimitRunes: tc.limit})
			require.NoError(t, err)
			for i, w := range tc.writes {
				require.Equal(t, w.want, splitter.Write(w.delta), "write %d", i)
			}
			require.Equal(t, tc.wantFlush, splitter.Flush())
			require.Nil(t, splitter.Flush())
		})
	}
}

func TestDefaultSentenceSplitterLimit(t *testing.T) {
	require.Equal(t, 120, DefaultSentenceSplitterConfig().SoftLimitRunes)
}

func TestDefaultSentenceSplitterBuffersShortReply(t *testing.T) {
	splitter, err := NewSentenceSplitter(DefaultSentenceSplitterConfig())
	require.NoError(t, err)
	reply := "Двадцать? Ну ты и льстец! Хотя... приятно, не скрою."
	require.Less(t, len([]rune(reply)), 120)
	var got []string
	for _, r := range reply {
		got = append(got, splitter.Write(string(r))...)
	}
	require.Empty(t, got)
	require.Equal(t, []string{reply}, splitter.Flush())
	require.Nil(t, splitter.Flush())
}

func TestSentenceSplitterEmptyDelta(t *testing.T) {
	splitter, err := NewSentenceSplitter(DefaultSentenceSplitterConfig())
	require.NoError(t, err)
	require.Nil(t, splitter.Write(""))
	require.Nil(t, splitter.Flush())
}

func TestSentenceSplitterStreamRuneByRune(t *testing.T) {
	splitter, err := NewSentenceSplitter(SentenceSplitterConfig{SoftLimitRunes: 1})
	require.NoError(t, err)
	input := "Hi! Ok."
	var got []string
	for _, r := range input {
		got = append(got, splitter.Write(string(r))...)
	}
	got = append(got, splitter.Flush()...)
	require.Equal(t, []string{"Hi!", "Ok."}, got)
}
