//go:build cgo

package bootstrap

import (
	"context"
	"log/slog"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	aecspeexdsp "github.com/lynvael/Lily/adapters/aec/speexdsp"
	"github.com/lynvael/Lily/internal/audio"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type gateLogRecord struct {
	msg   string
	attrs map[string]any
}

type gateLogHandler struct {
	mu      sync.Mutex
	records []gateLogRecord
}

func (h *gateLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *gateLogHandler) Handle(_ context.Context, r slog.Record) error {
	rec := gateLogRecord{msg: r.Message, attrs: map[string]any{}}
	r.Attrs(func(a slog.Attr) bool {
		rec.attrs[a.Key] = a.Value.Any()
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, rec)
	h.mu.Unlock()
	return nil
}

func (h *gateLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *gateLogHandler) WithGroup(string) slog.Handler      { return h }

func (h *gateLogHandler) gateReports() []gateLogRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []gateLogRecord
	for _, rec := range h.records {
		if rec.msg == "voice: aec gate" {
			out = append(out, rec)
		}
	}
	return out
}

type shadowVADFactory struct {
	mu        sync.Mutex
	threshold float64
	processed int
	recording bool
	recorded  [][]float32
}

func newShadowVADFactory(threshold float64) *shadowVADFactory {
	return &shadowVADFactory{threshold: threshold}
}

func (f *shadowVADFactory) setThreshold(v float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.threshold = v
}

func (f *shadowVADFactory) setRecording(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recording = on
}

func (f *shadowVADFactory) resetRecording() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recorded = nil
}

func (f *shadowVADFactory) processedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.processed
}

func (f *shadowVADFactory) recordedSnapshot() (count int, samples []float32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, frame := range f.recorded {
		samples = append(samples, frame...)
	}
	return len(f.recorded), samples
}

func (f *shadowVADFactory) New(context.Context) (voiceports.VoiceActivityDetector, error) {
	return &shadowVAD{factory: f}, nil
}

type shadowVAD struct{ factory *shadowVADFactory }

func (v *shadowVAD) FrameSize() int { return audio.FrameSize }

func (v *shadowVAD) ProcessFrame(ctx context.Context, frame []float32) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var sum float64
	for _, s := range frame {
		sum += float64(s) * float64(s)
	}
	rms := math.Sqrt(sum / float64(len(frame)))
	v.factory.mu.Lock()
	defer v.factory.mu.Unlock()
	v.factory.processed++
	if v.factory.recording {
		cp := make([]float32, len(frame))
		copy(cp, frame)
		v.factory.recorded = append(v.factory.recorded, cp)
	}
	if v.factory.threshold <= 0 {
		return 0, nil
	}
	if rms >= v.factory.threshold {
		return 1, nil
	}
	return 0, nil
}

func (v *shadowVAD) Reset() error { return nil }
func (v *shadowVAD) Close() error { return nil }

type aecGateScenarioResult struct {
	intervalFrameCount int
	intervalSamples    []float32
	transcripts        []string
	interruptions      []voiceapp.VoiceInterruptionEvent
	dialogueReqs       int
	gateReports        []gateLogRecord
}

// runAECGateScenario runs the same synthetic echo + double-talk scenario with
// the gate Off or Shadow (real SpeexDSP adapter) and returns the fixed
// pre-interruption capture interval samples plus STT/interruption outcomes and
// Shadow gate reports.
func runAECGateScenario(t *testing.T, gate *voiceapp.EchoGateConfig, requireSupported bool) aecGateScenarioResult {
	t.Helper()
	const (
		rate          = 48000
		block         = voiceports.EchoFrameSize
		lagSamples    = 48 * rate / 1000
		initialBlocks = 48 // 32 speech + 16 silence
		warmup        = 400
		echoInterval  = 64 // 16 blocks = 5 VAD frames exactly; 64 = 20 frames
		doubleTalk    = 120
		tailSilence   = 80
		totalBlocks   = initialBlocks + warmup + echoInterval + doubleTalk + tailSilence
		vadRMS        = 0.012
	)
	ctx := context.Background()
	handler := &gateLogHandler{}
	logger := slog.New(handler)
	sink := &e2eSink{}
	dialogue := &e2eDialogue{replies: []string{"Long answer.", "Done."}}
	sttFactory := &e2eSTTFactory{texts: []string{"hello", "stop"}}
	vadFactory := newShadowVADFactory(vadRMS)
	input := &e2eAudioInput{}
	output := &e2eAudioOutput{}

	opts := []voiceapp.Option{
		voiceapp.WithLogger(logger),
		voiceapp.WithEventSink(sink),
	}
	if gate != nil {
		opts = append(opts, voiceapp.WithEchoGate(*gate))
	}
	svc, err := voiceapp.NewService(ctx, voiceapp.Dependencies{
		Conversations: dialogue,
		Profiles:      e2ePrefs{},
		Preferences:   e2ePrefs{},
		Interruptions: unconfiguredInterruption{},
		Transcribers:  sttFactory,
		Synthesizers:  e2eTTSFactory{},
		VAD:           vadFactory,
		AudioInput:    input,
		AudioOutput:   output,
		Echo:          aecspeexdsp.NewFactory(),
	}, opts...)
	require.NoError(t, err)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, svc.Stop(stopCtx))
	})

	waitFor := func(desc string, cond func() bool) {
		t.Helper()
		require.Eventually(t, cond, 5*time.Second, time.Millisecond, desc)
	}
	lastState := func() (voiceapp.VoiceStateEvent, bool) {
		states, _, _ := sink.snapshot()
		if len(states) == 0 {
			return voiceapp.VoiceStateEvent{}, false
		}
		return states[len(states)-1], true
	}
	waitState := func(want domain.VoiceState) {
		t.Helper()
		waitFor("state "+string(want), func() bool {
			ev, ok := lastState()
			return ok && ev.State == want && ev.Error == ""
		})
	}

	// 480-sample 48k blocks become 160 16k samples; 16 blocks add exactly five
	// 512-sample VAD frames regardless of framer phase.
	framesForBlocks := func(blocks int) int {
		return blocks * block / 3 / audio.FrameSize
	}
	barrier := func(expected int) {
		t.Helper()
		waitFor("explicit VAD frame-consumption barrier", func() bool {
			stream := input.current()
			if stream == nil || stream.pending() != 0 {
				return false
			}
			return vadFactory.processedCount() == expected
		})
	}

	dialogue.setVoice(svc)
	require.NoError(t, svc.EnableMic(ctx))
	waitState(domain.VoiceListening)
	stream := input.current()
	require.NotNil(t, stream)

	speech := make([]float32, 32*block)
	for i := range speech {
		t := float64(i) / rate
		speech[i] = float32(0.15*math.Sin(2*math.Pi*220*t) +
			0.1*math.Sin(2*math.Pi*660*t) + 0.08*math.Sin(2*math.Pi*1320*t))
	}
	initialFrames := vadFactory.processedCount()
	pushed := 0
	pushAndWait := func(samples []float32) {
		require.True(t, stream.push(samples))
		pushed += len(samples)
		want := initialFrames + (pushed/3)/audio.FrameSize
		waitFor("vad caught up", func() bool {
			return vadFactory.processedCount() >= want
		})
	}
	for i := 0; i < 32; i++ {
		pushAndWait(speech[i*block : (i+1)*block])
	}
	chunk := make([]float32, block)
	for i := 0; i < 16; i++ {
		pushAndWait(chunk)
	}
	expectedProcessed := initialFrames + framesForBlocks(initialBlocks)
	barrier(expectedProcessed)

	waitState(domain.VoiceSpeaking)
	waitFor("first dialogue request", func() bool { return len(dialogue.requestSnapshot()) == 1 })
	waitFor("playback stream open", func() bool {
		reqs, _ := output.snapshot()
		return len(reqs) >= 1
	})
	reqs, _ := output.snapshot()
	playReq := reqs[len(reqs)-1]
	require.NotNil(t, playReq.Reference)
	ring, ok := playReq.Reference.(*audio.ReferenceRing)
	require.True(t, ok)

	refTrack := e2eSpeechLike((totalBlocks+10)*block, 7)
	noiseTrack := e2eWhiteNoise((totalBlocks+10)*block, 0.001, 11)
	nearTrack := e2eSpeechLike((totalBlocks+10)*block, 99)
	interleaved := make([]float32, 2*block)
	pushBlock := func(blockIndex int, nearGain float64) {
		t0 := blockIndex * block
		refBlock := refTrack[t0 : t0+block]
		for ring.Stats().Buffered > 20000 {
			time.Sleep(time.Millisecond)
		}
		for i, v := range refBlock {
			interleaved[2*i] = v
			interleaved[2*i+1] = v
		}
		playReq.Reference.PushRender(interleaved)
		mic := make([]float32, block)
		for i := range mic {
			idx := t0 + i
			var echo float64
			if idx >= lagSamples {
				x := float64(refTrack[idx-lagSamples])
				echo = 0.25 * math.Tanh(4*x) / math.Tanh(4*0.4) * 0.4
			}
			v := echo + float64(noiseTrack[idx])
			if nearGain > 0 {
				v += nearGain * float64(nearTrack[idx])
			}
			mic[i] = float32(v)
		}
		require.True(t, stream.push(mic))
	}
	pushExactRange := func(start, count, baseProcessed int, nearGain float64) {
		for i := 0; i < count; i++ {
			pushBlock(start+i, nearGain)
			if (i+1)%16 == 0 {
				barrier(baseProcessed + framesForBlocks(i+1))
			}
		}
	}
	pushRangeNoBarrier := func(start, count int, nearGain float64) {
		for i := 0; i < count; i++ {
			pushBlock(start+i, nearGain)
		}
	}

	// Warm-up while VAD is disarmed; in Shadow mode this is where calibration,
	// lag confirmation and supported evidence windows form.
	vadFactory.setThreshold(0)
	pushExactRange(initialBlocks, warmup, expectedProcessed, 0)
	expectedProcessed += framesForBlocks(warmup)
	barrier(expectedProcessed)
	if requireSupported {
		waitFor("supported shadow gate window", func() bool {
			for _, rec := range handler.gateReports() {
				fresh, _ := rec.attrs["fresh_frames"].(int64)
				supported, _ := rec.attrs["supported_frames"].(int64)
				if fresh > 0 && supported > 0 {
					return true
				}
			}
			return false
		})
	}

	// Fixed capture interval before the near-end transition: record actual VAD
	// frames/samples and wait for the exact frame-consumption barrier.
	vadFactory.resetRecording()
	vadFactory.setRecording(true)
	vadFactory.setThreshold(vadRMS)
	echoBase := expectedProcessed
	pushExactRange(initialBlocks+warmup, echoInterval, echoBase, 0)
	expectedProcessed = echoBase + framesForBlocks(echoInterval)
	barrier(expectedProcessed)
	vadFactory.setRecording(false)
	intervalFrameCount, intervalSamples := vadFactory.recordedSnapshot()

	_, _, interruptions := sink.snapshot()
	require.Empty(t, interruptions, "echo interval must not trigger an interruption")

	// Near-end double-talk after the fixed interval: audio outcome assertions
	// below are separate from the fixed-interval sample parity check.
	pushRangeNoBarrier(initialBlocks+warmup+echoInterval, doubleTalk, 1.0)
	pushRangeNoBarrier(initialBlocks+warmup+echoInterval+doubleTalk, tailSilence, 0)
	waitFor("barge-in interruption", func() bool {
		_, _, got := sink.snapshot()
		return len(got) >= 1
	})
	waitFor("barge-in batch sent", func() bool { return len(dialogue.requestSnapshot()) >= 2 })

	_, transcripts, interruptions := sink.snapshot()
	outTranscripts := make([]string, len(transcripts))
	for i := range transcripts {
		outTranscripts[i] = transcripts[i].Text
	}
	return aecGateScenarioResult{
		intervalFrameCount: intervalFrameCount,
		intervalSamples:    intervalSamples,
		transcripts:        outTranscripts,
		interruptions:      interruptions,
		dialogueReqs:       len(dialogue.requestSnapshot()),
		gateReports:        handler.gateReports(),
	}
}

// TestAECGateShadowDoesNotAffectAudioOrSTT is the Shadow-only cgo bootstrap
// regression: compared with Off, the real-adapter Shadow gate leaves the fixed
// pre-interruption capture interval sample-identical and keeps STT/interruption
// outcomes unchanged, while observably reporting supported/fresh counters.
func TestAECGateShadowDoesNotAffectAudioOrSTT(t *testing.T) {
	off := runAECGateScenario(t, nil, false)
	shadowCfg := voiceapp.EchoGateConfig{
		Mode:                      voiceapp.EchoGateShadow,
		CoherenceThreshold:        0.6,
		CoherenceReleaseThreshold: 0.05,
		SilenceFloorRMS:           0.002,
		OnsetFrames:               1,
		HoldFrames:                0,
	}
	shadow := runAECGateScenario(t, &shadowCfg, true)

	// Fixed capture interval: exact frame count and actual samples, no tolerance.
	require.Equal(t, 20, off.intervalFrameCount)
	require.Equal(t, off.intervalFrameCount, shadow.intervalFrameCount)
	require.Equal(t, off.intervalSamples, shadow.intervalSamples, "fixed-interval samples must be bit-identical")
	require.NotEmpty(t, off.intervalSamples)
	nonZero := false
	for _, v := range off.intervalSamples {
		if v != 0 {
			nonZero = true
			break
		}
	}
	require.True(t, nonZero, "fixed interval must contain recorded microphone audio")

	// STT and interruption outcomes are asserted separately for each mode.
	for _, tc := range []struct {
		name string
		res  aecGateScenarioResult
	}{
		{name: "off", res: off},
		{name: "shadow", res: shadow},
	} {
		require.Equal(t, []string{"hello", "stop"}, tc.res.transcripts, tc.name)
		require.Equal(t, 2, tc.res.dialogueReqs, tc.name)
		require.Len(t, tc.res.interruptions, 1, tc.name)
		require.Equal(t, domain.InterruptionYield, tc.res.interruptions[0].Decision, tc.name)
		require.Equal(t, "stop", tc.res.interruptions[0].Transcript, tc.name)
	}

	// Off emits no gate reports; Shadow emits supported/fresh counters and
	// never claims gated frames or muting.
	require.Empty(t, off.gateReports)
	require.NotEmpty(t, shadow.gateReports)
	supportedWindow := false
	for _, rec := range shadow.gateReports {
		mode, _ := rec.attrs["mode"].(string)
		require.Equal(t, "shadow", mode)
		gated, _ := rec.attrs["gated_frames"].(int64)
		require.Zero(t, gated, "Shadow must never report gated frames")
		require.Equal(t, int64(250), rec.attrs["evidence_window_ms"])
		require.Equal(t, int64(10), rec.attrs["evidence_interval_ms"])
		fresh, _ := rec.attrs["fresh_frames"].(int64)
		supported, _ := rec.attrs["supported_frames"].(int64)
		would, _ := rec.attrs["would_gate_frames"].(int64)
		if fresh > 0 && supported > 0 && would > 0 {
			supportedWindow = true
		}
	}
	require.True(t, supportedWindow, "Shadow must report supported fresh evidence counters")
}
