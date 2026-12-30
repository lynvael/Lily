// Package app implements the voice pipeline use cases: microphone capture,
// VAD segmentation, speech recognition, dialogue turns, speech synthesis,
// playback and barge-in arbitration.
package app

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/lynvael/Lily/internal/audio"
)

var (
	ErrUnavailable                = errors.New("voice: audio pipeline unavailable")
	ErrStopped                    = errors.New("voice: service stopped")
	ErrEnableSuperseded           = errors.New("voice: microphone enable superseded")
	ErrMicrophoneDisabled         = errors.New("voice: microphone disabled")
	ErrInvalidMicSequence         = errors.New("voice: invalid microphone intent sequence")
	ErrMonitorSuperseded          = errors.New("voice: microphone monitor start superseded")
	ErrInvalidSegmenterConfig     = errors.New("voice: invalid segmenter config")
	ErrInvalidSentenceSplitConfig = errors.New("voice: invalid sentence splitter config")
	ErrInvalidOption              = errors.New("voice: invalid option")
)

const segmentSampleRate = 16000

// SegmenterConfig configures probability based speech segmentation.
type SegmenterConfig struct {
	Threshold          float64
	NegThreshold       float64
	MinSpeechDuration  time.Duration
	MinSilenceDuration time.Duration
	SpeechPad          time.Duration
	MaxSegmentDuration time.Duration
}

// DefaultSegmenterConfig returns the Silero VADIterator defaults.
func DefaultSegmenterConfig() SegmenterConfig {
	threshold := 0.5
	return SegmenterConfig{
		Threshold:          threshold,
		NegThreshold:       math.Max(threshold-0.15, 0.01),
		MinSpeechDuration:  250 * time.Millisecond,
		MinSilenceDuration: 100 * time.Millisecond,
		SpeechPad:          30 * time.Millisecond,
		MaxSegmentDuration: 30 * time.Second,
	}
}

// Validate checks ranges and converts durations to whole samples.
func (c SegmenterConfig) Validate() error {
	if !finite(c.Threshold) || c.Threshold <= 0 || c.Threshold > 1 {
		return fmt.Errorf("%w: threshold must be in (0,1]", ErrInvalidSegmenterConfig)
	}
	if !finite(c.NegThreshold) || c.NegThreshold <= 0 || c.NegThreshold >= c.Threshold {
		return fmt.Errorf("%w: negative threshold must be in (0, threshold)", ErrInvalidSegmenterConfig)
	}
	if c.MinSpeechDuration <= 0 {
		return fmt.Errorf("%w: min speech duration must be positive", ErrInvalidSegmenterConfig)
	}
	if c.MinSilenceDuration <= 0 {
		return fmt.Errorf("%w: min silence duration must be positive", ErrInvalidSegmenterConfig)
	}
	if c.SpeechPad < 0 {
		return fmt.Errorf("%w: speech pad must not be negative", ErrInvalidSegmenterConfig)
	}
	if c.MaxSegmentDuration <= 0 {
		return fmt.Errorf("%w: max segment duration must be positive", ErrInvalidSegmenterConfig)
	}
	if c.MaxSegmentDuration < c.MinSpeechDuration {
		return fmt.Errorf("%w: max segment duration is shorter than min speech duration", ErrInvalidSegmenterConfig)
	}
	if c.minSpeechSamples() <= 0 || c.minSilenceSamples() <= 0 || c.maxSegmentSamples() <= 0 {
		return fmt.Errorf("%w: duration is shorter than one sample", ErrInvalidSegmenterConfig)
	}
	if c.maxSegmentSamples() < audio.FrameSize {
		return fmt.Errorf("%w: max segment duration must be at least one VAD frame", ErrInvalidSegmenterConfig)
	}
	return nil
}

func (c SegmenterConfig) minSpeechSamples() int  { return durationSamples(c.MinSpeechDuration) }
func (c SegmenterConfig) minSilenceSamples() int { return durationSamples(c.MinSilenceDuration) }
func (c SegmenterConfig) padSamples() int        { return durationSamples(c.SpeechPad) }
func (c SegmenterConfig) maxSegmentSamples() int { return durationSamples(c.MaxSegmentDuration) }
func durationSamples(d time.Duration) int {
	return int(int64(d) * segmentSampleRate / int64(time.Second))
}
func samplesDuration(n int64) time.Duration {
	return time.Duration(n * int64(time.Second) / segmentSampleRate)
}
func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func micSensitivityRMS(db int) float64 {
	return math.Pow(10, float64(db)/20)
}

type segmenterState int

const (
	segSilence segmenterState = iota
	segSpeech
	segTrailing
)

// Segment is a finalized 16 kHz mono speech fragment. StartedAt is the sample
// offset of the first sample from the start of the processed frame timeline.
type Segment struct {
	Samples   []float32
	StartedAt time.Duration
}

// ProcessResult carries the outcomes of one VAD frame.
type ProcessResult struct {
	SpeechStarted bool
	Segments      []Segment
	Discarded     bool
	SpeechActive  bool
}

// Segmenter implements the speech segmentation rules over VAD probabilities.
//
// A frame starts speech when prob >= Threshold and its RMS reaches the
// configured minimum; speech ends when prob <
// NegThreshold and stays below for MinSilenceDuration. SpeechPad is kept as
// pre-roll before the trigger frame. The frame on which the exit threshold
// triggers is always included in the segment in full, so the tail is at least
// one exit frame long (or SpeechPad when it is larger). The timeline counts
// processed samples since construction and is preserved by Reset so StartedAt
// stays monotonic for the lifetime of a mic capture.
type Segmenter struct {
	threshold         float64
	negThreshold      float64
	minSpeechSamples  int
	minSilenceSamples int
	padSamples        int
	maxSegmentSamples int

	state            segmenterState
	ring             []float32
	seg              []float32
	trailing         []float32
	exitFrameSamples int
	speechSamples    int
	segStartSample   int64
	processed        int64
}

// NewSegmenter validates cfg and builds a silence-state segmenter.
func NewSegmenter(cfg SegmenterConfig) (*Segmenter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &Segmenter{
		threshold:         cfg.Threshold,
		negThreshold:      cfg.NegThreshold,
		minSpeechSamples:  cfg.minSpeechSamples(),
		minSilenceSamples: cfg.minSilenceSamples(),
		padSamples:        cfg.padSamples(),
		maxSegmentSamples: cfg.maxSegmentSamples(),
		state:             segSilence,
	}, nil
}

// Reset clears the speech state and buffers but keeps the processed timeline.
func (s *Segmenter) Reset() {
	s.state = segSilence
	s.ring = s.ring[:0]
	s.seg = s.seg[:0]
	s.trailing = s.trailing[:0]
	s.speechSamples = 0
	s.segStartSample = 0
	s.exitFrameSamples = 0
}

// Process consumes one VAD frame, its probability and the minimum frame RMS
// (linear amplitude) required to start speech from silence. Once speech has
// started the RMS gate no longer applies.
func (s *Segmenter) Process(frame []float32, probability, minStartRMS float64) ProcessResult {
	return s.process(frame, probability, minStartRMS, s.minSilenceSamples)
}

// ProcessWithMinSilence is Process with a per-draft trailing-silence threshold
// in samples, letting a frozen fragment pause apply without rebuilding the
// segmenter or losing its timeline.
func (s *Segmenter) ProcessWithMinSilence(
	frame []float32,
	probability float64,
	minStartRMS float64,
	minSilenceSamples int,
) ProcessResult {
	if minSilenceSamples <= 0 {
		minSilenceSamples = s.minSilenceSamples
	}
	return s.process(frame, probability, minStartRMS, minSilenceSamples)
}

func (s *Segmenter) process(
	frame []float32,
	probability float64,
	minStartRMS float64,
	minSilenceSamples int,
) ProcessResult {
	var res ProcessResult
	if len(frame) == 0 {
		return res
	}
	samples := frame
	switch s.state {
	case segSilence:
		if probability >= s.threshold {
			if rms, _ := segmentLevel(samples); rms >= minStartRMS {
				s.startSpeech(samples, &res)
			}
		}
	case segSpeech:
		if probability < s.negThreshold {
			s.state = segTrailing
			s.exitFrameSamples = len(samples)
			s.trailing = append(s.trailing[:0], samples...)
			if len(s.trailing) >= minSilenceSamples {
				s.finalize(&res)
			}
		} else {
			s.appendSpeech(samples, &res)
		}
	case segTrailing:
		if probability >= s.threshold {
			s.state = segSpeech
			s.exitFrameSamples = 0
			if len(s.trailing) > 0 {
				s.appendSpeech(s.trailing, &res)
				s.trailing = s.trailing[:0]
			}
			s.appendSpeech(samples, &res)
		} else {
			s.trailing = append(s.trailing, samples...)
			if len(s.trailing) >= minSilenceSamples {
				s.finalize(&res)
			}
		}
	}
	s.appendRing(samples)
	s.processed += int64(len(samples))
	res.SpeechActive = s.state == segSpeech
	return res
}

func (s *Segmenter) startSpeech(frame []float32, res *ProcessResult) {
	preRoll := min(len(s.ring), s.padSamples)
	s.state = segSpeech
	res.SpeechStarted = true
	s.seg = s.seg[:0]
	if preRoll > 0 {
		s.seg = append(s.seg, s.ring[len(s.ring)-preRoll:]...)
	}
	s.segStartSample = s.processed - int64(preRoll)
	s.speechSamples = len(frame)
	s.exitFrameSamples = 0
	s.trailing = s.trailing[:0]
	s.appendSegmentSamples(frame, res)
}

func (s *Segmenter) appendSpeech(frame []float32, res *ProcessResult) {
	s.speechSamples += len(frame)
	s.appendSegmentSamples(frame, res)
}

func (s *Segmenter) appendSegmentSamples(frame []float32, res *ProcessResult) {
	s.seg = append(s.seg, frame...)
	s.forceMaxSegments(res)
}

func (s *Segmenter) forceMaxSegments(res *ProcessResult) {
	for len(s.seg) >= s.maxSegmentSamples && s.maxSegmentSamples > 0 {
		chunk := append([]float32(nil), s.seg[:s.maxSegmentSamples]...)
		res.Segments = append(res.Segments, Segment{
			Samples:   chunk,
			StartedAt: samplesDuration(s.segStartSample),
		})
		overflow := append([]float32(nil), s.seg[s.maxSegmentSamples:]...)
		s.seg = append(s.seg[:0], overflow...)
		s.segStartSample += int64(s.maxSegmentSamples)
		s.speechSamples = len(overflow)
		if len(overflow) == 0 {
			break
		}
	}
}

func (s *Segmenter) finalize(res *ProcessResult) {
	enoughSpeech := s.speechSamples >= s.minSpeechSamples
	tailLen := min(max(s.exitFrameSamples, s.padSamples), len(s.trailing))
	tailLen = min(tailLen, s.maxSegmentSamples-len(s.seg))
	switch {
	case enoughSpeech:
		out := make([]float32, 0, len(s.seg)+tailLen)
		out = append(out, s.seg...)
		if tailLen > 0 {
			out = append(out, s.trailing[:tailLen]...)
		}
		if len(out) > 0 {
			res.Segments = append(res.Segments, Segment{
				Samples:   out,
				StartedAt: samplesDuration(s.segStartSample),
			})
		}
	case s.speechSamples > 0:
		res.Discarded = true
	}
	s.state = segSilence
	s.seg = s.seg[:0]
	s.trailing = s.trailing[:0]
	s.speechSamples = 0
	s.segStartSample = 0
	s.exitFrameSamples = 0
}

func (s *Segmenter) appendRing(frame []float32) {
	if s.padSamples <= 0 {
		return
	}
	s.ring = append(s.ring, frame...)
	if len(s.ring) > s.padSamples {
		excess := len(s.ring) - s.padSamples
		copy(s.ring, s.ring[excess:])
		s.ring = s.ring[:s.padSamples]
	}
}
