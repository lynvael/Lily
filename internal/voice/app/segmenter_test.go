package app

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSegmenterConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*SegmenterConfig)
		wantErr bool
	}{
		{name: "defaults"},
		{name: "threshold zero", modify: func(c *SegmenterConfig) { c.Threshold = 0 }, wantErr: true},
		{name: "threshold above one", modify: func(c *SegmenterConfig) { c.Threshold = 1.1 }, wantErr: true},
		{name: "threshold nan", modify: func(c *SegmenterConfig) { c.Threshold = math.NaN() }, wantErr: true},
		{name: "neg threshold equal", modify: func(c *SegmenterConfig) { c.NegThreshold = c.Threshold }, wantErr: true},
		{name: "neg threshold negative", modify: func(c *SegmenterConfig) { c.NegThreshold = -0.1 }, wantErr: true},
		{name: "neg threshold zero", modify: func(c *SegmenterConfig) { c.NegThreshold = 0 }, wantErr: true},
		{name: "min speech zero", modify: func(c *SegmenterConfig) { c.MinSpeechDuration = 0 }, wantErr: true},
		{name: "min silence negative", modify: func(c *SegmenterConfig) { c.MinSilenceDuration = -time.Millisecond }, wantErr: true},
		{name: "speech pad negative", modify: func(c *SegmenterConfig) { c.SpeechPad = -time.Millisecond }, wantErr: true},
		{name: "max segment zero", modify: func(c *SegmenterConfig) { c.MaxSegmentDuration = 0 }, wantErr: true},
		{name: "max shorter than min speech", modify: func(c *SegmenterConfig) {
			c.MinSpeechDuration = 500 * time.Millisecond
			c.MaxSegmentDuration = 400 * time.Millisecond
		}, wantErr: true},
		{name: "duration shorter than sample", modify: func(c *SegmenterConfig) {
			c.MinSpeechDuration = time.Nanosecond
		}, wantErr: true},
		{name: "max segment shorter than one frame", modify: func(c *SegmenterConfig) {
			c.MinSpeechDuration = 10 * time.Millisecond
			c.MaxSegmentDuration = 20 * time.Millisecond
		}, wantErr: true},
		{name: "max segment equal to one frame", modify: func(c *SegmenterConfig) {
			c.MinSpeechDuration = 10 * time.Millisecond
			c.MaxSegmentDuration = 32 * time.Millisecond
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultSegmenterConfig()
			if tc.modify != nil {
				tc.modify(&cfg)
			}
			err := cfg.Validate()
			if tc.wantErr {
				require.ErrorIs(t, err, ErrInvalidSegmenterConfig)
				return
			}
			require.NoError(t, err)
		})
	}
}

func constFrame(n int, value float32) []float32 {
	frame := make([]float32, n)
	for i := range frame {
		frame[i] = value
	}
	return frame
}

func TestSegmenterPreRollTailAndTiming(t *testing.T) {
	seg, err := NewSegmenter(DefaultSegmenterConfig())
	require.NoError(t, err)

	var results []ProcessResult
	feed := func(count int, value float32, prob float64) {
		frame := constFrame(512, value)
		for range count {
			results = append(results, seg.Process(frame, prob, 0))
		}
	}

	feed(2, -1, 0) // history for pre-roll
	feed(8, 1, 0.9)
	feed(4, -2, 0) // trailing silence; 4th frame reaches 1600 samples

	started := 0
	var segments []Segment
	discarded := false
	for _, res := range results {
		if res.SpeechStarted {
			started++
		}
		segments = append(segments, res.Segments...)
		if res.Discarded {
			discarded = true
		}
	}
	require.Equal(t, 1, started)
	require.False(t, discarded)
	require.Len(t, segments, 1)

	got := segments[0]
	// Pre-roll is the last 480 samples before frame 2: 544 samples into the timeline.
	wantStarted := samplesDuration(2*512 - 480)
	require.Equal(t, wantStarted, got.StartedAt)
	// The exit frame is included in full (512 > 30 ms tail pad), so the tail is 512.
	require.Len(t, got.Samples, 480+8*512+512)
	for i := range 480 {
		require.Equal(t, float32(-1), got.Samples[i])
	}
	for i := 480; i < 480+8*512; i++ {
		require.Equal(t, float32(1), got.Samples[i])
	}
	for i := 480 + 8*512; i < len(got.Samples); i++ {
		require.Equal(t, float32(-2), got.Samples[i])
	}
	// More trailing frames are below min silence until the 4th one.
	for _, res := range results[:len(results)-1] {
		assert.Empty(t, res.Segments)
	}
}

func TestSegmenterThresholdsAndHysteresis(t *testing.T) {
	cfg := DefaultSegmenterConfig()
	cfg.SpeechPad = 0
	tests := []struct {
		name         string
		probs        []float64
		wantStarted  int
		wantSegments int
		wantDiscard  bool
		wantLength   int
	}{
		{
			name:        "below threshold in silence does not start",
			probs:       []float64{0.49, 0.49, 0.49, 0.49},
			wantStarted: 0,
		},
		{
			name:         "threshold boundary starts speech",
			probs:        concat(rep(0.5, 8), rep(0.0, 4)),
			wantStarted:  1,
			wantSegments: 1,
			wantLength:   8*512 + 512,
		},
		{
			name: "neg threshold boundary keeps speech",
			// 0.35 is not below negThreshold 0.35, so these frames stay speech.
			probs:        concat(rep(0.9, 6), rep(0.35, 2), rep(0.0, 4)),
			wantStarted:  1,
			wantSegments: 1,
			wantLength:   8*512 + 512,
		},
		{
			name: "below neg threshold exits and resumes",
			// 8 speech frames, 3 trailing frames below threshold but under min silence,
			// then frames at threshold resume speech; trailing frames become speech.
			probs:        concat(rep(0.9, 8), []float64{0.3}, rep(0.4, 2), rep(0.5, 2), rep(0.0, 4)),
			wantStarted:  1,
			wantSegments: 1,
			wantLength:   (8+3+2)*512 + 512,
		},
		{
			name: "short speech is discarded despite pre-roll and tail",
			// 7 speech frames = 3584 samples < 4000; with pre-roll and tail the
			// buffer would exceed minSpeechDuration, but speech duration does not.
			probs:       concat(rep(0.0, 2), rep(0.9, 7), rep(0.0, 4)),
			wantStarted: 1,
			wantDiscard: true,
		},
		{
			name:        "min silence requires fourth frame",
			probs:       concat(rep(0.9, 8), rep(0.0, 3)),
			wantStarted: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			seg, err := NewSegmenter(cfg)
			require.NoError(t, err)
			var (
				started   int
				segments  []Segment
				discarded bool
			)
			frame := make([]float32, 512)
			for _, prob := range tc.probs {
				res := seg.Process(frame, prob, 0)
				if res.SpeechStarted {
					started++
				}
				segments = append(segments, res.Segments...)
				if res.Discarded {
					discarded = true
				}
			}
			require.Equal(t, tc.wantStarted, started)
			require.Equal(t, tc.wantDiscard, discarded)
			require.Len(t, segments, tc.wantSegments)
			if tc.wantSegments > 0 {
				require.Len(t, segments[0].Samples, tc.wantLength)
			}
		})
	}
}

func TestSegmenterMinSilenceCompletionTiming(t *testing.T) {
	cfg := DefaultSegmenterConfig()
	cfg.SpeechPad = 0
	seg, err := NewSegmenter(cfg)
	require.NoError(t, err)
	frame := make([]float32, 512)
	for range 8 {
		require.Empty(t, seg.Process(frame, 0.9, 0).Segments)
	}
	for i := range 3 {
		res := seg.Process(frame, 0.0, 0)
		require.Empty(t, res.Segments, "trailing frame %d", i)
	}
	res := seg.Process(frame, 0.0, 0)
	require.Len(t, res.Segments, 1)
}

func TestSegmenterMaxSegmentDuration(t *testing.T) {
	cfg := SegmenterConfig{
		Threshold:          0.5,
		NegThreshold:       0.35,
		MinSpeechDuration:  100 * time.Millisecond, // 1600 samples
		MinSilenceDuration: 32 * time.Millisecond,  // 512 samples
		SpeechPad:          0,
		MaxSegmentDuration: 200 * time.Millisecond, // 3200 samples
	}
	seg, err := NewSegmenter(cfg)
	require.NoError(t, err)

	frame := constFrame(512, 1)
	var segments []Segment
	started := 0
	for i := range 10 {
		res := seg.Process(frame, 0.9, 0)
		if res.SpeechStarted {
			started++
		}
		segments = append(segments, res.Segments...)
		if i < 6 {
			require.Empty(t, segments, "frame %d", i)
		}
	}
	require.Equal(t, 1, started)
	// 10 frames = 5120 samples -> first 3200 emitted on frame 7, overflow 384 kept.
	require.Len(t, segments, 1)
	require.Len(t, segments[0].Samples, 3200)
	require.Equal(t, time.Duration(0), segments[0].StartedAt)
	require.Equal(t, float32(1), segments[0].Samples[0])

	// End speech with one trailing frame (silence threshold 512 samples) to
	// finalize the preserved remainder (384 + 3*512 = 1920 samples >= min speech).
	res := seg.Process(frame, 0.0, 0)
	require.Len(t, res.Segments, 1)
	require.Len(t, res.Segments[0].Samples, 1920+512)
	require.Equal(t, samplesDuration(3200), res.Segments[0].StartedAt)
}

func TestSegmenterResetPreservesTimelineAndClearsState(t *testing.T) {
	seg, err := NewSegmenter(DefaultSegmenterConfig())
	require.NoError(t, err)
	frame := constFrame(512, 1)
	for range 2 {
		seg.Process(constFrame(512, 0), 0, 0)
	}
	seg.Reset()
	// Timeline still starts at 1024 processed samples, ring was cleared.
	for range 8 {
		seg.Process(frame, 0.9, 0)
	}
	var got []Segment
	for range 4 {
		res := seg.Process(constFrame(512, 0), 0, 0)
		got = append(got, res.Segments...)
	}
	require.Len(t, got, 1)
	require.Equal(t, samplesDuration(1024), got[0].StartedAt)
	require.Len(t, got[0].Samples, 8*512+512)

	// A partial speech followed by Reset is not stitched with later speech.
	seg2, err := NewSegmenter(DefaultSegmenterConfig())
	require.NoError(t, err)
	for range 4 {
		seg2.Process(frame, 0.9, 0)
	}
	seg2.Reset()
	for range 7 {
		seg2.Process(frame, 0.9, 0)
	}
	var discarded bool
	var segments []Segment
	for range 4 {
		res := seg2.Process(constFrame(512, 0), 0, 0)
		discarded = discarded || res.Discarded
		segments = append(segments, res.Segments...)
	}
	require.True(t, discarded)
	require.Empty(t, segments)
}

func rep(v float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func concat(parts ...[]float64) []float64 {
	var out []float64
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestSegmenterEmptyFrameIsIgnored(t *testing.T) {
	seg, err := NewSegmenter(DefaultSegmenterConfig())
	require.NoError(t, err)
	res := seg.Process(nil, 0.9, 0)
	require.Equal(t, ProcessResult{}, res)
	res = seg.Process([]float32{}, 0.9, 0)
	require.Equal(t, ProcessResult{}, res)

	// Empty frames neither advance the timeline nor drop the pending state.
	for range 8 {
		seg.Process(constFrame(512, 1), 0.9, 0)
	}
	var got []Segment
	for range 4 {
		res := seg.Process(constFrame(512, 0), 0, 0)
		got = append(got, res.Segments...)
	}
	require.Len(t, got, 1)
	require.Equal(t, time.Duration(0), got[0].StartedAt)
}

func TestSegmenterIncludesFullExitFrameWithZeroPad(t *testing.T) {
	cfg := DefaultSegmenterConfig()
	cfg.SpeechPad = 0
	seg, err := NewSegmenter(cfg)
	require.NoError(t, err)
	speech := constFrame(512, 1)
	for range 8 {
		seg.Process(speech, 0.9, 0)
	}
	exit := constFrame(512, 7)
	var got []Segment
	for i := range 4 {
		frame := constFrame(512, 0)
		if i == 0 {
			frame = exit
		}
		res := seg.Process(frame, 0, 0)
		got = append(got, res.Segments...)
	}
	require.Len(t, got, 1)
	require.Len(t, got[0].Samples, 8*512+512)
	tail := got[0].Samples[8*512:]
	require.Len(t, tail, 512)
	for _, sample := range tail {
		require.Equal(t, float32(7), sample)
	}
}

func TestMicSensitivityRMS(t *testing.T) {
	tests := []struct {
		db   int
		want float64
	}{
		{db: -80, want: 1e-4},
		{db: -50, want: 0.0031622776601683794},
		{db: -20, want: 0.1},
		{db: 0, want: 1},
	}
	for _, tc := range tests {
		require.InDelta(t, tc.want, micSensitivityRMS(tc.db), 1e-12, "db %d", tc.db)
	}
}

func TestSegmenterSensitivityGate(t *testing.T) {
	cfg := DefaultSegmenterConfig()
	cfg.SpeechPad = 30 * time.Millisecond
	minRMS := micSensitivityRMS(-50)

	t.Run("quiet frame below threshold does not start", func(t *testing.T) {
		seg, err := NewSegmenter(cfg)
		require.NoError(t, err)
		quiet := constFrame(512, 0.001)
		loud := constFrame(512, 0.01)
		for range 8 {
			res := seg.Process(quiet, 0.9, minRMS)
			require.False(t, res.SpeechStarted)
			require.Empty(t, res.Segments)
		}
		res := seg.Process(loud, 0.9, minRMS)
		require.True(t, res.SpeechStarted)
		// Pre-roll is kept from the quiet frame before the loud trigger.
		for range 7 {
			res = seg.Process(loud, 0.9, minRMS)
		}
		var segments []Segment
		for range 4 {
			res = seg.Process(constFrame(512, 0), 0, minRMS)
			segments = append(segments, res.Segments...)
		}
		require.Len(t, segments, 1)
		require.Equal(t, samplesDuration(8*512-480), segments[0].StartedAt)
		require.Len(t, segments[0].Samples, 480+8*512+512)
		for i := range 480 {
			require.InDelta(t, 0.001, segments[0].Samples[i], 1e-6)
		}
	})

	t.Run("boundary meets or exceeds threshold", func(t *testing.T) {
		seg, err := NewSegmenter(cfg)
		require.NoError(t, err)
		frame := constFrame(512, 0.5)
		res := seg.Process(frame, 0.9, 0.5)
		require.True(t, res.SpeechStarted)

		seg2, err := NewSegmenter(cfg)
		require.NoError(t, err)
		res = seg2.Process(frame, 0.9, math.Nextafter(0.5, 1))
		require.False(t, res.SpeechStarted)
	})

	t.Run("gate does not apply after speech started", func(t *testing.T) {
		seg, err := NewSegmenter(cfg)
		require.NoError(t, err)
		require.True(t, seg.Process(constFrame(512, 0.5), 0.9, minRMS).SpeechStarted)
		// Quiet frames above the exit probability keep speech continuing.
		for range 7 {
			res := seg.Process(constFrame(512, 0), 0.9, minRMS)
			require.False(t, res.Discarded)
			require.Empty(t, res.Segments)
		}
		var segments []Segment
		for range 4 {
			res := seg.Process(constFrame(512, 0), 0, minRMS)
			segments = append(segments, res.Segments...)
		}
		require.Len(t, segments, 1)
		require.Len(t, segments[0].Samples, 8*512+512)
	})

	t.Run("gate does not apply to trailing resumption", func(t *testing.T) {
		seg, err := NewSegmenter(cfg)
		require.NoError(t, err)
		require.True(t, seg.Process(constFrame(512, 0.5), 0.9, minRMS).SpeechStarted)
		// One trailing frame below the negative threshold, then a quiet frame
		// above the start threshold resumes speech without the RMS gate.
		seg.Process(constFrame(512, 0), 0.0, minRMS)
		require.False(t, seg.Process(constFrame(512, 0), 0.9, minRMS).SpeechStarted)
		for range 5 {
			seg.Process(constFrame(512, 0), 0.9, minRMS)
		}
		var segments []Segment
		for range 4 {
			res := seg.Process(constFrame(512, 0), 0, minRMS)
			segments = append(segments, res.Segments...)
		}
		require.Len(t, segments, 1)
		require.Len(t, segments[0].Samples, 8*512+512)
	})
}
