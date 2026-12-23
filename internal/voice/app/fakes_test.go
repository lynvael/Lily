package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
	convapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

var testNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func fixedClock() time.Time { return testNow }

// ---- recording sink ----

type recordingSink struct {
	mu            sync.Mutex
	states        []VoiceStateEvent
	transcripts   []VoiceTranscriptEvent
	createdConvs  []VoiceConversationCreatedEvent
	interruptions []VoiceInterruptionEvent
	replyDeltas   []VoiceReplyDeltaEvent
	replyDones    []VoiceReplyDoneEvent
	replyFailures []VoiceReplyFailedEvent
	replyCancels  []VoiceReplyCancelledEvent
}

func (s *recordingSink) VoiceState(event VoiceStateEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.states = append(s.states, event)
}

func (s *recordingSink) VoiceTranscript(event VoiceTranscriptEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.transcripts = append(s.transcripts, event)
}

func (s *recordingSink) VoiceConversationCreated(event VoiceConversationCreatedEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.createdConvs = append(s.createdConvs, event)
}

func (s *recordingSink) VoiceInterruption(event VoiceInterruptionEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interruptions = append(s.interruptions, event)
}

func (s *recordingSink) VoiceReplyDelta(event VoiceReplyDeltaEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replyDeltas = append(s.replyDeltas, event)
}

func (s *recordingSink) VoiceReplyDone(event VoiceReplyDoneEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replyDones = append(s.replyDones, event)
}

func (s *recordingSink) VoiceReplyFailed(event VoiceReplyFailedEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replyFailures = append(s.replyFailures, event)
}

func (s *recordingSink) VoiceReplyCancelled(event VoiceReplyCancelledEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replyCancels = append(s.replyCancels, event)
}

func (s *recordingSink) replyDeltasSnapshot() []VoiceReplyDeltaEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]VoiceReplyDeltaEvent, len(s.replyDeltas))
	copy(out, s.replyDeltas)
	return out
}

func (s *recordingSink) replyDonesSnapshot() []VoiceReplyDoneEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]VoiceReplyDoneEvent, len(s.replyDones))
	copy(out, s.replyDones)
	return out
}

func (s *recordingSink) replyFailuresSnapshot() []VoiceReplyFailedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]VoiceReplyFailedEvent, len(s.replyFailures))
	copy(out, s.replyFailures)
	return out
}

func (s *recordingSink) replyCancelsSnapshot() []VoiceReplyCancelledEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]VoiceReplyCancelledEvent, len(s.replyCancels))
	copy(out, s.replyCancels)
	return out
}

func (s *recordingSink) statesSnapshot() []VoiceStateEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]VoiceStateEvent, len(s.states))
	copy(out, s.states)
	return out
}

func (s *recordingSink) transcriptsSnapshot() []VoiceTranscriptEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]VoiceTranscriptEvent, len(s.transcripts))
	copy(out, s.transcripts)
	return out
}

func (s *recordingSink) createdConvsSnapshot() []VoiceConversationCreatedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]VoiceConversationCreatedEvent, len(s.createdConvs))
	copy(out, s.createdConvs)
	return out
}

func (s *recordingSink) interruptionsSnapshot() []VoiceInterruptionEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]VoiceInterruptionEvent, len(s.interruptions))
	copy(out, s.interruptions)
	return out
}

func (s *recordingSink) lastState() (VoiceStateEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.states) == 0 {
		return VoiceStateEvent{}, false
	}
	return s.states[len(s.states)-1], true
}

func (s *recordingSink) stateCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.states)
}

// ---- conversation store / profiles / chat factory ----

type fakeConvStore struct {
	mu    sync.Mutex
	convs map[convdomain.ConversationID]*convdomain.Conversation
}

func newFakeConvStore() *fakeConvStore {
	return &fakeConvStore{convs: map[convdomain.ConversationID]*convdomain.Conversation{}}
}

func copyConversation(conv *convdomain.Conversation) (*convdomain.Conversation, error) {
	return convdomain.RestoreConversation(conv.ID(), conv.Title(), conv.CreatedAt(), conv.UpdatedAt(), conv.Messages())
}

func (f *fakeConvStore) Get(_ context.Context, id convdomain.ConversationID) (*convdomain.Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	conv, ok := f.convs[id]
	if !ok {
		return nil, convports.ErrNotFound
	}
	return copyConversation(conv)
}

func (f *fakeConvStore) Save(_ context.Context, c *convdomain.Conversation) error {
	cp, err := copyConversation(c)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.convs[c.ID()] = cp
	return nil
}

func (f *fakeConvStore) Delete(_ context.Context, id convdomain.ConversationID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.convs[id]; !ok {
		return convports.ErrNotFound
	}
	delete(f.convs, id)
	return nil
}

func (f *fakeConvStore) List(_ context.Context) ([]convports.ConversationSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]convports.ConversationSummary, 0, len(f.convs))
	for _, conv := range f.convs {
		out = append(out, convports.ConversationSummary{
			ID:        conv.ID(),
			Title:     conv.Title(),
			UpdatedAt: conv.UpdatedAt(),
		})
	}
	return out, nil
}

type staticConvProfiles struct {
	profile convdomain.ModelProfile
	err     error
}

func (p staticConvProfiles) ActiveModelProfile(_ context.Context) (convdomain.ModelProfile, error) {
	if p.err != nil {
		return convdomain.ModelProfile{}, p.err
	}
	return p.profile, nil
}

type scriptedChatStream struct {
	ctx       context.Context
	chunks    []convports.ChatChunk
	idx       int
	wait      <-chan struct{}
	waitUsed  bool
	waitFirst bool
	errAfter  error
	closeOnce sync.Once
	closed    chan struct{}
}

func (s *scriptedChatStream) Recv() (convports.ChatChunk, error) {
	if err := s.ctx.Err(); err != nil {
		return convports.ChatChunk{}, err
	}
	if s.wait != nil && !s.waitUsed && (s.waitFirst || s.idx >= len(s.chunks)) {
		s.waitUsed = true
		select {
		case <-s.ctx.Done():
			return convports.ChatChunk{}, s.ctx.Err()
		case <-s.wait:
		case <-s.closed:
			return convports.ChatChunk{}, s.ctx.Err()
		}
	}
	if s.idx < len(s.chunks) {
		chunk := s.chunks[s.idx]
		s.idx++
		return chunk, nil
	}
	if s.wait != nil && !s.waitUsed {
		s.waitUsed = true
		select {
		case <-s.ctx.Done():
			return convports.ChatChunk{}, s.ctx.Err()
		case <-s.wait:
		case <-s.closed:
			return convports.ChatChunk{}, s.ctx.Err()
		}
	}
	if s.errAfter != nil {
		return convports.ChatChunk{}, s.errAfter
	}
	return convports.ChatChunk{}, io.EOF
}

func (s *scriptedChatStream) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}

type chatScript func(ctx context.Context, req convports.ChatRequest) (convports.ChatStream, error)

type fakeChatFactory struct {
	mu       sync.Mutex
	scripts  []chatScript
	requests []convports.ChatRequest
	buildErr error
}

func newFakeChatFactory() *fakeChatFactory {
	return &fakeChatFactory{}
}

func (f *fakeChatFactory) addReply(parts ...string) {
	chunks := make([]convports.ChatChunk, 0, len(parts)+1)
	for _, part := range parts {
		if part != "" {
			chunks = append(chunks, convports.ChatChunk{TextDelta: part})
		}
	}
	chunks = append(chunks, convports.ChatChunk{FinishReason: convports.FinishStop})
	f.addScript(func(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
		return &scriptedChatStream{ctx: ctx, chunks: chunks, closed: make(chan struct{})}, nil
	})
}

func (f *fakeChatFactory) addBlockingReply(release <-chan struct{}, parts ...string) {
	chunks := make([]convports.ChatChunk, 0, len(parts))
	for _, part := range parts {
		chunks = append(chunks, convports.ChatChunk{TextDelta: part})
	}
	f.addScript(func(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
		return &scriptedChatStream{ctx: ctx, chunks: chunks, wait: release, closed: make(chan struct{})}, nil
	})
}

func (f *fakeChatFactory) addWaitThenReply(release <-chan struct{}, parts ...string) {
	chunks := make([]convports.ChatChunk, 0, len(parts))
	for _, part := range parts {
		chunks = append(chunks, convports.ChatChunk{TextDelta: part})
	}
	chunks = append(chunks, convports.ChatChunk{FinishReason: convports.FinishStop})
	f.addScript(func(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
		return &scriptedChatStream{
			ctx:       ctx,
			chunks:    chunks,
			wait:      release,
			waitFirst: true,
			closed:    make(chan struct{}),
		}, nil
	})
}

func (f *fakeChatFactory) addRecvError(err error) {
	f.addScript(func(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
		return &errorChatStream{ctx: ctx, err: err, closed: make(chan struct{})}, nil
	})
}

func (f *fakeChatFactory) addDeltaThenError(delta string, err error) {
	f.addScript(func(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
		return &scriptedChatStream{
			ctx:      ctx,
			chunks:   []convports.ChatChunk{{TextDelta: delta}},
			errAfter: err,
			closed:   make(chan struct{}),
		}, nil
	})
}

func (f *fakeChatFactory) addToolCallThenReply(arguments, reply string) {
	f.addScript(func(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
		return &scriptedChatStream{
			ctx: ctx,
			chunks: []convports.ChatChunk{{
				ToolCalls: []convports.ToolCallDelta{{
					Index:          0,
					ID:             "call_1",
					Name:           "create_conversation",
					ArgumentsDelta: arguments,
				}},
				FinishReason: convports.FinishToolCalls,
			}},
			closed: make(chan struct{}),
		}, nil
	})
	f.addScript(func(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
		return &scriptedChatStream{
			ctx:    ctx,
			chunks: []convports.ChatChunk{{TextDelta: reply}, {FinishReason: convports.FinishStop}},
			closed: make(chan struct{}),
		}, nil
	})
}

type errorChatStream struct {
	ctx    context.Context
	err    error
	closed chan struct{}
	once   sync.Once
}

func (s *errorChatStream) Recv() (convports.ChatChunk, error) {
	if err := s.ctx.Err(); err != nil {
		return convports.ChatChunk{}, err
	}
	return convports.ChatChunk{}, s.err
}

func (s *errorChatStream) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

func (e *testEnv) addControlledReply() *controlledChatStream {
	stream := newControlledChatStream()
	e.chat.addScript(func(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
		stream.setContext(ctx)
		return stream, nil
	})
	return stream
}

type controlledChatStream struct {
	mu     sync.Mutex
	ctx    context.Context
	events chan controlledChatEvent
	closed chan struct{}
	once   sync.Once
}

type controlledChatEvent struct {
	chunk convports.ChatChunk
	err   error
}

func newControlledChatStream() *controlledChatStream {
	return &controlledChatStream{
		events: make(chan controlledChatEvent, 16),
		closed: make(chan struct{}),
	}
}

func (s *controlledChatStream) setContext(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
}

func (s *controlledChatStream) context() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ctx
}

func (s *controlledChatStream) sendDelta(delta string) {
	s.events <- controlledChatEvent{chunk: convports.ChatChunk{TextDelta: delta}}
}

func (s *controlledChatStream) fail(err error) {
	s.events <- controlledChatEvent{err: err}
}

func (s *controlledChatStream) Recv() (convports.ChatChunk, error) {
	ctx := s.context()
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return convports.ChatChunk{}, err
		}
	}
	select {
	case <-s.closed:
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return convports.ChatChunk{}, err
			}
		}
		return convports.ChatChunk{}, io.EOF
	case ev := <-s.events:
		if ev.err != nil {
			return convports.ChatChunk{}, ev.err
		}
		return ev.chunk, nil
	case <-ctxDone(ctx):
		return convports.ChatChunk{}, ctx.Err()
	}
}

func ctxDone(ctx context.Context) <-chan struct{} {
	if ctx == nil {
		return nil
	}
	return ctx.Done()
}

func (s *controlledChatStream) Close() error {
	s.once.Do(func() {
		close(s.closed)
	})
	return nil
}

func (f *fakeChatFactory) addScript(script chatScript) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scripts = append(f.scripts, script)
}

func (f *fakeChatFactory) requestSnapshot() []convports.ChatRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]convports.ChatRequest, len(f.requests))
	copy(out, f.requests)
	for i := range out {
		msgs := make([]convports.ChatMessage, len(out[i].Messages))
		copy(msgs, out[i].Messages)
		out[i].Messages = msgs
	}
	return out
}

func (f *fakeChatFactory) Build(_ context.Context, profileID engines.ProfileID) (convports.ChatModel, error) {
	f.mu.Lock()
	err := f.buildErr
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return &fakeChatModel{factory: f}, nil
}

type fakeChatModel struct {
	factory *fakeChatFactory
}

func (m *fakeChatModel) Stream(ctx context.Context, req convports.ChatRequest) (convports.ChatStream, error) {
	f := m.factory
	f.mu.Lock()
	f.requests = append(f.requests, req)
	if len(f.scripts) == 0 {
		f.mu.Unlock()
		return nil, errors.New("test: no chat script left")
	}
	script := f.scripts[0]
	f.scripts = f.scripts[1:]
	f.mu.Unlock()
	return script(ctx, req)
}

func (m *fakeChatModel) Close() error { return nil }

// ---- audio input / capture ----

type fakeCaptureStream struct {
	info     ports.CaptureInfo
	frames   chan ports.AudioFrame
	closedCh chan struct{}
	once     sync.Once
	closed   atomic.Bool
}

func newFakeCaptureStream(info ports.CaptureInfo) *fakeCaptureStream {
	return &fakeCaptureStream{
		info:     info,
		frames:   make(chan ports.AudioFrame, 512),
		closedCh: make(chan struct{}),
	}
}

func (s *fakeCaptureStream) Info() ports.CaptureInfo { return s.info }

func (s *fakeCaptureStream) Read(ctx context.Context) (ports.AudioFrame, error) {
	select {
	case <-s.closedCh:
		return ports.AudioFrame{}, errors.New("test: capture closed")
	case <-ctx.Done():
		return ports.AudioFrame{}, ctx.Err()
	case frame := <-s.frames:
		return frame, nil
	}
}

func (s *fakeCaptureStream) Close() error {
	s.once.Do(func() {
		s.closed.Store(true)
		close(s.closedCh)
	})
	return nil
}

func (s *fakeCaptureStream) pushFrame(frame ports.AudioFrame) bool {
	if s.closed.Load() {
		return false
	}
	select {
	case s.frames <- frame:
		return true
	case <-s.closedCh:
		return false
	}
}

func (s *fakeCaptureStream) pendingFrames() int { return len(s.frames) }

type fakeAudioInput struct {
	mu      sync.Mutex
	info    ports.CaptureInfo
	streams []*fakeCaptureStream
	reqs    []ports.CaptureRequest
	openErr error
}

func newFakeAudioInput(rate, channels int) *fakeAudioInput {
	return &fakeAudioInput{info: ports.CaptureInfo{SampleRate: rate, Channels: channels}}
}

func (f *fakeAudioInput) OpenCapture(_ context.Context, req ports.CaptureRequest) (ports.CaptureStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	if f.openErr != nil {
		return nil, f.openErr
	}
	stream := newFakeCaptureStream(f.info)
	f.streams = append(f.streams, stream)
	return stream, nil
}

func (f *fakeAudioInput) currentStream() *fakeCaptureStream {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.streams) == 0 {
		return nil
	}
	return f.streams[len(f.streams)-1]
}

func (f *fakeAudioInput) openCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.streams)
}

func (f *fakeAudioInput) requestSnapshot() []ports.CaptureRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ports.CaptureRequest, len(f.reqs))
	copy(out, f.reqs)
	return out
}

// ---- VAD ----

type fakeVADFactory struct {
	mu          sync.Mutex
	probs       []float64
	processed   int
	processHook func(ctx context.Context) error
	frameSize   int
	newErr      error
	resets      int
	closes      int
	detectors   []*fakeVAD
	frames      [][]float32
}

func newFakeVADFactory() *fakeVADFactory {
	return &fakeVADFactory{frameSize: audio.FrameSize}
}

func (f *fakeVADFactory) New(_ context.Context) (ports.VoiceActivityDetector, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.newErr != nil {
		return nil, f.newErr
	}
	det := &fakeVAD{factory: f}
	f.detectors = append(f.detectors, det)
	return det, nil
}

func (f *fakeVADFactory) pushProb(prob float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probs = append(f.probs, prob)
}

func (f *fakeVADFactory) processedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.processed
}

func (f *fakeVADFactory) resetCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.resets
}

func (f *fakeVADFactory) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closes
}

func (f *fakeVADFactory) detectorCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.detectors)
}

func (f *fakeVADFactory) framesSnapshot() [][]float32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]float32, len(f.frames))
	for i, frame := range f.frames {
		cp := make([]float32, len(frame))
		copy(cp, frame)
		out[i] = cp
	}
	return out
}

func (f *fakeVADFactory) setProcessHook(hook func(ctx context.Context) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.processHook = hook
}

type fakeVAD struct {
	factory *fakeVADFactory
	closed  atomic.Bool
}

func (d *fakeVAD) FrameSize() int {
	d.factory.mu.Lock()
	defer d.factory.mu.Unlock()
	return d.factory.frameSize
}

func (d *fakeVAD) ProcessFrame(ctx context.Context, frame []float32) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	d.factory.mu.Lock()
	hook := d.factory.processHook
	d.factory.mu.Unlock()
	if hook != nil {
		if err := hook(ctx); err != nil {
			return 0, err
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	d.factory.mu.Lock()
	defer d.factory.mu.Unlock()
	if len(frame) != d.factory.frameSize {
		return 0, fmt.Errorf("test: frame size %d, want %d", len(frame), d.factory.frameSize)
	}
	cp := make([]float32, len(frame))
	copy(cp, frame)
	d.factory.frames = append(d.factory.frames, cp)
	d.factory.processed++
	if len(d.factory.probs) == 0 {
		return 0, nil
	}
	prob := d.factory.probs[0]
	d.factory.probs = d.factory.probs[1:]
	return prob, nil
}

func (d *fakeVAD) Reset() error {
	d.factory.mu.Lock()
	defer d.factory.mu.Unlock()
	d.factory.resets++
	return nil
}

func (d *fakeVAD) Close() error {
	if d.closed.Swap(true) {
		return nil
	}
	d.factory.mu.Lock()
	defer d.factory.mu.Unlock()
	d.factory.closes++
	return nil
}

// ---- STT ----

type fakeSTTFactory struct {
	mu           sync.Mutex
	buildErr     error
	transcribeFn func(ctx context.Context, req ports.TranscribeRequest) (ports.Transcript, error)
	buildIDs     []engines.ProfileID
	requests     []ports.TranscribeRequest
	closes       int
	closedCh     chan struct{}
}

func newFakeSTTFactory() *fakeSTTFactory {
	return &fakeSTTFactory{closedCh: make(chan struct{})}
}

func (f *fakeSTTFactory) setTranscribeFn(fn func(ctx context.Context, req ports.TranscribeRequest) (ports.Transcript, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transcribeFn = fn
}

func (f *fakeSTTFactory) setBuildErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.buildErr = err
}

func (f *fakeSTTFactory) Build(_ context.Context, profileID engines.ProfileID) (ports.Transcriber, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.buildIDs = append(f.buildIDs, profileID)
	if f.buildErr != nil {
		return nil, f.buildErr
	}
	return &fakeTranscriber{factory: f}, nil
}

func (f *fakeSTTFactory) buildSnapshot() []engines.ProfileID {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]engines.ProfileID, len(f.buildIDs))
	copy(out, f.buildIDs)
	return out
}

func (f *fakeSTTFactory) requestsSnapshot() []ports.TranscribeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ports.TranscribeRequest, len(f.requests))
	copy(out, f.requests)
	return out
}

func (f *fakeSTTFactory) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closes
}

type fakeTranscriber struct {
	factory *fakeSTTFactory
	closed  atomic.Bool
}

func (t *fakeTranscriber) Transcribe(ctx context.Context, req ports.TranscribeRequest) (ports.Transcript, error) {
	if err := ctx.Err(); err != nil {
		return ports.Transcript{}, err
	}
	t.factory.mu.Lock()
	t.factory.requests = append(t.factory.requests, req)
	fn := t.factory.transcribeFn
	t.factory.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return ports.Transcript{Text: "hello"}, nil
}

func (t *fakeTranscriber) Close() error {
	if t.closed.Swap(true) {
		return nil
	}
	t.factory.mu.Lock()
	defer t.factory.mu.Unlock()
	t.factory.closes++
	return nil
}

// ---- TTS ----

type fakeTTSFactory struct {
	mu       sync.Mutex
	buildErr error
	synthFn  func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error)
	buildIDs []engines.ProfileID
	requests []ports.SynthesizeRequest
	closes   int
}

func newFakeTTSFactory() *fakeTTSFactory {
	return &fakeTTSFactory{}
}

func (f *fakeTTSFactory) setSynthFn(fn func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.synthFn = fn
}

func (f *fakeTTSFactory) setBuildErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.buildErr = err
}

func (f *fakeTTSFactory) Build(_ context.Context, profileID engines.ProfileID) (ports.Synthesizer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.buildIDs = append(f.buildIDs, profileID)
	if f.buildErr != nil {
		return nil, f.buildErr
	}
	return &fakeSynthesizer{factory: f}, nil
}

func (f *fakeTTSFactory) buildSnapshot() []engines.ProfileID {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]engines.ProfileID, len(f.buildIDs))
	copy(out, f.buildIDs)
	return out
}

func (f *fakeTTSFactory) requestsSnapshot() []ports.SynthesizeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ports.SynthesizeRequest, len(f.requests))
	copy(out, f.requests)
	return out
}

func (f *fakeTTSFactory) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closes
}

type fakeSynthesizer struct {
	factory *fakeTTSFactory
	closed  atomic.Bool
}

func (s *fakeSynthesizer) Synthesize(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
	if err := ctx.Err(); err != nil {
		return ports.AudioClip{}, err
	}
	s.factory.mu.Lock()
	s.factory.requests = append(s.factory.requests, req)
	fn := s.factory.synthFn
	s.factory.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return ports.AudioClip{Samples: []float32{0.25, -0.25}, SampleRate: 24000, Channels: 1}, nil
}

func (s *fakeSynthesizer) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	s.factory.mu.Lock()
	defer s.factory.mu.Unlock()
	s.factory.closes++
	return nil
}

// ---- playback ----

type fakePlaybackStream struct {
	mu        sync.Mutex
	samples   [][]float32
	volumes   []float64
	drains    int
	closes    int
	closeOnce sync.Once
	onClose   func()
	writeFn   func(ctx context.Context, samples []float32) error
	drainFn   func(ctx context.Context) error
}

func newFakePlaybackStream() *fakePlaybackStream {
	return &fakePlaybackStream{}
}

func (s *fakePlaybackStream) Write(ctx context.Context, samples []float32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	fn := s.writeFn
	s.mu.Unlock()
	if fn != nil {
		if err := fn(ctx, samples); err != nil {
			return err
		}
	}
	cp := make([]float32, len(samples))
	copy(cp, samples)
	s.mu.Lock()
	s.samples = append(s.samples, cp)
	s.mu.Unlock()
	return nil
}

func (s *fakePlaybackStream) SetVolume(volume float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.volumes = append(s.volumes, volume)
	return nil
}

func (s *fakePlaybackStream) Drain(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	fn := s.drainFn
	s.mu.Unlock()
	if fn != nil {
		if err := fn(ctx); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.drains++
	s.mu.Unlock()
	return nil
}

func (s *fakePlaybackStream) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closes++
		onClose := s.onClose
		s.mu.Unlock()
		if onClose != nil {
			onClose()
		}
	})
	return nil
}

func (s *fakePlaybackStream) setWriteFn(fn func(ctx context.Context, samples []float32) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeFn = fn
}

func (s *fakePlaybackStream) setDrainFn(fn func(ctx context.Context) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drainFn = fn
}

func (s *fakePlaybackStream) snapshot() (samples [][]float32, volumes []float64, drains, closes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([][]float32, len(s.samples))
	for i := range s.samples {
		out[i] = append([]float32(nil), s.samples[i]...)
	}
	return out, append([]float64(nil), s.volumes...), s.drains, s.closes
}

type fakeAudioOutput struct {
	mu        sync.Mutex
	streams   []*fakePlaybackStream
	reqs      []ports.PlaybackRequest
	openErr   error
	openErrAt int
	openCalls int
	writeErr  error
	drainErr  error
	active    atomic.Int32
	maxActive atomic.Int32
}

func newFakeAudioOutput() *fakeAudioOutput {
	return &fakeAudioOutput{}
}

func (f *fakeAudioOutput) setWriteErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writeErr = err
}

func (f *fakeAudioOutput) setDrainErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.drainErr = err
}

func (f *fakeAudioOutput) setOpenErrAt(call int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.openErrAt = call
	f.openErr = err
}

func (f *fakeAudioOutput) OpenPlayback(_ context.Context, req ports.PlaybackRequest) (ports.PlaybackStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	f.openCalls++
	if f.openErr != nil && (f.openErrAt == 0 || f.openCalls == f.openErrAt) {
		return nil, f.openErr
	}
	stream := newFakePlaybackStream()
	active := f.active.Add(1)
	for {
		prev := f.maxActive.Load()
		if active <= prev || f.maxActive.CompareAndSwap(prev, active) {
			break
		}
	}
	stream.onClose = func() { f.active.Add(-1) }
	if f.writeErr != nil {
		err := f.writeErr
		stream.setWriteFn(func(context.Context, []float32) error { return err })
	}
	if f.drainErr != nil {
		err := f.drainErr
		stream.setDrainFn(func(context.Context) error { return err })
	}
	f.streams = append(f.streams, stream)
	return stream, nil
}

func (f *fakeAudioOutput) snapshot() (streams []*fakePlaybackStream, reqs []ports.PlaybackRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*fakePlaybackStream, len(f.streams))
	copy(out, f.streams)
	return out, append([]ports.PlaybackRequest(nil), f.reqs...)
}

func (f *fakeAudioOutput) lastStream() *fakePlaybackStream {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.streams) == 0 {
		return nil
	}
	return f.streams[len(f.streams)-1]
}

func (f *fakeAudioOutput) openCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.streams)
}

func (f *fakeAudioOutput) maxOpen() int { return int(f.maxActive.Load()) }

// ---- profiles, preferences, arbiter ----

type fakeProfiles struct {
	mu     sync.Mutex
	stt    engines.ProfileID
	sttErr error
	tts    engines.ProfileID
	ttsErr error
}

func newFakeProfiles() *fakeProfiles {
	return &fakeProfiles{stt: "stt-profile", tts: "tts-profile"}
}

func (p *fakeProfiles) ActiveSTTProfile(_ context.Context) (engines.ProfileID, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stt, p.sttErr
}

func (p *fakeProfiles) ActiveTTSProfile(_ context.Context) (engines.ProfileID, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tts, p.ttsErr
}

func (p *fakeProfiles) setSTT(id engines.ProfileID, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stt, p.sttErr = id, err
}

func (p *fakeProfiles) setTTS(id engines.ProfileID, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tts, p.ttsErr = id, err
}

type fakePreferences struct {
	mu          sync.Mutex
	bargeIn     bool
	bargeInErr  error
	volume      float64
	volumeErr   error
	ttsVoice    string
	ttsVoiceErr error
	playbackErr error
}

func newFakePreferences() *fakePreferences {
	return &fakePreferences{volume: 1.0}
}

func (p *fakePreferences) BargeInEnabled(_ context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bargeIn, p.bargeInErr
}

func (p *fakePreferences) PlaybackVolume(_ context.Context) (float64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.playbackErr != nil {
		return 0, p.playbackErr
	}
	return p.volume, p.volumeErr
}

func (p *fakePreferences) TTSVoice(_ context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ttsVoice, p.ttsVoiceErr
}

func (p *fakePreferences) setBargeIn(v bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bargeIn = v
}

func (p *fakePreferences) setTTSVoice(v string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ttsVoice = v
}

func (p *fakePreferences) setVolume(v float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.volume = v
}

func (p *fakePreferences) setPlaybackErr(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.playbackErr = err
}

type fakeArbiter struct {
	mu       sync.Mutex
	decideFn func(ctx context.Context, in ports.ArbiterInput) (ports.ArbiterResult, error)
	inputs   []ports.ArbiterInput
}

func (a *fakeArbiter) setDecideFn(fn func(ctx context.Context, in ports.ArbiterInput) (ports.ArbiterResult, error)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.decideFn = fn
}

func (a *fakeArbiter) Decide(ctx context.Context, in ports.ArbiterInput) (ports.ArbiterResult, error) {
	a.mu.Lock()
	a.inputs = append(a.inputs, in)
	fn := a.decideFn
	a.mu.Unlock()
	if fn != nil {
		return fn(ctx, in)
	}
	return ports.ArbiterResult{Decision: ports.ArbiterYield}, nil
}

func (a *fakeArbiter) inputSnapshot() []ports.ArbiterInput {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]ports.ArbiterInput, len(a.inputs))
	copy(out, a.inputs)
	return out
}

// ---- test environment ----

type testEnv struct {
	t             *testing.T
	svc           *Service
	sink          *recordingSink
	store         *fakeConvStore
	chat          *fakeChatFactory
	convSvc       *convapp.Service
	conversations Conversations
	convID        convdomain.ConversationID
	profiles      *fakeProfiles
	prefs         *fakePreferences
	input         *fakeAudioInput
	output        *fakeAudioOutput
	vadFactory    *fakeVADFactory
	sttFactory    *fakeSTTFactory
	ttsFactory    *fakeTTSFactory
	arbiter       *fakeArbiter
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	store := newFakeConvStore()
	chat := newFakeChatFactory()
	convProfiles := staticConvProfiles{profile: convdomain.ModelProfile{
		LLMProfile:   "llm-main",
		SystemPrompt: "You are Lily.",
		Params:       convdomain.DefaultGenerationParams(),
	}}
	convSvc := convapp.NewService(store, chat, convProfiles, convapp.WithClock(fixedClock))
	conv, err := convSvc.CreateConversation(context.Background(), "Test conversation")
	require.NoError(t, err)
	return &testEnv{
		t:             t,
		sink:          &recordingSink{},
		store:         store,
		chat:          chat,
		convSvc:       convSvc,
		conversations: convSvc,
		convID:        conv.ID(),
		profiles:      newFakeProfiles(),
		prefs:         newFakePreferences(),
		input:         newFakeAudioInput(16000, 1),
		output:        newFakeAudioOutput(),
		vadFactory:    newFakeVADFactory(),
		sttFactory:    newFakeSTTFactory(),
		ttsFactory:    newFakeTTSFactory(),
		arbiter:       &fakeArbiter{},
	}
}

func (e *testEnv) start(opts ...Option) *testEnv {
	e.t.Helper()
	conversations := e.conversations
	if conversations == nil {
		conversations = e.convSvc
	}
	deps := Dependencies{
		Conversations: conversations,
		Profiles:      e.profiles,
		Preferences:   e.prefs,
	}
	if e.sttFactory != nil {
		deps.Transcribers = e.sttFactory
	}
	if e.ttsFactory != nil {
		deps.Synthesizers = e.ttsFactory
	}
	if e.vadFactory != nil {
		deps.VAD = e.vadFactory
	}
	if e.input != nil {
		deps.AudioInput = e.input
	}
	if e.output != nil {
		deps.AudioOutput = e.output
	}
	all := append([]Option{WithClock(fixedClock), WithEventSink(e.sink)}, opts...)
	svc, err := NewService(context.Background(), deps, all...)
	require.NoError(e.t, err)
	e.svc = svc
	e.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		assert.NoError(e.t, svc.Stop(ctx))
	})
	return e
}

func (e *testEnv) waitFor(desc string, cond func() bool) {
	e.t.Helper()
	require.Eventually(e.t, cond, 3*time.Second, time.Millisecond, desc)
}

func (e *testEnv) waitState(want domain.VoiceState) VoiceStateEvent {
	e.t.Helper()
	var out VoiceStateEvent
	e.waitFor("voice state "+string(want), func() bool {
		ev, ok := e.sink.lastState()
		if ok && ev.State == want {
			out = ev
			return true
		}
		return false
	})
	return out
}

func (e *testEnv) waitListeningClean(minTranscripts int) VoiceStateEvent {
	e.t.Helper()
	var out VoiceStateEvent
	e.waitFor("clean listening state", func() bool {
		ev, ok := e.sink.lastState()
		if !ok || ev.State != domain.VoiceListening || ev.Error != "" {
			return false
		}
		if len(e.sink.transcriptsSnapshot()) < minTranscripts {
			return false
		}
		out = ev
		return true
	})
	return out
}

func (e *testEnv) stateMark() int { return e.sink.stateCount() }

func (e *testEnv) turnFailureKind() (turnFailureKind, bool) {
	e.t.Helper()
	var (
		kind turnFailureKind
		ok   bool
	)
	done := e.svc.postWait(context.Background(), func() {
		if e.svc.turn != nil && e.svc.turn.failure != nil {
			kind = e.svc.turn.failure.kind
			ok = true
		}
	})
	require.True(e.t, done)
	return kind, ok
}

func (e *testEnv) waitTurnFailure(want turnFailureKind) {
	e.t.Helper()
	e.waitFor("deferred turn failure", func() bool {
		kind, ok := e.turnFailureKind()
		return ok && kind == want
	})
}

func (e *testEnv) waitStateAfter(mark int, want domain.VoiceState, errContains string) VoiceStateEvent {
	e.t.Helper()
	var out VoiceStateEvent
	e.waitFor("voice state "+string(want)+" after mark", func() bool {
		states := e.sink.statesSnapshot()
		for i := mark; i < len(states); i++ {
			if states[i].State == want && contains(states[i].Error, errContains) {
				out = states[i]
				return true
			}
		}
		return false
	})
	return out
}

func (e *testEnv) waitLastStateError(want domain.VoiceState) VoiceStateEvent {
	e.t.Helper()
	var out VoiceStateEvent
	e.waitFor("last voice state with error "+string(want), func() bool {
		ev, ok := e.sink.lastState()
		if ok && ev.State == want && ev.Error != "" {
			out = ev
			return true
		}
		return false
	})
	return out
}

func (e *testEnv) waitLastStateAfter(mark int, want domain.VoiceState, errContains string) VoiceStateEvent {
	e.t.Helper()
	var out VoiceStateEvent
	e.waitFor("last voice state "+string(want)+" after mark", func() bool {
		states := e.sink.statesSnapshot()
		if len(states) <= mark {
			return false
		}
		last := states[len(states)-1]
		if last.State == want && contains(last.Error, errContains) {
			out = last
			return true
		}
		return false
	})
	return out
}

func (e *testEnv) statesAfter(mark int) []VoiceStateEvent {
	states := e.sink.statesSnapshot()
	if mark >= len(states) {
		return nil
	}
	return states[mark:]
}

func (e *testEnv) stateNamesAfter(mark int) []domain.VoiceState {
	states := e.statesAfter(mark)
	out := make([]domain.VoiceState, 0, len(states))
	for _, ev := range states {
		out = append(out, ev.State)
	}
	return out
}

func containsState(states []domain.VoiceState, want domain.VoiceState) bool {
	for _, state := range states {
		if state == want {
			return true
		}
	}
	return false
}

func (e *testEnv) waitStateError(want domain.VoiceState, errContains string) VoiceStateEvent {
	e.t.Helper()
	var out VoiceStateEvent
	e.waitFor("voice state "+string(want)+" error", func() bool {
		ev, ok := e.sink.lastState()
		if ok && ev.State == want && ev.Error != "" && (errContains == "" || contains(ev.Error, errContains)) {
			out = ev
			return true
		}
		return false
	})
	return out
}

func contains(s, sub string) bool {
	return len(sub) == 0 || len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

func (e *testEnv) enableMic() {
	e.t.Helper()
	require.NoError(e.t, e.svc.EnableMic(context.Background(), string(e.convID)))
	e.waitState(domain.VoiceListening)
}

func (e *testEnv) disableMic() {
	e.t.Helper()
	require.NoError(e.t, e.svc.DisableMic(context.Background()))
}

func defaultSamples() []float32 {
	samples := make([]float32, audio.FrameSize)
	for i := range samples {
		samples[i] = 0.1
	}
	return samples
}

func (e *testEnv) feedFrame(prob float64, samples []float32) {
	e.t.Helper()
	if samples == nil {
		samples = defaultSamples()
	}
	e.vadFactory.pushProb(prob)
	before := e.vadFactory.processedCount()
	stream := e.input.currentStream()
	require.NotNil(e.t, stream)
	require.True(e.t, stream.pushFrame(ports.AudioFrame{
		Samples:    samples,
		SampleRate: stream.info.SampleRate,
		Channels:   stream.info.Channels,
	}))
	e.waitFor("vad processed frame", func() bool {
		return e.vadFactory.processedCount() >= before+1
	})
}

func (e *testEnv) feedSegment(speechFrames int) {
	e.t.Helper()
	for range speechFrames {
		e.feedFrame(0.9, nil)
	}
	for range 4 {
		e.feedFrame(0.0, nil)
	}
}

func (e *testEnv) pushRawFrame() bool {
	e.t.Helper()
	stream := e.input.currentStream()
	require.NotNil(e.t, stream)
	return stream.pushFrame(ports.AudioFrame{
		Samples:    defaultSamples(),
		SampleRate: stream.info.SampleRate,
		Channels:   stream.info.Channels,
	})
}

func (e *testEnv) captureDropped() int64 {
	e.t.Helper()
	var dropped int64
	ok := e.svc.postWait(context.Background(), func() {
		if e.svc.capture != nil {
			dropped = e.svc.capture.dropped.Load()
		}
	})
	require.True(e.t, ok)
	return dropped
}

func (e *testEnv) waitTranscripts(n int) []VoiceTranscriptEvent {
	e.t.Helper()
	e.waitFor("transcripts count", func() bool {
		return len(e.sink.transcriptsSnapshot()) >= n
	})
	return e.sink.transcriptsSnapshot()
}

func (e *testEnv) waitInterruptions(n int) []VoiceInterruptionEvent {
	e.t.Helper()
	e.waitFor("interruptions count", func() bool {
		return len(e.sink.interruptionsSnapshot()) >= n
	})
	return e.sink.interruptionsSnapshot()
}

func (e *testEnv) messages(convID convdomain.ConversationID) []convdomain.Message {
	e.t.Helper()
	conv, err := e.convSvc.GetConversation(context.Background(), convID)
	require.NoError(e.t, err)
	return conv.Messages()
}

func messageRolesTexts(messages []convdomain.Message) []string {
	out := make([]string, 0, len(messages))
	for _, m := range messages {
		out = append(out, string(m.Role())+":"+m.Text())
	}
	return out
}
