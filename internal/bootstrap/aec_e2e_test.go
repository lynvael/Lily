//go:build cgo

package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	aecspeexdsp "github.com/lynvael/Lily/adapters/aec/speexdsp"
	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type e2eSink struct {
	mu            sync.Mutex
	states        []voiceapp.VoiceStateEvent
	transcripts   []voiceapp.VoiceTranscriptEvent
	interruptions []voiceapp.VoiceInterruptionEvent
}

func (s *e2eSink) VoiceState(ev voiceapp.VoiceStateEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.states = append(s.states, ev)
}

func (s *e2eSink) VoiceTranscript(ev voiceapp.VoiceTranscriptEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.transcripts = append(s.transcripts, ev)
}

func (s *e2eSink) VoiceInterruption(ev voiceapp.VoiceInterruptionEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interruptions = append(s.interruptions, ev)
}

func (s *e2eSink) snapshot() (states []voiceapp.VoiceStateEvent, transcripts []voiceapp.VoiceTranscriptEvent, interruptions []voiceapp.VoiceInterruptionEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]voiceapp.VoiceStateEvent(nil), s.states...),
		append([]voiceapp.VoiceTranscriptEvent(nil), s.transcripts...),
		append([]voiceapp.VoiceInterruptionEvent(nil), s.interruptions...)
}

type e2eVoiceHandler interface {
	HandleReplyEvent(voiceports.DialogueEvent)
	HandleReplySettled(string, error)
}

type e2eDialogue struct {
	mu        sync.Mutex
	requests  [][]string
	replies   []string
	nextMsg   int
	voice     e2eVoiceHandler
	cancelled []string
}

func (d *e2eDialogue) setVoice(voice e2eVoiceHandler) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.voice = voice
}

func (d *e2eDialogue) SendMessages(_ context.Context, texts []string, _ string) (string, error) {
	d.mu.Lock()
	d.requests = append(d.requests, append([]string(nil), texts...))
	reply := d.replies[min(len(d.requests)-1, len(d.replies)-1)]
	d.nextMsg++
	msgID := fmt.Sprintf("msg_%d", d.nextMsg)
	voice := d.voice
	d.mu.Unlock()
	if voice != nil {
		go func() {
			voice.HandleReplyEvent(voiceports.DialogueEvent{
				Kind: voiceports.DialogueStarted, MessageID: msgID,
				Speech: &voiceports.DialogueSpeech{Signal: voiceports.SpeechSignalFirstRound, Round: 1},
			})
			voice.HandleReplyEvent(voiceports.DialogueEvent{Kind: voiceports.DialogueDelta, MessageID: msgID, Delta: reply})
			voice.HandleReplyEvent(voiceports.DialogueEvent{
				Kind: voiceports.DialogueDone, MessageID: msgID, Text: reply,
				Speech: &voiceports.DialogueSpeech{Signal: voiceports.SpeechSignalFinal, FinalText: reply, AlreadyStreamed: true},
			})
			voice.HandleReplySettled(msgID, nil)
		}()
	}
	return msgID, nil
}

func (d *e2eDialogue) AppendUserMessages(_ context.Context, texts []string) ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ids := make([]string, len(texts))
	for i := range ids {
		d.nextMsg++
		ids[i] = fmt.Sprintf("msg_%d", d.nextMsg)
	}
	return ids, nil
}

func (d *e2eDialogue) CancelReply(_ context.Context, replyID string) error {
	d.mu.Lock()
	d.cancelled = append(d.cancelled, replyID)
	voice := d.voice
	d.mu.Unlock()
	if voice != nil {
		go func() {
			voice.HandleReplyEvent(voiceports.DialogueEvent{Kind: voiceports.DialogueCancelled, MessageID: replyID})
			voice.HandleReplySettled(replyID, nil)
		}()
	}
	return nil
}

func (d *e2eDialogue) requestSnapshot() [][]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([][]string, len(d.requests))
	for i := range d.requests {
		out[i] = append([]string(nil), d.requests[i]...)
	}
	return out
}

type e2ePrefs struct{}

func (e2ePrefs) ActiveSTTProfile(context.Context) (engines.ProfileID, error) {
	return "stt", nil
}

func (e2ePrefs) ActiveTTSProfile(context.Context) (engines.ProfileID, error) {
	return "tts", nil
}

func (e2ePrefs) CapturePreferences(context.Context) (voiceports.CapturePreferences, error) {
	return voiceports.CapturePreferences{
		BargeIn:          true,
		MicSensitivityDb: voiceports.DefaultMicSensitivityDb,
	}, nil
}

func (e2ePrefs) MicrophoneEnabled(context.Context) (bool, error) { return true, nil }

func (e2ePrefs) LilyVoiceEnabled(context.Context) (bool, error) { return true, nil }

func (e2ePrefs) PlaybackVolume(context.Context) (float64, error) { return 1, nil }

func (e2ePrefs) TTSVoice(context.Context) (string, error) { return "", nil }

func (e2ePrefs) TTSPhraseLimitRunes(context.Context) (int, error) { return 120, nil }

func (e2ePrefs) NoiseSuppression(context.Context) (voiceports.NoiseSuppression, error) {
	return voiceports.NoiseSuppression{Enabled: true, Db: 15}, nil
}

func (e2ePrefs) AudioInputDevice(context.Context) (string, error)  { return "", nil }
func (e2ePrefs) AudioOutputDevice(context.Context) (string, error) { return "", nil }

type e2eSTTFactory struct {
	mu    sync.Mutex
	texts []string
	calls int
}

func (f *e2eSTTFactory) Build(context.Context, engines.ProfileID) (voiceports.Transcriber, error) {
	return &e2eTranscriber{factory: f}, nil
}

type e2eTranscriber struct{ factory *e2eSTTFactory }

func (t *e2eTranscriber) Transcribe(ctx context.Context, _ voiceports.TranscribeRequest) (voiceports.Transcript, error) {
	if err := ctx.Err(); err != nil {
		return voiceports.Transcript{}, err
	}
	t.factory.mu.Lock()
	defer t.factory.mu.Unlock()
	idx := min(t.factory.calls, len(t.factory.texts)-1)
	t.factory.calls++
	return voiceports.Transcript{Text: t.factory.texts[idx]}, nil
}

func (t *e2eTranscriber) Close() error { return nil }

type e2eTTSFactory struct{}

func (e2eTTSFactory) Build(context.Context, engines.ProfileID) (voiceports.Synthesizer, error) {
	return e2eSynthesizer{}, nil
}

type e2eSynthesizer struct{}

func (e2eSynthesizer) Synthesize(ctx context.Context, _ voiceports.SynthesizeRequest) (voiceports.AudioClip, error) {
	if err := ctx.Err(); err != nil {
		return voiceports.AudioClip{}, err
	}
	return voiceports.AudioClip{Samples: make([]float32, 480), SampleRate: 48000, Channels: 1}, nil
}

func (e2eSynthesizer) Close() error { return nil }

type e2eVADFactory struct {
	mu        sync.Mutex
	threshold float64
	processed int
	frames    int
	above     int
	maxRMS    float64
	resets    int
}

func newE2EVADFactory(threshold float64) *e2eVADFactory {
	return &e2eVADFactory{threshold: threshold}
}

func (f *e2eVADFactory) setThreshold(v float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.threshold = v
}

func (f *e2eVADFactory) resetStats() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.frames = 0
	f.above = 0
	f.maxRMS = 0
}

func (f *e2eVADFactory) stats() (processed, frames, above int, maxRMS float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.processed, f.frames, f.above, f.maxRMS
}

func (f *e2eVADFactory) New(context.Context) (voiceports.VoiceActivityDetector, error) {
	return &e2eVAD{factory: f}, nil
}

type e2eVAD struct{ factory *e2eVADFactory }

func (v *e2eVAD) FrameSize() int { return audio.FrameSize }

func (v *e2eVAD) ProcessFrame(ctx context.Context, frame []float32) (float64, error) {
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
	if v.factory.threshold <= 0 {
		return 0, nil
	}
	v.factory.frames++
	if rms > v.factory.maxRMS {
		v.factory.maxRMS = rms
	}
	if rms >= v.factory.threshold {
		v.factory.above++
		return 1, nil
	}
	return 0, nil
}

func (v *e2eVAD) Reset() error {
	v.factory.mu.Lock()
	defer v.factory.mu.Unlock()
	v.factory.resets++
	return nil
}

func (v *e2eVAD) Close() error { return nil }

type e2eAudioInput struct {
	mu     sync.Mutex
	reqs   []voiceports.CaptureRequest
	stream *e2eCaptureStream
}

func (a *e2eAudioInput) OpenCapture(_ context.Context, req voiceports.CaptureRequest) (voiceports.CaptureStream, error) {
	stream := &e2eCaptureStream{
		info:   voiceports.CaptureInfo{SampleRate: 48000, Channels: 1},
		frames: make(chan voiceports.AudioFrame, 4096),
		done:   make(chan struct{}),
	}
	a.mu.Lock()
	a.reqs = append(a.reqs, req)
	a.stream = stream
	a.mu.Unlock()
	return stream, nil
}

func (a *e2eAudioInput) requestSnapshot() []voiceports.CaptureRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]voiceports.CaptureRequest(nil), a.reqs...)
}

func (a *e2eAudioInput) current() *e2eCaptureStream {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stream
}

type e2eCaptureStream struct {
	info     voiceports.CaptureInfo
	frames   chan voiceports.AudioFrame
	done     chan struct{}
	closeOne sync.Once
}

func (s *e2eCaptureStream) Info() voiceports.CaptureInfo { return s.info }

func (s *e2eCaptureStream) Read(ctx context.Context) (voiceports.AudioFrame, error) {
	select {
	case <-s.done:
		return voiceports.AudioFrame{}, errors.New("test: capture closed")
	case <-ctx.Done():
		return voiceports.AudioFrame{}, ctx.Err()
	case frame := <-s.frames:
		return frame, nil
	}
}

func (s *e2eCaptureStream) Close() error {
	s.closeOne.Do(func() { close(s.done) })
	return nil
}

func (s *e2eCaptureStream) push(samples []float32) bool {
	cp := append([]float32(nil), samples...)
	select {
	case s.frames <- voiceports.AudioFrame{Samples: cp, SampleRate: s.info.SampleRate, Channels: s.info.Channels}:
		return true
	case <-s.done:
		return false
	}
}

func (s *e2eCaptureStream) pending() int { return len(s.frames) }

type e2eAudioOutput struct {
	mu      sync.Mutex
	reqs    []voiceports.PlaybackRequest
	streams []*e2ePlaybackStream
}

func (o *e2eAudioOutput) OpenPlayback(_ context.Context, req voiceports.PlaybackRequest) (voiceports.PlaybackStream, error) {
	stream := &e2ePlaybackStream{
		info:   voiceports.PlaybackInfo{SampleRate: 48000, Channels: 2},
		closed: make(chan struct{}),
	}
	o.mu.Lock()
	o.reqs = append(o.reqs, req)
	o.streams = append(o.streams, stream)
	o.mu.Unlock()
	return stream, nil
}

func (o *e2eAudioOutput) snapshot() ([]voiceports.PlaybackRequest, []*e2ePlaybackStream) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]voiceports.PlaybackRequest(nil), o.reqs...),
		append([]*e2ePlaybackStream(nil), o.streams...)
}

type e2ePlaybackStream struct {
	info    voiceports.PlaybackInfo
	closed  chan struct{}
	closeOn sync.Once
	writes  atomic.Int64
}

func (s *e2ePlaybackStream) Info() voiceports.PlaybackInfo { return s.info }

func (s *e2ePlaybackStream) Write(ctx context.Context, _ []float32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.writes.Add(1)
	return nil
}

func (s *e2ePlaybackStream) SetVolume(float64) error { return nil }

func (s *e2ePlaybackStream) Drain(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.closed:
		return errors.New("test: playback stream closed")
	}
}

func (s *e2ePlaybackStream) Close() error {
	s.closeOn.Do(func() { close(s.closed) })
	return nil
}

func e2eSpeechLike(n int, seed uint64) []float32 {
	rng := rand.New(rand.NewPCG(seed, 0x5EED))
	out := make([]float32, n)
	var lp, peak float64
	for i := range out {
		ts := float64(i) / 48000
		white := rng.Float64()*2 - 1
		lp += 0.35 * (white - lp)
		env := 0.15 + 0.85*math.Pow(0.5-0.5*math.Cos(2*math.Pi*2.9*ts), 2)
		v := lp * env
		out[i] = float32(v)
		peak = math.Max(peak, math.Abs(v))
	}
	if peak > 0 {
		scale := 0.4 / peak
		for i := range out {
			out[i] = float32(float64(out[i]) * scale)
		}
	}
	return out
}

func e2eWhiteNoise(n int, amplitude float64, seed uint64) []float32 {
	rng := rand.New(rand.NewPCG(seed, 0xA1C0))
	out := make([]float32, n)
	for i := range out {
		out[i] = float32(amplitude * (rng.Float64()*2 - 1))
	}
	return out
}

// TestAECEndToEndWithRealAdapter wires the real SpeexDSP adapter into the
// voice service with fake audio streams and synthetic speaker echo:
//   - a speaking turn with echo only stays uninterrupted (no barge-in or
//     transcript after the VAD energy threshold is armed),
//   - double-talk (near-end speech over the echo) triggers barge-in.
func TestAECEndToEndWithRealAdapter(t *testing.T) {
	const (
		rate        = 48000
		block       = voiceports.EchoFrameSize
		lagSamples  = 48 * rate / 1000
		warmup      = 150
		echoOnly    = 350
		doubleTalk  = 120
		tailSilence = 60
		totalBlocks = warmup + echoOnly + doubleTalk + tailSilence
		vadRMS      = 0.012
	)
	ctx := context.Background()
	sink := &e2eSink{}
	dialogue := &e2eDialogue{replies: []string{"Long answer.", "Done."}}
	sttFactory := &e2eSTTFactory{texts: []string{"hello", "stop"}}
	vadFactory := newE2EVADFactory(vadRMS)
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
	waitCaptureIdle := func() {
		t.Helper()
		stream := input.current()
		require.NotNil(t, stream)
		waitFor("capture drained", func() bool { return stream.pending() == 0 })
		prev := -1
		stable := 0
		waitFor("capture pipeline idle", func() bool {
			processed, _, _, _ := vadFactory.stats()
			if processed != prev {
				prev = processed
				stable = 0
				return false
			}
			stable++
			return stable >= 20
		})
	}

	dialogue.setVoice(svc)
	require.NoError(t, svc.EnableMic(ctx))
	waitState(domain.VoiceListening)
	require.Equal(t, []voiceports.CaptureRequest{{SampleRate: 48000, Channels: 1}}, input.requestSnapshot())
	stream := input.current()
	require.NotNil(t, stream)

	// Initial user turn: 10 speech VAD frames (harmonic speech-like tone) +
	// 5 silence frames through the 48 kHz capture path -> STT "hello" ->
	// reply opens playback and blocks in Drain, keeping the session speaking.
	speech := make([]float32, 32*block)
	for i := range speech {
		t := float64(i) / rate
		speech[i] = float32(0.15*math.Sin(2*math.Pi*220*t) +
			0.1*math.Sin(2*math.Pi*660*t) + 0.08*math.Sin(2*math.Pi*1320*t))
	}
	initialFrames := 0
	if processed, _, _, _ := vadFactory.stats(); processed > 0 {
		initialFrames = processed
	}
	pushed := 0
	pushAndWait := func(samples []float32) {
		require.True(t, stream.push(samples))
		pushed += len(samples)
		want := initialFrames + (pushed/3)/audio.FrameSize
		waitFor("vad caught up", func() bool {
			processed, _, _, _ := vadFactory.stats()
			return processed >= want
		})
	}
	for i := 0; i < 32; i++ {
		pushAndWait(speech[i*block : (i+1)*block])
	}
	chunk := make([]float32, block)
	for i := 0; i < 16; i++ {
		pushAndWait(chunk)
	}
	waitState(domain.VoiceSpeaking)
	waitFor("first dialogue request", func() bool { return len(dialogue.requestSnapshot()) == 1 })
	waitFor("playback stream open", func() bool {
		reqs, _ := output.snapshot()
		return len(reqs) >= 1
	})
	waitCaptureIdle()
	reqs, _ := output.snapshot()
	require.NotEmpty(t, reqs)
	playReq := reqs[len(reqs)-1]
	require.NotNil(t, playReq.Reference)
	ring, ok := playReq.Reference.(*audio.ReferenceRing)
	require.True(t, ok)
	require.Equal(t, 48000, ring.Capacity())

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
	pushRange := func(start, count int, nearGain float64) {
		baseProcessed, _, _, _ := vadFactory.stats()
		for i := 0; i < count; i++ {
			pushBlock(start+i, nearGain)
			if (i+1)%16 == 0 {
				want := baseProcessed + ((i+1)*block/3)/audio.FrameSize
				waitFor("vad caught up", func() bool {
					processed, _, _, _ := vadFactory.stats()
					return processed >= want
				})
			}
		}
	}

	// Warm-up: let the adaptive filter and NCC alignment converge while the
	// VAD threshold is disarmed (returns 0), then arm it for echo-only.
	vadFactory.setThreshold(0)
	pushRange(0, warmup, 0)
	waitCaptureIdle()
	vadFactory.resetStats()
	vadFactory.setThreshold(vadRMS)
	pushRange(warmup, echoOnly, 0)
	waitCaptureIdle()
	_, frames, above, maxRMS := vadFactory.stats()
	t.Logf("echo-only: %d VAD frames, %d above %.3f RMS, max frame RMS %.4f", frames, above, vadRMS, maxRMS)
	require.Positive(t, frames, "echo-only phase must produce VAD frames")
	require.Zero(t, above, "echo-only residual must stay below the VAD threshold")
	_, transcripts, interruptions := sink.snapshot()
	require.Empty(t, interruptions, "echo-only must not barge in")
	require.Len(t, transcripts, 1)
	require.Len(t, dialogue.requestSnapshot(), 1)
	require.Equal(t, domain.VoiceSpeaking, svc.GetVoiceStatus().State)

	// Double-talk: near-end speech over the echo triggers barge-in.
	pushRange(warmup+echoOnly, doubleTalk, 1.0)
	pushRange(warmup+echoOnly+doubleTalk, tailSilence, 0)
	waitFor("barge-in interruption", func() bool {
		_, _, got := sink.snapshot()
		return len(got) >= 1
	})
	_, _, interruptions = sink.snapshot()
	require.Equal(t, domain.InterruptionYield, interruptions[0].Decision)
	require.Equal(t, "stop", interruptions[0].Transcript)
	waitFor("barge-in batch sent", func() bool { return len(dialogue.requestSnapshot()) >= 2 })
}
