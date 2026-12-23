package audio

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDownmix(t *testing.T) {
	tests := []struct {
		name        string
		interleaved []float32
		channels    int
		dstLen      int
		want        []float32
		wantErr     error
	}{
		{
			name:        "mono copy",
			interleaved: []float32{0.25, -0.5, 1},
			channels:    1,
			dstLen:      3,
			want:        []float32{0.25, -0.5, 1},
		},
		{
			name:        "stereo average",
			interleaved: []float32{0.5, -0.5, 1, 0, 0.25, 0.75},
			channels:    2,
			dstLen:      3,
			want:        []float32{0, 0.5, 0.5},
		},
		{
			name:        "three channels",
			interleaved: []float32{0.3, 0.6, 0.9},
			channels:    3,
			dstLen:      1,
			want:        []float32{0.6},
		},
		{
			name:        "four channels interleaved",
			interleaved: []float32{1, 0, -1, 0, 0.5, 0.5, 0.5, 0.5},
			channels:    4,
			dstLen:      2,
			want:        []float32{0, 0.5},
		},
		{
			name:        "empty input",
			interleaved: []float32{},
			channels:    2,
			dstLen:      0,
			want:        []float32{},
		},
		{
			name:        "zero channels",
			interleaved: []float32{1, 2},
			channels:    0,
			dstLen:      0,
			wantErr:     ErrInvalidChannels,
		},
		{
			name:        "negative channels",
			interleaved: []float32{1, 2},
			channels:    -2,
			dstLen:      2,
			wantErr:     ErrInvalidChannels,
		},
		{
			name:        "unaligned samples",
			interleaved: []float32{1, 2, 3},
			channels:    2,
			dstLen:      1,
			wantErr:     ErrUnalignedSamples,
		},
		{
			name:        "destination too short",
			interleaved: []float32{1, 2},
			channels:    2,
			dstLen:      0,
			wantErr:     ErrInvalidBuffer,
		},
		{
			name:        "destination too long",
			interleaved: []float32{1, 2},
			channels:    2,
			dstLen:      2,
			wantErr:     ErrInvalidBuffer,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dst := make([]float32, tc.dstLen)
			err := Downmix(dst, tc.interleaved, tc.channels)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			requireSamples(t, tc.want, dst, 1e-6)
		})
	}
}

func TestDownmixCopiesMono(t *testing.T) {
	src := []float32{0.1, 0.2, 0.3}
	dst := make([]float32, len(src))
	require.NoError(t, Downmix(dst, src, 1))
	dst[0] = 0.9
	assert.Equal(t, float32(0.1), src[0])
}

func TestUpmix(t *testing.T) {
	tests := []struct {
		name     string
		mono     []float32
		channels int
		dstLen   int
		want     []float32
		wantErr  error
	}{
		{
			name:     "mono copy",
			mono:     []float32{0.25, -0.5},
			channels: 1,
			dstLen:   2,
			want:     []float32{0.25, -0.5},
		},
		{
			name:     "stereo duplicate",
			mono:     []float32{0.25, -0.5},
			channels: 2,
			dstLen:   4,
			want:     []float32{0.25, 0.25, -0.5, -0.5},
		},
		{
			name:     "three channels duplicate",
			mono:     []float32{1, -1},
			channels: 3,
			dstLen:   6,
			want:     []float32{1, 1, 1, -1, -1, -1},
		},
		{
			name:     "empty input",
			mono:     []float32{},
			channels: 2,
			dstLen:   0,
			want:     []float32{},
		},
		{
			name:     "zero channels",
			mono:     []float32{1},
			channels: 0,
			dstLen:   0,
			wantErr:  ErrInvalidChannels,
		},
		{
			name:     "negative channels",
			mono:     []float32{1},
			channels: -1,
			dstLen:   1,
			wantErr:  ErrInvalidChannels,
		},
		{
			name:     "destination too short",
			mono:     []float32{1, 2},
			channels: 2,
			dstLen:   3,
			wantErr:  ErrInvalidBuffer,
		},
		{
			name:     "destination too long",
			mono:     []float32{1, 2},
			channels: 2,
			dstLen:   5,
			wantErr:  ErrInvalidBuffer,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dst := make([]float32, tc.dstLen)
			err := Upmix(dst, tc.mono, tc.channels)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			requireSamples(t, tc.want, dst, 1e-6)
		})
	}
}

func TestUpmixDownmixRoundTrip(t *testing.T) {
	mono := []float32{0.1, -0.25, 0.5, 0.9, -1}
	tests := []struct {
		name     string
		channels int
	}{
		{name: "mono", channels: 1},
		{name: "stereo", channels: 2},
		{name: "three channels", channels: 3},
		{name: "four channels", channels: 4},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			interleaved := make([]float32, len(mono)*tc.channels)
			require.NoError(t, Upmix(interleaved, mono, tc.channels))
			got := make([]float32, len(mono))
			require.NoError(t, Downmix(got, interleaved, tc.channels))
			requireSamples(t, mono, got, 1e-6)
		})
	}
}
