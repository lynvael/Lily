package audio_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
)

func TestPlaybackConverterStreamingMatchesToPlayback(t *testing.T) {
	samples := []float32{0.25, -0.5, 0.75, 0, -0.25, 0.5, 0.125, -0.125}
	tests := []struct {
		name     string
		inRate   int
		outRate  int
		channels int
		splits   []int
	}{
		{name: "24k to 48k stereo single chunk", inRate: 24000, outRate: 48000, channels: 2, splits: []int{len(samples)}},
		{name: "24k to 48k stereo chunks", inRate: 24000, outRate: 48000, channels: 2, splits: []int{1, 3, 2, 2}},
		{name: "24k to 48k mono", inRate: 24000, outRate: 48000, channels: 1, splits: []int{2, 2, 2, 2}},
		{name: "24k to 44.1k stereo", inRate: 24000, outRate: 44100, channels: 2, splits: []int{3, 5}},
		{name: "48k to 16k stereo", inRate: 48000, outRate: 16000, channels: 2, splits: []int{1, 2, 3, 2}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			converter, err := audio.NewPlaybackConverter(tc.inRate, tc.outRate, tc.channels)
			require.NoError(t, err)

			var got []float32
			var err2 error
			offset := 0
			for _, size := range tc.splits {
				if offset+size > len(samples) {
					size = len(samples) - offset
				}
				got, err2 = converter.Process(got, samples[offset:offset+size])
				require.NoError(t, err2)
				offset += size
			}
			if offset < len(samples) {
				got, err2 = converter.Process(got, samples[offset:])
				require.NoError(t, err2)
			}
			got, err2 = converter.Flush(got)
			require.NoError(t, err2)

			want, err := audio.ToPlayback(samples, tc.inRate, tc.outRate, tc.channels)
			require.NoError(t, err)
			require.Len(t, got, len(want))
			for i := range want {
				require.InDelta(t, want[i], got[i], 1e-6, "sample %d", i)
			}
		})
	}
}

func TestPlaybackConverterStereoUpmix(t *testing.T) {
	converter, err := audio.NewPlaybackConverter(24000, 48000, 2)
	require.NoError(t, err)

	got, err := converter.Process(nil, []float32{0.5, -0.25})
	require.NoError(t, err)
	got, err = converter.Flush(got)
	require.NoError(t, err)

	want, err := audio.ToPlayback([]float32{0.5, -0.25}, 24000, 48000, 2)
	require.NoError(t, err)
	require.Equal(t, want, got)
	for i := 0; i < len(got); i += 2 {
		require.Equal(t, got[i], got[i+1])
	}
}

func TestPlaybackConverterAppendsToDst(t *testing.T) {
	converter, err := audio.NewPlaybackConverter(24000, 48000, 2)
	require.NoError(t, err)

	prefix := []float32{0.125}
	got, err := converter.Process(append([]float32(nil), prefix...), []float32{0.5})
	require.NoError(t, err)
	got, err = converter.Flush(got)
	require.NoError(t, err)

	wantChunk, err := audio.ToPlayback([]float32{0.5}, 24000, 48000, 2)
	require.NoError(t, err)
	require.Equal(t, append(prefix, wantChunk...), got)
}

func TestPlaybackConverterValidation(t *testing.T) {
	tests := []struct {
		name     string
		inRate   int
		outRate  int
		channels int
		wantErr  error
	}{
		{name: "channels zero", inRate: 24000, outRate: 48000, channels: 0, wantErr: audio.ErrInvalidChannels},
		{name: "in rate too low", inRate: 100, outRate: 48000, channels: 2, wantErr: audio.ErrInvalidSampleRate},
		{name: "out rate too high", inRate: 24000, outRate: 500000, channels: 2, wantErr: audio.ErrInvalidSampleRate},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			converter, err := audio.NewPlaybackConverter(tc.inRate, tc.outRate, tc.channels)
			require.ErrorIs(t, err, tc.wantErr)
			require.Nil(t, converter)
		})
	}
}

func TestPlaybackConverterReusedDstNoAllocs(t *testing.T) {
	converter, err := audio.NewPlaybackConverter(24000, 48000, 2)
	require.NoError(t, err)
	mono := []float32{0.25, -0.5, 0.75, 0}
	buf, err := converter.Process(make([]float32, 0, 32), mono)
	require.NoError(t, err)

	allocs := testing.AllocsPerRun(100, func() {
		var processErr error
		buf, processErr = converter.Process(buf[:0], mono)
		if processErr != nil {
			panic(processErr)
		}
	})
	require.Zero(t, allocs)
}

func TestPlaybackConverterEmptyChunk(t *testing.T) {
	converter, err := audio.NewPlaybackConverter(24000, 48000, 2)
	require.NoError(t, err)
	got, err := converter.Process(nil, nil)
	require.NoError(t, err)
	require.Empty(t, got)
	got, err = converter.Flush(got)
	require.NoError(t, err)
	require.Empty(t, got)
}
