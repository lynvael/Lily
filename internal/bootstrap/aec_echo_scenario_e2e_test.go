//go:build cgo

package bootstrap

import (
	"context"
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

type scenarioVADFactory struct {
	mu        sync.Mutex
	threshold float64
	processed int
	recording bool
	recorded  [][]float32
}

func newScenarioVADFactory(threshold float64) *scenarioVADFactory {
	return &scenarioVADFactory{threshold: threshold}
}

func (f *scenarioVADFactory) setThreshold(v float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.threshold = v
}

func (f *scenarioVADFactory) setRecording(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recording = on
}

func (f *scenarioVADFactory) resetRecording() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recorded = nil
}

func (f *scenarioVADFactory) processedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.processed
}

func (f *scenarioVADFactory) recordedSnapshot() (count int, samples []float32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, frame := range f.recorded {
		samples = append(samples, frame...)
	}
	return len(f.recorded), samples
}

func (f *scenarioVADFactory) New(context.Context) (voiceports.VoiceActivityDetector, error) {
	return &scenarioVAD{factory: f}, nil
}

type scenarioVAD struct{ factory *scenarioVADFactory }

func (v *scenarioVAD) FrameSize() int { return audio.FrameSize }

func (v *scenarioVAD) ProcessFrame(ctx context.Context, frame []float32) (float64, error) {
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

func (v *scenarioVAD) Reset() error { return nil }
func (v *scenarioVAD) Close() error { return nil }

type aecScenarioResult struct {
	intervalFrameCount int
	intervalSamples    []float32
	transcripts        []string
	interruptions      []voiceapp.VoiceInterruptionEvent
	dialogueReqs       int
}

// runAECScenario runs synthetic echo + double-talk through the voice service
// with the real SpeexDSP adapter, returning the fixed pre-interruption capture
// interval samples plus STT and interruption outcomes.
func runAECScenario(t *testing.T) aecScenarioResult {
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
	sink := &e2eSink{}
	dialogue := &e2eDialogue{replies: []string{"Long answer.", "Done."}}
	sttFactory := &e2eSTTFactory{texts: []string{"hello", "stop"}}
	vadFactory := newScenarioVADFactory(vadRMS)
	input := &e2eAudioInput{}
	output := &e2eAudioOutput{}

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
	}, voiceapp.WithLogger(discardLogger()), voiceapp.WithEventSink(sink))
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

	// Warm-up while VAD is disarmed: calibration and the adaptive filter
	// converge before the armed echo interval.
	vadFactory.setThreshold(0)
	pushExactRange(initialBlocks, warmup, expectedProcessed, 0)
	expectedProcessed += framesForBlocks(warmup)
	barrier(expectedProcessed)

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

	// Near-end double-talk after the fixed interval triggers barge-in.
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
	return aecScenarioResult{
		intervalFrameCount: intervalFrameCount,
		intervalSamples:    intervalSamples,
		transcripts:        outTranscripts,
		interruptions:      interruptions,
		dialogueReqs:       len(dialogue.requestSnapshot()),
	}
}

// TestAECRealAdapterEchoIntervalAndBargeIn is the real-adapter cgo bootstrap
// regression: a fixed echo-only interval keeps the expected VAD frame count
// with recorded audio and no interruption, and near-end double-talk yields the
// STT transcripts and a barge-in interruption.
func TestAECRealAdapterEchoIntervalAndBargeIn(t *testing.T) {
	res := runAECScenario(t)

	require.Equal(t, 20, res.intervalFrameCount)
	require.NotEmpty(t, res.intervalSamples)
	nonZero := false
	for _, v := range res.intervalSamples {
		if v != 0 {
			nonZero = true
			break
		}
	}
	require.True(t, nonZero, "fixed interval must contain recorded microphone audio")
	require.Equal(t, []string{"hello", "stop"}, res.transcripts)
	require.Equal(t, 2, res.dialogueReqs)
	require.Len(t, res.interruptions, 1)
	require.Equal(t, domain.InterruptionYield, res.interruptions[0].Decision)
	require.Equal(t, "stop", res.interruptions[0].Transcript)
}
