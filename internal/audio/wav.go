package audio

import (
	"encoding/binary"
	"fmt"
	"math"
)

const (
	wavHeaderSize = 12
	wavFmtSize    = 16
	wavFormatPCM  = 1
	wavFormatIEEE = 3
	pcm16Scale    = 32767.0
)

// Clip is decoded mono PCM audio.
type Clip struct {
	Samples    []float32
	SampleRate int
}

// DecodeWAV decodes a RIFF/WAVE buffer into mono float32 PCM, averaging
// multi-channel audio across channels and clamping samples to [-1,1].
// Supported encodings are 16-bit PCM and 32-bit IEEE float. A zero sample rate
// is rejected as ErrInvalidWAV; rates outside [MinSampleRate, MaxSampleRate]
// are well-formed but unsupported (ErrUnsupportedWAV).
func DecodeWAV(data []byte) (Clip, error) {
	if len(data) < wavHeaderSize {
		return Clip{}, fmt.Errorf("%w: %d bytes", ErrInvalidWAV, len(data))
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return Clip{}, fmt.Errorf("%w: not a RIFF/WAVE file", ErrInvalidWAV)
	}
	riffSize := binary.LittleEndian.Uint32(data[4:8])
	if riffSize < 4 || uint64(riffSize)+8 > uint64(len(data)) {
		return Clip{}, fmt.Errorf("%w: truncated RIFF chunk", ErrInvalidWAV)
	}
	end := wavHeaderSize + int(riffSize) - 4

	var (
		fmtBody         []byte
		payload         []byte
		hasFmt, hasData bool
	)
	for off := wavHeaderSize; off+8 <= end; {
		id := string(data[off : off+4])
		chunkSize := binary.LittleEndian.Uint32(data[off+4 : off+8])
		chunkStart := off + 8
		chunkEnd := uint64(chunkStart) + uint64(chunkSize)
		if chunkEnd > uint64(end) {
			return Clip{}, fmt.Errorf("%w: truncated %q chunk", ErrInvalidWAV, id)
		}
		body := data[chunkStart:int(chunkEnd)]
		switch id {
		case "fmt ":
			if !hasFmt {
				fmtBody, hasFmt = body, true
			}
		case "data":
			if !hasData {
				payload, hasData = body, true
			}
		}
		next := int(chunkEnd)
		if chunkSize%2 == 1 && next < end {
			next++
		}
		off = next
	}
	if !hasFmt {
		return Clip{}, fmt.Errorf("%w: missing fmt chunk", ErrInvalidWAV)
	}
	if !hasData {
		return Clip{}, fmt.Errorf("%w: missing data chunk", ErrInvalidWAV)
	}

	format, channels, rate, blockAlign, err := parseWAVFmt(fmtBody)
	if err != nil {
		return Clip{}, err
	}
	if len(payload)%blockAlign != 0 {
		return Clip{}, fmt.Errorf(
			"%w: data length %d not aligned to %d bytes",
			ErrInvalidWAV,
			len(payload),
			blockAlign,
		)
	}

	frames := len(payload) / blockAlign
	samples := make([]float32, frames)
	switch format {
	case wavFormatPCM:
		decodePCM16(samples, payload, channels, blockAlign)
	case wavFormatIEEE:
		decodeFloat32(samples, payload, channels, blockAlign)
	}
	return Clip{Samples: samples, SampleRate: rate}, nil
}

func parseWAVFmt(body []byte) (format uint16, channels, rate, blockAlign int, err error) {
	if len(body) < wavFmtSize {
		return 0, 0, 0, 0, fmt.Errorf("%w: fmt chunk too short: %d bytes", ErrInvalidWAV, len(body))
	}
	format = binary.LittleEndian.Uint16(body[0:2])
	channels = int(binary.LittleEndian.Uint16(body[2:4]))
	rate = int(binary.LittleEndian.Uint32(body[4:8]))
	blockAlign = int(binary.LittleEndian.Uint16(body[12:14]))
	bits := int(binary.LittleEndian.Uint16(body[14:16]))

	if channels < 1 {
		return 0, 0, 0, 0, fmt.Errorf("%w: %d channels", ErrInvalidWAV, channels)
	}
	if rate == 0 {
		return 0, 0, 0, 0, fmt.Errorf("%w: zero sample rate", ErrInvalidWAV)
	}
	if rate < MinSampleRate || rate > MaxSampleRate {
		return 0, 0, 0, 0, fmt.Errorf("%w: sample rate %d", ErrUnsupportedWAV, rate)
	}
	switch {
	case format == wavFormatPCM && bits == 16:
	case format == wavFormatIEEE && bits == 32:
	default:
		return 0, 0, 0, 0, fmt.Errorf("%w: tag %d, %d bits", ErrUnsupportedWAV, format, bits)
	}
	wantAlign := channels * bits / 8
	if blockAlign != wantAlign {
		return 0, 0, 0, 0, fmt.Errorf("%w: block align %d, want %d", ErrInvalidWAV, blockAlign, wantAlign)
	}
	return format, channels, rate, blockAlign, nil
}

func decodePCM16(samples []float32, payload []byte, channels, blockAlign int) {
	for i := range samples {
		base := i * blockAlign
		var sum float64
		for c := range channels {
			off := base + c*2
			v := int16(binary.LittleEndian.Uint16(payload[off : off+2]))
			sum += float64(v) / pcm16Scale
		}
		samples[i] = clampSample(sum / float64(channels))
	}
}

func decodeFloat32(samples []float32, payload []byte, channels, blockAlign int) {
	for i := range samples {
		base := i * blockAlign
		var sum float64
		for c := range channels {
			off := base + c*4
			sum += float64(math.Float32frombits(binary.LittleEndian.Uint32(payload[off : off+4])))
		}
		samples[i] = clampSample(sum / float64(channels))
	}
}

func clampSample(v float64) float32 {
	if math.IsNaN(v) {
		return 0
	}
	return float32(min(max(v, -1), 1))
}

// EncodeWAVPCM16 encodes mono samples as 16-bit PCM WAV, clamping samples to
// [-1,1]. sampleRate must be within [MinSampleRate, MaxSampleRate].
func EncodeWAVPCM16(samples []float32, sampleRate int) ([]byte, error) {
	if !validSampleRate(sampleRate) {
		return nil, fmt.Errorf("%w: %d", ErrInvalidSampleRate, sampleRate)
	}
	dataSize := uint64(len(samples)) * 2
	if dataSize > math.MaxUint32-36 {
		return nil, fmt.Errorf("%w: wav payload of %d samples", ErrTooLarge, len(samples))
	}
	out := make([]byte, 0, 44+int(dataSize))
	out = append(out, "RIFF"...)
	out = binary.LittleEndian.AppendUint32(out, uint32(36+dataSize))
	out = append(out, "WAVE"...)
	out = append(out, "fmt "...)
	out = binary.LittleEndian.AppendUint32(out, wavFmtSize)
	out = binary.LittleEndian.AppendUint16(out, wavFormatPCM)
	out = binary.LittleEndian.AppendUint16(out, 1)
	out = binary.LittleEndian.AppendUint32(out, uint32(sampleRate))
	out = binary.LittleEndian.AppendUint32(out, uint32(sampleRate*2))
	out = binary.LittleEndian.AppendUint16(out, 2)
	out = binary.LittleEndian.AppendUint16(out, 16)
	out = append(out, "data"...)
	out = binary.LittleEndian.AppendUint32(out, uint32(dataSize))
	for _, s := range samples {
		out = binary.LittleEndian.AppendUint16(out, uint16(quantizePCM16(s)))
	}
	return out, nil
}

func quantizePCM16(s float32) int16 {
	if math.IsNaN(float64(s)) {
		return 0
	}
	s = min(max(s, -1), 1)
	return int16(math.Round(float64(s) * pcm16Scale))
}
