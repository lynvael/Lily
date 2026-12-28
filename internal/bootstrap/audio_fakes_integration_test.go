//go:build integration

package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
	"sync/atomic"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type intgAudioInput struct {
	mu     sync.Mutex
	info   voiceports.CaptureInfo
	reqs   []voiceports.CaptureRequest
	stream *intgCaptureStream
}

func newIntgAudioInput(sampleRate, channels int) *intgAudioInput {
	return &intgAudioInput{info: voiceports.CaptureInfo{SampleRate: sampleRate, Channels: channels}}
}

func (a *intgAudioInput) OpenCapture(
	_ context.Context,
	req voiceports.CaptureRequest,
) (voiceports.CaptureStream, error) {
	info := a.info
	if info.SampleRate == 0 {
		info.SampleRate = audio.FrameRate
	}
	if info.Channels == 0 {
		info.Channels = 1
	}
	stream := newIntgCaptureStream(info)
	a.mu.Lock()
	a.reqs = append(a.reqs, req)
	a.stream = stream
	a.mu.Unlock()
	return stream, nil
}

func (a *intgAudioInput) current() *intgCaptureStream {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stream
}

type intgCaptureStream struct {
	info      voiceports.CaptureInfo
	frames    chan voiceports.AudioFrame
	done      chan struct{}
	closeOnce sync.Once
}

func newIntgCaptureStream(info voiceports.CaptureInfo) *intgCaptureStream {
	return &intgCaptureStream{
		info:   info,
		frames: make(chan voiceports.AudioFrame, 4096),
		done:   make(chan struct{}),
	}
}

func (s *intgCaptureStream) Info() voiceports.CaptureInfo { return s.info }

func (s *intgCaptureStream) Read(ctx context.Context) (voiceports.AudioFrame, error) {
	select {
	case <-s.done:
		return voiceports.AudioFrame{}, errors.New("integration: capture stream closed")
	case <-ctx.Done():
		return voiceports.AudioFrame{}, ctx.Err()
	case frame := <-s.frames:
		return frame, nil
	}
}

func (s *intgCaptureStream) Close() error {
	s.closeOnce.Do(func() { close(s.done) })
	return nil
}

func (s *intgCaptureStream) push(ctx context.Context, frame voiceports.AudioFrame) bool {
	select {
	case s.frames <- frame:
		return true
	case <-s.done:
		return false
	case <-ctx.Done():
		return false
	}
}

func pushIntegrationAudioFrames(
	ctx context.Context,
	stream *intgCaptureStream,
	samples []float32,
	sampleRate int,
) bool {
	for offset := 0; offset < len(samples); offset += audio.FrameSize {
		end := min(offset+audio.FrameSize, len(samples))
		frame := make([]float32, audio.FrameSize)
		copy(frame, samples[offset:end])
		if !stream.push(ctx, voiceports.AudioFrame{
			Samples:    frame,
			SampleRate: sampleRate,
			Channels:   1,
		}) {
			return false
		}
	}
	return true
}

func pushIntegrationSilenceFrames(ctx context.Context, stream *intgCaptureStream, count int) bool {
	silence := make([]float32, audio.FrameSize)
	for range count {
		if !stream.push(ctx, voiceports.AudioFrame{
			Samples:    silence,
			SampleRate: audio.FrameRate,
			Channels:   1,
		}) {
			return false
		}
	}
	return true
}

func integrationSpeechSamples(frames int) []float32 {
	samples := make([]float32, frames*audio.FrameSize)
	for i := range samples {
		samples[i] = float32(0.3 * math.Sin(2*math.Pi*440*float64(i)/float64(audio.FrameRate)))
	}
	return samples
}

type intgVADFactory struct {
	mu        sync.Mutex
	threshold float64
}

func newIntgVADFactory(threshold float64) *intgVADFactory {
	return &intgVADFactory{threshold: threshold}
}

func (f *intgVADFactory) New(context.Context) (voiceports.VoiceActivityDetector, error) {
	return &intgVAD{factory: f}, nil
}

type intgVAD struct {
	factory *intgVADFactory
}

func (v *intgVAD) FrameSize() int { return audio.FrameSize }

func (v *intgVAD) ProcessFrame(ctx context.Context, frame []float32) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if len(frame) == 0 {
		return 0, nil
	}
	var sum float64
	for _, sample := range frame {
		sum += float64(sample) * float64(sample)
	}
	rms := math.Sqrt(sum / float64(len(frame)))
	v.factory.mu.Lock()
	threshold := v.factory.threshold
	v.factory.mu.Unlock()
	if threshold > 0 && rms >= threshold {
		return 1, nil
	}
	return 0, nil
}

func (v *intgVAD) Reset() error { return nil }
func (v *intgVAD) Close() error { return nil }

type intgAudioOutput struct {
	mu         sync.Mutex
	info       voiceports.PlaybackInfo
	blockDrain bool
	reqs       []voiceports.PlaybackRequest
	streams    []*intgPlaybackStream
}

func newIntgAudioOutput(info voiceports.PlaybackInfo, blockDrain bool) *intgAudioOutput {
	return &intgAudioOutput{info: info, blockDrain: blockDrain}
}

func (o *intgAudioOutput) OpenPlayback(
	_ context.Context,
	req voiceports.PlaybackRequest,
) (voiceports.PlaybackStream, error) {
	stream := &intgPlaybackStream{
		info:       o.info,
		blockDrain: o.blockDrain,
		closed:     make(chan struct{}),
		release:    make(chan struct{}),
	}
	o.mu.Lock()
	o.reqs = append(o.reqs, req)
	o.streams = append(o.streams, stream)
	o.mu.Unlock()
	return stream, nil
}

func (o *intgAudioOutput) requestSnapshot() ([]voiceports.PlaybackRequest, []*intgPlaybackStream) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]voiceports.PlaybackRequest(nil), o.reqs...),
		append([]*intgPlaybackStream(nil), o.streams...)
}

func (o *intgAudioOutput) releaseDrains() {
	_, streams := o.requestSnapshot()
	for _, stream := range streams {
		stream.releaseDrain()
	}
}

func (o *intgAudioOutput) streamClosed(index int) bool {
	_, streams := o.requestSnapshot()
	if index < 0 || index >= len(streams) {
		return false
	}
	return streams[index].isClosed()
}

func (o *intgAudioOutput) totalWrittenSamples() int64 {
	_, streams := o.requestSnapshot()
	var total int64
	for _, stream := range streams {
		total += stream.written.Load()
	}
	return total
}

type intgPlaybackStream struct {
	info        voiceports.PlaybackInfo
	blockDrain  bool
	closed      chan struct{}
	closeOnce   sync.Once
	release     chan struct{}
	releaseOnce sync.Once
	written     atomic.Int64
	writes      atomic.Int64
	closedFlag  atomic.Bool
}

func (s *intgPlaybackStream) Info() voiceports.PlaybackInfo { return s.info }

func (s *intgPlaybackStream) Write(ctx context.Context, samples []float32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-s.closed:
		return errors.New("integration: playback stream closed")
	default:
	}
	s.written.Add(int64(len(samples)))
	s.writes.Add(1)
	return nil
}

func (s *intgPlaybackStream) SetVolume(float64) error { return nil }

func (s *intgPlaybackStream) Drain(ctx context.Context) error {
	if !s.blockDrain {
		return nil
	}
	select {
	case <-s.release:
		return nil
	case <-s.closed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *intgPlaybackStream) Close() error {
	s.closeOnce.Do(func() {
		s.closedFlag.Store(true)
		close(s.closed)
	})
	return nil
}

func (s *intgPlaybackStream) releaseDrain() {
	s.releaseOnce.Do(func() { close(s.release) })
}

func (s *intgPlaybackStream) isClosed() bool { return s.closedFlag.Load() }

type intgSTTFactory struct {
	mu    sync.Mutex
	texts []string
	calls int
}

func newIntgSTTFactory(texts ...string) *intgSTTFactory {
	return &intgSTTFactory{texts: append([]string(nil), texts...)}
}

func (f *intgSTTFactory) Build(context.Context, engines.ProfileID) (voiceports.Transcriber, error) {
	return &intgTranscriber{factory: f}, nil
}

type intgTranscriber struct {
	factory *intgSTTFactory
}

func (t *intgTranscriber) Transcribe(
	ctx context.Context,
	_ voiceports.TranscribeRequest,
) (voiceports.Transcript, error) {
	if err := ctx.Err(); err != nil {
		return voiceports.Transcript{}, err
	}
	t.factory.mu.Lock()
	defer t.factory.mu.Unlock()
	if t.factory.calls >= len(t.factory.texts) {
		return voiceports.Transcript{}, fmt.Errorf(
			"integration: unexpected STT call %d",
			t.factory.calls+1,
		)
	}
	text := t.factory.texts[t.factory.calls]
	t.factory.calls++
	return voiceports.Transcript{Text: text}, nil
}

func (t *intgTranscriber) Close() error { return nil }

type intgTTSFactory struct {
	mu    sync.Mutex
	build int
}

func (f *intgTTSFactory) Build(context.Context, engines.ProfileID) (voiceports.Synthesizer, error) {
	f.mu.Lock()
	f.build++
	f.mu.Unlock()
	return &intgSynthesizer{factory: f}, nil
}

type intgSynthesizer struct {
	factory *intgTTSFactory
}

func (s *intgSynthesizer) Synthesize(
	ctx context.Context,
	_ voiceports.SynthesizeRequest,
) (voiceports.AudioClip, error) {
	if err := ctx.Err(); err != nil {
		return voiceports.AudioClip{}, err
	}
	return voiceports.AudioClip{
		Samples:    make([]float32, 4800),
		SampleRate: 48000,
		Channels:   1,
	}, nil
}

func (s *intgSynthesizer) Close() error { return nil }

type intgDialogueRequest struct {
	Texts     []string
	Directive string
}

type intgDialogue struct {
	mu         sync.Mutex
	convID     string
	messages   []voiceports.DialogueMessage
	replyTexts []string
	requests   []intgDialogueRequest
	streams    []*intgDialogueStream
	messageIDs []string
}

func newIntgDialogue(convID string, replyTexts ...string) *intgDialogue {
	return &intgDialogue{
		convID:     convID,
		messages:   []voiceports.DialogueMessage{{Role: "user", Text: "hello"}},
		replyTexts: append([]string(nil), replyTexts...),
	}
}

func (d *intgDialogue) Messages(
	_ context.Context,
	conversationID string,
	limit int,
) ([]voiceports.DialogueMessage, error) {
	if conversationID != d.convID {
		return nil, voiceports.ErrDialogueNotFound
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if limit <= 0 {
		return nil, nil
	}
	out := append([]voiceports.DialogueMessage(nil), d.messages...)
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (d *intgDialogue) SendMessages(
	_ context.Context,
	conversationID string,
	texts []string,
	directive string,
) (voiceports.DialogueStream, error) {
	if conversationID != d.convID {
		return nil, voiceports.ErrDialogueNotFound
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	index := len(d.requests) + 1
	d.requests = append(d.requests, intgDialogueRequest{
		Texts:     append([]string(nil), texts...),
		Directive: directive,
	})
	reply := ""
	if len(d.replyTexts) > 0 {
		replyIndex := min(index-1, len(d.replyTexts)-1)
		reply = d.replyTexts[replyIndex]
	}
	messageID := fmt.Sprintf("msg_reply_%d", index)
	d.messageIDs = append(d.messageIDs, messageID)
	userMessageIDs := make([]string, len(texts))
	for i := range texts {
		userMessageIDs[i] = fmt.Sprintf("msg_user_%d_%d", index, i+1)
	}
	stream := &intgDialogueStream{events: []voiceports.DialogueEvent{
		{Kind: voiceports.DialogueStarted, MessageID: messageID, UserMessageIDs: userMessageIDs},
		{Kind: voiceports.DialogueDelta, MessageID: messageID, Delta: reply},
		{Kind: voiceports.DialogueDone, MessageID: messageID, Text: reply},
	}}
	d.streams = append(d.streams, stream)
	return stream, nil
}

func (d *intgDialogue) requestSnapshot() []intgDialogueRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]intgDialogueRequest, len(d.requests))
	for i, req := range d.requests {
		out[i] = intgDialogueRequest{
			Texts:     append([]string(nil), req.Texts...),
			Directive: req.Directive,
		}
	}
	return out
}

func (d *intgDialogue) messageIDSnapshot() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.messageIDs...)
}

type intgDialogueStream struct {
	mu         sync.Mutex
	events     []voiceports.DialogueEvent
	closed     bool
	closeCalls int
}

func (s *intgDialogueStream) Recv() (voiceports.DialogueEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || len(s.events) == 0 {
		return voiceports.DialogueEvent{}, io.EOF
	}
	event := s.events[0]
	s.events = s.events[1:]
	return event, nil
}

func (s *intgDialogueStream) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.closeCalls++
	return nil
}

type intgPreferences struct {
	sttProfile  engines.ProfileID
	ttsProfile  engines.ProfileID
	bargeIn     bool
	phraseLimit int
}

var (
	_ voiceports.ActiveAudioProfiles = (*intgPreferences)(nil)
	_ voiceports.AudioPreferences    = (*intgPreferences)(nil)
)

func (p *intgPreferences) ActiveSTTProfile(context.Context) (engines.ProfileID, error) {
	return p.sttProfile, nil
}

func (p *intgPreferences) ActiveTTSProfile(context.Context) (engines.ProfileID, error) {
	return p.ttsProfile, nil
}

func (p *intgPreferences) BargeInEnabled(context.Context) (bool, error) {
	return p.bargeIn, nil
}

func (p *intgPreferences) MicrophoneEnabled(context.Context) (bool, error) {
	return true, nil
}

func (p *intgPreferences) LilyVoiceEnabled(context.Context) (bool, error) {
	return true, nil
}

func (p *intgPreferences) PlaybackVolume(context.Context) (float64, error) {
	return 1, nil
}

func (p *intgPreferences) TTSVoice(context.Context) (string, error) {
	return "", nil
}

func (p *intgPreferences) TTSPhraseLimitRunes(context.Context) (int, error) {
	if p.phraseLimit <= 0 {
		return 120, nil
	}
	return p.phraseLimit, nil
}

func (p *intgPreferences) NoiseSuppression(context.Context) (voiceports.NoiseSuppression, error) {
	return voiceports.NoiseSuppression{Enabled: true, Db: 15}, nil
}

func (p *intgPreferences) AudioInputDevice(context.Context) (string, error) {
	return "", nil
}

func (p *intgPreferences) AudioOutputDevice(context.Context) (string, error) {
	return "", nil
}

type intgSinkEntryKind string

const (
	intgSinkState               intgSinkEntryKind = "state"
	intgSinkTranscript          intgSinkEntryKind = "transcript"
	intgSinkConversationCreated intgSinkEntryKind = "conversation_created"
	intgSinkInterruption        intgSinkEntryKind = "interruption"
	intgSinkReplyDelta          intgSinkEntryKind = "reply_delta"
	intgSinkReplyDone           intgSinkEntryKind = "reply_done"
	intgSinkReplyFailed         intgSinkEntryKind = "reply_failed"
	intgSinkReplyCancelled      intgSinkEntryKind = "reply_cancelled"
)

type intgSinkEntry struct {
	kind         intgSinkEntryKind
	state        voiceapp.VoiceStateEvent
	transcript   voiceapp.VoiceTranscriptEvent
	interruption voiceapp.VoiceInterruptionEvent
	done         voiceapp.VoiceReplyDoneEvent
	failed       voiceapp.VoiceReplyFailedEvent
	cancelled    voiceapp.VoiceReplyCancelledEvent
}

type intgSink struct {
	mu      sync.Mutex
	entries []intgSinkEntry
}

func (s *intgSink) append(entry intgSinkEntry) {
	s.mu.Lock()
	s.entries = append(s.entries, entry)
	s.mu.Unlock()
}

func (s *intgSink) VoiceState(event voiceapp.VoiceStateEvent) {
	s.append(intgSinkEntry{kind: intgSinkState, state: event})
}

func (s *intgSink) VoiceTranscript(event voiceapp.VoiceTranscriptEvent) {
	s.append(intgSinkEntry{kind: intgSinkTranscript, transcript: event})
}

func (s *intgSink) VoiceConversationCreated(event voiceapp.VoiceConversationCreatedEvent) {
	s.append(intgSinkEntry{kind: intgSinkConversationCreated})
}

func (s *intgSink) VoiceInterruption(event voiceapp.VoiceInterruptionEvent) {
	s.append(intgSinkEntry{kind: intgSinkInterruption, interruption: event})
}

func (s *intgSink) VoiceReplyDelta(event voiceapp.VoiceReplyDeltaEvent) {
	s.append(intgSinkEntry{kind: intgSinkReplyDelta})
}

func (s *intgSink) VoiceReplyDone(event voiceapp.VoiceReplyDoneEvent) {
	s.append(intgSinkEntry{kind: intgSinkReplyDone, done: event})
}

func (s *intgSink) VoiceReplyFailed(event voiceapp.VoiceReplyFailedEvent) {
	s.append(intgSinkEntry{kind: intgSinkReplyFailed, failed: event})
}

func (s *intgSink) VoiceReplyCancelled(event voiceapp.VoiceReplyCancelledEvent) {
	s.append(intgSinkEntry{kind: intgSinkReplyCancelled, cancelled: event})
}

func (s *intgSink) entriesSnapshot() []intgSinkEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]intgSinkEntry(nil), s.entries...)
}

func (s *intgSink) states() []voiceapp.VoiceStateEvent {
	entries := s.entriesSnapshot()
	out := make([]voiceapp.VoiceStateEvent, 0, len(entries))
	for _, entry := range entries {
		if entry.kind == intgSinkState {
			out = append(out, entry.state)
		}
	}
	return out
}

func (s *intgSink) stateSequence() []domain.VoiceState {
	states := s.states()
	out := make([]domain.VoiceState, len(states))
	for i, event := range states {
		out[i] = event.State
	}
	return out
}

func (s *intgSink) stateErrors() []string {
	states := s.states()
	var out []string
	for _, event := range states {
		if event.Error != "" {
			out = append(out, event.Error)
		}
	}
	return out
}

func (s *intgSink) transcripts() []voiceapp.VoiceTranscriptEvent {
	entries := s.entriesSnapshot()
	out := make([]voiceapp.VoiceTranscriptEvent, 0, len(entries))
	for _, entry := range entries {
		if entry.kind == intgSinkTranscript {
			out = append(out, entry.transcript)
		}
	}
	return out
}

func (s *intgSink) interruptions() []voiceapp.VoiceInterruptionEvent {
	entries := s.entriesSnapshot()
	out := make([]voiceapp.VoiceInterruptionEvent, 0, len(entries))
	for _, entry := range entries {
		if entry.kind == intgSinkInterruption {
			out = append(out, entry.interruption)
		}
	}
	return out
}

func (s *intgSink) firstStateAfterInterruption() (voiceapp.VoiceStateEvent, bool) {
	entries := s.entriesSnapshot()
	seenInterruption := false
	for _, entry := range entries {
		if entry.kind == intgSinkInterruption {
			seenInterruption = true
			continue
		}
		if seenInterruption && entry.kind == intgSinkState {
			return entry.state, true
		}
	}
	return voiceapp.VoiceStateEvent{}, false
}
