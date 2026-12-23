package audio

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type wavChunk struct {
	id   string
	body []byte
}

type wavSpec struct {
	formatTag  uint16
	channels   uint16
	sampleRate uint32
	bits       uint16
	blockAlign uint16
	byteRate   uint32
	fmtSize    uint32
	data       []byte
	beforeFmt  []wavChunk
	afterFmt   []wavChunk
	afterData  []wavChunk
	dataFirst  bool
	noFmt      bool
	noData     bool
}

func testFmtBody(formatTag, channels, bits uint16, sampleRate uint32) []byte {
	blockAlign := channels * bits / 8
	body := make([]byte, 0, wavFmtSize)
	body = binary.LittleEndian.AppendUint16(body, formatTag)
	body = binary.LittleEndian.AppendUint16(body, channels)
	body = binary.LittleEndian.AppendUint32(body, sampleRate)
	body = binary.LittleEndian.AppendUint32(body, sampleRate*uint32(blockAlign))
	body = binary.LittleEndian.AppendUint16(body, blockAlign)
	body = binary.LittleEndian.AppendUint16(body, bits)
	return body
}

func buildTestWAV(spec wavSpec) []byte {
	if spec.formatTag == 0 {
		spec.formatTag = wavFormatPCM
	}
	if spec.bits == 0 {
		spec.bits = 16
	}
	if spec.fmtSize == 0 {
		spec.fmtSize = wavFmtSize
	}
	blockAlign := spec.blockAlign
	if blockAlign == 0 {
		blockAlign = spec.channels * spec.bits / 8
	}
	byteRate := spec.byteRate
	if byteRate == 0 {
		byteRate = spec.sampleRate * uint32(blockAlign)
	}

	var body []byte
	for _, c := range spec.beforeFmt {
		body = appendTestChunk(body, c)
	}
	if spec.dataFirst && !spec.noData {
		body = appendTestChunk(body, wavChunk{id: "data", body: spec.data})
	}
	if !spec.noFmt {
		fmtBody := make([]byte, 0, max(wavFmtSize, int(spec.fmtSize)))
		fmtBody = binary.LittleEndian.AppendUint16(fmtBody, spec.formatTag)
		fmtBody = binary.LittleEndian.AppendUint16(fmtBody, spec.channels)
		fmtBody = binary.LittleEndian.AppendUint32(fmtBody, spec.sampleRate)
		fmtBody = binary.LittleEndian.AppendUint32(fmtBody, byteRate)
		fmtBody = binary.LittleEndian.AppendUint16(fmtBody, blockAlign)
		fmtBody = binary.LittleEndian.AppendUint16(fmtBody, spec.bits)
		if int(spec.fmtSize) < len(fmtBody) {
			fmtBody = fmtBody[:spec.fmtSize]
		} else {
			fmtBody = append(fmtBody, make([]byte, int(spec.fmtSize)-len(fmtBody))...)
		}
		body = appendTestChunk(body, wavChunk{id: "fmt ", body: fmtBody})
	}
	for _, c := range spec.afterFmt {
		body = appendTestChunk(body, c)
	}
	if !spec.dataFirst && !spec.noData {
		body = appendTestChunk(body, wavChunk{id: "data", body: spec.data})
	}
	for _, c := range spec.afterData {
		body = appendTestChunk(body, c)
	}

	out := make([]byte, 0, wavHeaderSize+len(body))
	out = append(out, "RIFF"...)
	out = binary.LittleEndian.AppendUint32(out, uint32(4+len(body)))
	out = append(out, "WAVE"...)
	return append(out, body...)
}

func appendTestChunk(dst []byte, c wavChunk) []byte {
	dst = append(dst, c.id...)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(c.body)))
	dst = append(dst, c.body...)
	if len(c.body)%2 == 1 {
		dst = append(dst, 0)
	}
	return dst
}

func pcm16Data(values ...int16) []byte {
	out := make([]byte, 0, len(values)*2)
	for _, v := range values {
		out = binary.LittleEndian.AppendUint16(out, uint16(v))
	}
	return out
}

func float32Data(values ...float32) []byte {
	out := make([]byte, 0, len(values)*4)
	for _, v := range values {
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(v))
	}
	return out
}

func stripTrailingPad(wav []byte) []byte {
	out := append([]byte(nil), wav[:len(wav)-1]...)
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
	return out
}

func TestEncodeWAVPCM16(t *testing.T) {
	samples := []float32{0, 1, -1, 0.5, -0.5}
	data, err := EncodeWAVPCM16(samples, 16000)
	require.NoError(t, err)
	require.Len(t, data, 44+len(samples)*2)

	assert.Equal(t, "RIFF", string(data[0:4]))
	assert.Equal(t, uint32(36+len(samples)*2), binary.LittleEndian.Uint32(data[4:8]))
	assert.Equal(t, "WAVE", string(data[8:12]))
	assert.Equal(t, "fmt ", string(data[12:16]))
	assert.Equal(t, uint32(16), binary.LittleEndian.Uint32(data[16:20]))
	assert.Equal(t, uint16(1), binary.LittleEndian.Uint16(data[20:22]))
	assert.Equal(t, uint16(1), binary.LittleEndian.Uint16(data[22:24]))
	assert.Equal(t, uint32(16000), binary.LittleEndian.Uint32(data[24:28]))
	assert.Equal(t, uint32(32000), binary.LittleEndian.Uint32(data[28:32]))
	assert.Equal(t, uint16(2), binary.LittleEndian.Uint16(data[32:34]))
	assert.Equal(t, uint16(16), binary.LittleEndian.Uint16(data[34:36]))
	assert.Equal(t, "data", string(data[36:40]))
	assert.Equal(t, uint32(len(samples)*2), binary.LittleEndian.Uint32(data[40:44]))
	assert.Equal(t, uint16(0), binary.LittleEndian.Uint16(data[44:46]))
	assert.Equal(t, uint16(32767), binary.LittleEndian.Uint16(data[46:48]))
	assert.Equal(t, uint16(0x8001), binary.LittleEndian.Uint16(data[48:50])) // -32767
}

func TestEncodeWAVErrors(t *testing.T) {
	for _, rate := range []int{0, -8000, 1, 7999, 384001, 1 << 31} {
		_, err := EncodeWAVPCM16([]float32{0.1}, rate)
		require.ErrorIs(t, err, ErrInvalidSampleRate)
	}
}

func TestEncodeWAVPCM16Clamps(t *testing.T) {
	tests := []struct {
		name    string
		samples []float32
		rate    int
		want    []float32
	}{
		{name: "clamped and nan", samples: []float32{2, -2, 1, -1, float32(math.NaN())}, rate: 24000, want: []float32{1, -1, 1, -1, 0}},
		{name: "empty", samples: []float32{}, rate: 16000, want: []float32{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, err := EncodeWAVPCM16(tc.samples, tc.rate)
			require.NoError(t, err)
			clip, err := DecodeWAV(data)
			require.NoError(t, err)
			assert.Equal(t, tc.rate, clip.SampleRate)
			requireSamples(t, tc.want, clip.Samples, 1.0/pcm16Scale)
		})
	}
}

func TestDecodeWAV(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		wantRate int
		want     []float32
		wantErr  error
	}{
		{
			name: "pcm16 mono 16k",
			data: buildTestWAV(wavSpec{
				channels:   1,
				sampleRate: 16000,
				data:       pcm16Data(0, 16384, -16384, 32767, -32768),
			}),
			wantRate: 16000,
			want: []float32{
				0,
				16384.0 / pcm16Scale,
				-16384.0 / pcm16Scale,
				1,
				-1,
			},
		},
		{
			name: "pcm16 stereo averaged",
			data: buildTestWAV(wavSpec{
				channels:   2,
				sampleRate: 48000,
				data:       pcm16Data(16384, 0, -16384, 16384),
			}),
			wantRate: 48000,
			want: []float32{
				8192.0 / pcm16Scale,
				0,
			},
		},
		{
			name: "pcm16 three channels",
			data: buildTestWAV(wavSpec{
				channels:   3,
				sampleRate: 22050,
				data:       pcm16Data(8192, 8192, -8192),
			}),
			wantRate: 22050,
			want:     []float32{8192.0 / 3 / pcm16Scale},
		},
		{
			name: "float32 mono 24k",
			data: buildTestWAV(wavSpec{
				formatTag:  wavFormatIEEE,
				bits:       32,
				channels:   1,
				sampleRate: 24000,
				data:       float32Data(0.25, -0.5, 1, -1),
			}),
			wantRate: 24000,
			want:     []float32{0.25, -0.5, 1, -1},
		},
		{
			name: "float32 stereo averaged",
			data: buildTestWAV(wavSpec{
				formatTag:  wavFormatIEEE,
				bits:       32,
				channels:   2,
				sampleRate: 32000,
				data:       float32Data(0.5, -0.5, 1.5, 1.5),
			}),
			wantRate: 32000,
			want:     []float32{0, 1},
		},
		{
			name: "unknown chunks with odd padding",
			data: buildTestWAV(wavSpec{
				channels:   1,
				sampleRate: 16000,
				data:       pcm16Data(16384),
				beforeFmt:  []wavChunk{{id: "JUNK", body: []byte{1}}},
				afterFmt: []wavChunk{
					{id: "fact", body: []byte{1, 2, 3}},
					{id: "LIST", body: []byte("INFO")},
				},
				afterData: []wavChunk{{id: "id3 ", body: []byte{7, 8, 9, 10, 11}}},
			}),
			wantRate: 16000,
			want:     []float32{16384.0 / pcm16Scale},
		},
		{
			name: "extended fmt chunk",
			data: buildTestWAV(wavSpec{
				channels:   1,
				sampleRate: 16000,
				fmtSize:    18,
				data:       pcm16Data(-16384),
			}),
			wantRate: 16000,
			want:     []float32{-16384.0 / pcm16Scale},
		},
		{
			name: "data before fmt",
			data: buildTestWAV(wavSpec{
				channels:   1,
				sampleRate: 16000,
				dataFirst:  true,
				data:       pcm16Data(-16384),
			}),
			wantRate: 16000,
			want:     []float32{-16384.0 / pcm16Scale},
		},
		{
			name: "duplicate fmt uses first",
			data: buildTestWAV(wavSpec{
				channels:   1,
				sampleRate: 16000,
				data:       pcm16Data(16384),
				afterFmt:   []wavChunk{{id: "fmt ", body: testFmtBody(wavFormatPCM, 1, 16, 8000)}},
			}),
			wantRate: 16000,
			want:     []float32{16384.0 / pcm16Scale},
		},
		{
			name: "duplicate data uses first",
			data: buildTestWAV(wavSpec{
				channels:   1,
				sampleRate: 16000,
				data:       pcm16Data(16384),
				afterData:  []wavChunk{{id: "data", body: pcm16Data(-16384, 0)}},
			}),
			wantRate: 16000,
			want:     []float32{16384.0 / pcm16Scale},
		},
		{
			name: "float32 nan and inf clamped",
			data: buildTestWAV(wavSpec{
				formatTag:  wavFormatIEEE,
				bits:       32,
				channels:   1,
				sampleRate: 16000,
				data: float32Data(
					float32(math.NaN()),
					float32(math.Inf(1)),
					float32(math.Inf(-1)),
					0.5,
				),
			}),
			wantRate: 16000,
			want:     []float32{0, 1, -1, 0.5},
		},
		{
			name: "unknown chunk at end without padding",
			data: stripTrailingPad(buildTestWAV(wavSpec{
				channels:   1,
				sampleRate: 16000,
				data:       pcm16Data(16384),
				afterData:  []wavChunk{{id: "JUNK", body: []byte{1, 2, 3}}},
			})),
			wantRate: 16000,
			want:     []float32{16384.0 / pcm16Scale},
		},
		{
			name: "min sample rate",
			data: buildTestWAV(wavSpec{
				channels:   1,
				sampleRate: MinSampleRate,
				data:       pcm16Data(0),
			}),
			wantRate: MinSampleRate,
			want:     []float32{0},
		},
		{
			name: "max sample rate",
			data: buildTestWAV(wavSpec{
				channels:   1,
				sampleRate: MaxSampleRate,
				data:       pcm16Data(0),
			}),
			wantRate: MaxSampleRate,
			want:     []float32{0},
		},
		{
			name: "empty data",
			data: buildTestWAV(wavSpec{
				channels:   1,
				sampleRate: 16000,
			}),
			wantRate: 16000,
			want:     []float32{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clip, err := DecodeWAV(tc.data)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantRate, clip.SampleRate)
			require.NotNil(t, clip.Samples)
			requireSamples(t, tc.want, clip.Samples, 1e-6)
		})
	}
}

func TestDecodeWAVErrors(t *testing.T) {
	valid := buildTestWAV(wavSpec{
		channels:   1,
		sampleRate: 16000,
		data:       pcm16Data(16384, -16384),
	})
	withChunk := buildTestWAV(wavSpec{
		channels:   1,
		sampleRate: 16000,
		data:       pcm16Data(16384),
		afterFmt:   []wavChunk{{id: "JUNK", body: []byte{1, 2, 3, 4}}},
	})
	badChunkSize := append([]byte(nil), withChunk...)
	binary.LittleEndian.PutUint32(badChunkSize[40:44], 0xFF) // JUNK size beyond data
	notRiff := append([]byte(nil), valid...)
	copy(notRiff[0:4], "RIFX")
	notWave := append([]byte(nil), valid...)
	copy(notWave[8:12], "AVI ")
	beyondRiff := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(beyondRiff[4:8], uint32(len(valid)))

	tests := []struct {
		name    string
		data    []byte
		wantErr error
	}{
		{name: "empty", data: nil, wantErr: ErrInvalidWAV},
		{name: "short header", data: []byte("RIFF"), wantErr: ErrInvalidWAV},
		{name: "not riff", data: notRiff, wantErr: ErrInvalidWAV},
		{name: "not wave", data: notWave, wantErr: ErrInvalidWAV},
		{name: "riff size beyond data", data: beyondRiff, wantErr: ErrInvalidWAV},
		{name: "missing fmt", data: buildTestWAV(wavSpec{channels: 1, sampleRate: 16000, data: pcm16Data(0), noFmt: true}), wantErr: ErrInvalidWAV},
		{name: "missing data", data: buildTestWAV(wavSpec{channels: 1, sampleRate: 16000, noData: true}), wantErr: ErrInvalidWAV},
		{name: "short fmt", data: buildTestWAV(wavSpec{channels: 1, sampleRate: 16000, fmtSize: 12, data: pcm16Data(0)}), wantErr: ErrInvalidWAV},
		{name: "unknown format tag", data: buildTestWAV(wavSpec{formatTag: 2, channels: 1, sampleRate: 16000, data: pcm16Data(0)}), wantErr: ErrUnsupportedWAV},
		{name: "pcm 8 bit", data: buildTestWAV(wavSpec{formatTag: 1, bits: 8, channels: 1, sampleRate: 16000, data: []byte{0}}), wantErr: ErrUnsupportedWAV},
		{name: "pcm 24 bit", data: buildTestWAV(wavSpec{formatTag: 1, bits: 24, channels: 1, sampleRate: 16000, data: make([]byte, 3)}), wantErr: ErrUnsupportedWAV},
		{name: "float 16 bit", data: buildTestWAV(wavSpec{formatTag: 3, bits: 16, channels: 1, sampleRate: 16000, data: pcm16Data(0)}), wantErr: ErrUnsupportedWAV},
		{name: "float 64 bit", data: buildTestWAV(wavSpec{formatTag: 3, bits: 64, channels: 1, sampleRate: 16000, data: make([]byte, 8)}), wantErr: ErrUnsupportedWAV},
		{name: "zero channels", data: buildTestWAV(wavSpec{channels: 0, sampleRate: 16000, data: pcm16Data(0)}), wantErr: ErrInvalidWAV},
		{name: "zero sample rate", data: buildTestWAV(wavSpec{channels: 1, sampleRate: 0, data: pcm16Data(0)}), wantErr: ErrInvalidWAV},
		{name: "sample rate 1", data: buildTestWAV(wavSpec{channels: 1, sampleRate: 1, data: pcm16Data(0)}), wantErr: ErrUnsupportedWAV},
		{name: "sample rate 7999", data: buildTestWAV(wavSpec{channels: 1, sampleRate: 7999, data: pcm16Data(0)}), wantErr: ErrUnsupportedWAV},
		{name: "sample rate 384001", data: buildTestWAV(wavSpec{channels: 1, sampleRate: 384001, data: pcm16Data(0)}), wantErr: ErrUnsupportedWAV},
		{name: "sample rate uint32 max", data: buildTestWAV(wavSpec{channels: 1, sampleRate: math.MaxUint32, data: pcm16Data(0)}), wantErr: ErrUnsupportedWAV},
		{name: "block align mismatch", data: buildTestWAV(wavSpec{channels: 2, sampleRate: 16000, blockAlign: 3, data: pcm16Data(0, 0, 0)}), wantErr: ErrInvalidWAV},
		{name: "truncated data chunk", data: valid[:len(valid)-1], wantErr: ErrInvalidWAV},
		{name: "data not multiple of block align", data: buildTestWAV(wavSpec{channels: 1, sampleRate: 16000, data: []byte{1, 2, 3}}), wantErr: ErrInvalidWAV},
		{name: "truncated unknown chunk", data: badChunkSize, wantErr: ErrInvalidWAV},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clip, err := DecodeWAV(tc.data)
			require.ErrorIs(t, err, tc.wantErr)
			assert.Zero(t, clip)
		})
	}
}

func TestWAVRoundTripPCM16(t *testing.T) {
	tests := []struct {
		name       string
		samples    []float32
		sampleRate int
	}{
		{name: "16k square wave", samples: []float32{0, 0.5, -0.5, 0.25, -0.75, 0.99, -0.99}, sampleRate: 16000},
		{name: "24k ramp", samples: testSignal(1000), sampleRate: 24000},
		{name: "44.1k sine", samples: sine(1000, 44100, 441, 0.8), sampleRate: 44100},
		{name: "8k min rate", samples: testSignal(80), sampleRate: MinSampleRate},
		{name: "384k max rate", samples: testSignal(384), sampleRate: MaxSampleRate},
		{name: "empty", samples: []float32{}, sampleRate: 16000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, err := EncodeWAVPCM16(tc.samples, tc.sampleRate)
			require.NoError(t, err)
			clip, err := DecodeWAV(data)
			require.NoError(t, err)
			assert.Equal(t, tc.sampleRate, clip.SampleRate)
			require.Len(t, clip.Samples, len(tc.samples))
			for i, want := range tc.samples {
				assert.InDeltaf(t, want, clip.Samples[i], 1.0/pcm16Scale+1e-6, "sample %d", i)
			}
		})
	}
}
