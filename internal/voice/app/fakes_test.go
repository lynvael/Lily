package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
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
	micLevels     []VoiceMicLevelEvent
	liveReasoning []VoiceReplyReasoningEvent
	liveTools     []VoiceReplyToolCallEvent
	liveActivity  []VoiceReplyActivityEvent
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

func (s *recordingSink) VoiceMicLevel(event VoiceMicLevelEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.micLevels = append(s.micLevels, event)
}

func (s *recordingSink) VoiceReplyReasoning(event VoiceReplyReasoningEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.liveReasoning = append(s.liveReasoning, event)
}

func (s *recordingSink) VoiceReplyToolCall(event VoiceReplyToolCallEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.liveTools = append(s.liveTools, event)
}

func (s *recordingSink) VoiceReplyActivity(event VoiceReplyActivityEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.liveActivity = append(s.liveActivity, event)
}

func (s *recordingSink) liveReasoningSnapshot() []VoiceReplyReasoningEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]VoiceReplyReasoningEvent(nil), s.liveReasoning...)
}

func (s *recordingSink) liveToolsSnapshot() []VoiceReplyToolCallEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]VoiceReplyToolCallEvent(nil), s.liveTools...)
}

func (s *recordingSink) liveActivitySnapshot() []VoiceReplyActivityEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]VoiceReplyActivityEvent(nil), s.liveActivity...)
}

func (s *recordingSink) micLevelsSnapshot() []VoiceMicLevelEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]VoiceMicLevelEvent, len(s.micLevels))
	copy(out, s.micLevels)
	return out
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

// ---- dialogue fake ----

const (
	roleUser        = "user"
	roleAssistant   = "assistant"
	statusPending   = "pending"
	statusStreaming = "streaming"
	statusCompleted = "completed"
	statusFailed    = "failed"
	statusCancelled = "cancelled"
)

type fakeMessage struct {
	ID     string
	Role   string
	Text   string
	Status string
}

type fakeConversation struct {
	ID       string
	Title    string
	Messages []*fakeMessage
}

type dialogueRequest struct {
	ConversationID string
	Text           string
	Texts          []string
	Directive      string
}

type replyScript func(ctx context.Context, d *fakeDialogue, run *replyRun)

// fakeDialogue is a scripted in-memory ports.Dialogue for voice tests.
type fakeDialogue struct {
	mu       sync.Mutex
	convs    map[string]*fakeConversation
	scripts  []replyScript
	requests []dialogueRequest
	active   map[string]*replyRun
	nextConv int
	nextMsg  int
	sendErr  error
}

func newFakeDialogue() *fakeDialogue {
	return &fakeDialogue{
		convs:  map[string]*fakeConversation{},
		active: map[string]*replyRun{},
	}
}

func (d *fakeDialogue) createConversation(title string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.nextConv++
	id := fmt.Sprintf("conv_%d", d.nextConv)
	d.convs[id] = &fakeConversation{ID: id, Title: title}
	return id
}

func (d *fakeDialogue) conversationTitle(id string) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	conv, ok := d.convs[id]
	if !ok {
		return "", false
	}
	return conv.Title, true
}

func (d *fakeDialogue) appendMessageLocked(convID, role, text, status string) (*fakeMessage, error) {
	conv, ok := d.convs[convID]
	if !ok {
		return nil, ports.ErrDialogueNotFound
	}
	d.nextMsg++
	msg := &fakeMessage{
		ID:     fmt.Sprintf("msg_%d", d.nextMsg),
		Role:   role,
		Text:   text,
		Status: status,
	}
	conv.Messages = append(conv.Messages, msg)
	return msg, nil
}

func (d *fakeDialogue) SendMessages(
	_ context.Context,
	conversationID string,
	texts []string,
	directive string,
) (ports.DialogueStream, error) {
	d.mu.Lock()
	if d.sendErr != nil {
		err := d.sendErr
		d.mu.Unlock()
		return nil, err
	}
	if _, ok := d.convs[conversationID]; !ok {
		d.mu.Unlock()
		return nil, ports.ErrDialogueNotFound
	}
	if len(d.scripts) == 0 {
		d.mu.Unlock()
		return nil, errors.New("test: no dialogue script left")
	}
	script := d.scripts[0]
	d.scripts = d.scripts[1:]
	d.requests = append(d.requests, dialogueRequest{
		ConversationID: conversationID,
		Text:           strings.Join(texts, " "),
		Texts:          append([]string(nil), texts...),
		Directive:      directive,
	})
	userMessageIDs := make([]string, 0, len(texts))
	for _, text := range texts {
		userMsg, err := d.appendMessageLocked(conversationID, roleUser, strings.TrimSpace(text), statusCompleted)
		if err != nil {
			d.mu.Unlock()
			return nil, err
		}
		userMessageIDs = append(userMessageIDs, userMsg.ID)
	}
	msg, err := d.appendMessageLocked(conversationID, roleAssistant, "", statusPending)
	if err != nil {
		d.mu.Unlock()
		return nil, err
	}
	genCtx, cancel := context.WithCancel(context.Background())
	run := &replyRun{
		dialogue:       d,
		conversationID: conversationID,
		message:        msg,
		userMessageIDs: userMessageIDs,
		cancel:         cancel,
	}
	run.stream = newFakeReplyStream(cancel)
	d.active[conversationID] = run
	d.mu.Unlock()

	go func() {
		defer func() {
			d.mu.Lock()
			if d.active[run.conversationID] == run {
				delete(d.active, run.conversationID)
			}
			d.mu.Unlock()
			cancel()
		}()
		script(genCtx, d, run)
	}()
	return run.stream, nil
}

func (d *fakeDialogue) cancelGeneration(conversationID string) error {
	d.mu.Lock()
	run := d.active[conversationID]
	d.mu.Unlock()
	if run == nil {
		return ports.ErrDialogueNotFound
	}
	run.cancel()
	return nil
}

func (d *fakeDialogue) Messages(_ context.Context, conversationID string, limit int) ([]ports.DialogueMessage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	conv, ok := d.convs[conversationID]
	if !ok {
		return nil, ports.ErrDialogueNotFound
	}
	if limit <= 0 {
		return []ports.DialogueMessage{}, nil
	}
	start := len(conv.Messages) - limit
	if start < 0 {
		start = 0
	}
	out := make([]ports.DialogueMessage, 0, len(conv.Messages)-start)
	for _, m := range conv.Messages[start:] {
		out = append(out, ports.DialogueMessage{Role: m.Role, Text: m.Text})
	}
	return out, nil
}

func (d *fakeDialogue) messages(conversationID string) []fakeMessage {
	d.mu.Lock()
	defer d.mu.Unlock()
	conv, ok := d.convs[conversationID]
	if !ok {
		return nil
	}
	out := make([]fakeMessage, len(conv.Messages))
	for i, m := range conv.Messages {
		out[i] = *m
	}
	return out
}

func (d *fakeDialogue) requestSnapshot() []dialogueRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]dialogueRequest, len(d.requests))
	copy(out, d.requests)
	return out
}

func (d *fakeDialogue) addReply(parts ...string) {
	d.addScript(func(_ context.Context, _ *fakeDialogue, run *replyRun) {
		run.start()
		for _, part := range parts {
			if part != "" {
				run.delta(part)
			}
		}
		run.complete()
	})
}

func (d *fakeDialogue) addBlockingReply(release <-chan struct{}, parts ...string) {
	d.addScript(func(ctx context.Context, _ *fakeDialogue, run *replyRun) {
		run.start()
		for _, part := range parts {
			if part != "" {
				run.delta(part)
			}
		}
		select {
		case <-release:
			run.complete()
		case <-ctx.Done():
			run.cancelled()
		}
	})
}

func (d *fakeDialogue) addWaitThenReply(release <-chan struct{}, parts ...string) {
	d.addScript(func(ctx context.Context, _ *fakeDialogue, run *replyRun) {
		run.start()
		select {
		case <-release:
		case <-ctx.Done():
			run.cancelled()
			return
		}
		for _, part := range parts {
			if part != "" {
				run.delta(part)
			}
		}
		run.complete()
	})
}

func (d *fakeDialogue) addRecvError(err error) {
	d.addScript(func(_ context.Context, _ *fakeDialogue, run *replyRun) {
		run.start()
		run.fail(err)
	})
}

func (d *fakeDialogue) addDeltaThenError(delta string, err error) {
	d.addScript(func(_ context.Context, _ *fakeDialogue, run *replyRun) {
		run.start()
		run.delta(delta)
		run.fail(err)
	})
}

func (d *fakeDialogue) addToolCallThenReply(arguments, reply string) {
	d.addScript(func(_ context.Context, d *fakeDialogue, run *replyRun) {
		run.start()
		var payload struct {
			Title string `json:"title"`
		}
		if err := json.Unmarshal([]byte(arguments), &payload); err != nil {
			run.fail(fmt.Errorf("create_conversation: parse arguments: %w", err))
			return
		}
		run.emitConversationCreated(payload.Title)
		run.delta(reply)
		run.complete()
	})
}

func (d *fakeDialogue) addControlledReply() *controlledDialogueReply {
	control := &controlledDialogueReply{}
	d.addScript(func(ctx context.Context, _ *fakeDialogue, run *replyRun) {
		control.attach(run)
		<-ctx.Done()
		run.cancelled()
	})
	return control
}

func (d *fakeDialogue) addScript(script replyScript) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.scripts = append(d.scripts, script)
}

type controlledDialogueReply struct {
	mu      sync.Mutex
	run     *replyRun
	pending []func(*replyRun)
}

func (c *controlledDialogueReply) attach(run *replyRun) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.run = run
	run.start()
	for _, fn := range c.pending {
		fn(run)
	}
	c.pending = nil
}

func (c *controlledDialogueReply) sendDelta(delta string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.run != nil {
		c.run.delta(delta)
		return
	}
	c.pending = append(c.pending, func(r *replyRun) { r.delta(delta) })
}

func (c *controlledDialogueReply) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.run != nil {
		c.run.fail(err)
		return
	}
	c.pending = append(c.pending, func(r *replyRun) { r.fail(err) })
}

// replyRun drives one fake assistant reply and its message state.
type replyRun struct {
	dialogue       *fakeDialogue
	conversationID string
	message        *fakeMessage
	stream         *fakeReplyStream
	cancel         context.CancelFunc
	userMessageIDs []string

	mu       sync.Mutex
	started  bool
	terminal bool
}

// movedExchange is the committed result of moving a reply's current exchange
// into a fresh conversation.
type movedExchange struct {
	ConversationID       string
	OriginConversationID string
	OriginDeleted        bool
	Title                string
	MessageID            string
	UserMessageIDs       []string
}

// moveExchange mirrors the committed exchange move: the ordered user messages
// of this run and its assistant reply move together to a fresh conversation,
// and an origin left empty is deleted.
func (r *replyRun) moveExchange(title string) movedExchange {
	d := r.dialogue
	d.mu.Lock()
	defer d.mu.Unlock()
	originID := r.conversationID
	move := movedExchange{
		OriginConversationID: originID,
		Title:                title,
		UserMessageIDs:       append([]string(nil), r.userMessageIDs...),
	}
	if r.message != nil {
		move.MessageID = r.message.ID
	}
	origin := d.convs[originID]
	if origin != nil {
		start := len(origin.Messages)
		if len(r.userMessageIDs) > 0 {
			for i, m := range origin.Messages {
				if m.ID == r.userMessageIDs[0] {
					start = i
					break
				}
			}
		}
		if start == len(origin.Messages) && r.message != nil {
			for i, m := range origin.Messages {
				if m == r.message {
					start = i
					break
				}
			}
		}
		d.nextConv++
		destID := fmt.Sprintf("conv_%d", d.nextConv)
		dest := &fakeConversation{ID: destID, Title: title}
		if start < len(origin.Messages) {
			dest.Messages = append(dest.Messages, origin.Messages[start:]...)
			origin.Messages = append([]*fakeMessage(nil), origin.Messages[:start]...)
		}
		move.OriginDeleted = len(origin.Messages) == 0
		if move.OriginDeleted {
			delete(d.convs, originID)
		}
		d.convs[destID] = dest
		if d.active[originID] == r {
			delete(d.active, originID)
			d.active[destID] = r
		}
		r.conversationID = destID
		move.ConversationID = destID
		return move
	}
	move.ConversationID = originID
	move.OriginDeleted = true
	return move
}

func (r *replyRun) emitConversationCreated(title string) movedExchange {
	move := r.moveExchange(title)
	r.stream.emit(ports.DialogueEvent{
		Kind:                 ports.DialogueConversationCreated,
		ConversationID:       move.ConversationID,
		MessageID:            move.MessageID,
		UserMessageIDs:       append([]string(nil), move.UserMessageIDs...),
		Title:                move.Title,
		OriginConversationID: move.OriginConversationID,
		OriginDeleted:        move.OriginDeleted,
	})
	return move
}

func (r *replyRun) start() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.startLocked()
}

func (r *replyRun) startLocked() {
	if r.started || r.terminal {
		return
	}
	r.started = true
	r.dialogue.mu.Lock()
	if r.message.Status == statusPending {
		r.message.Status = statusStreaming
	}
	id := r.message.ID
	r.dialogue.mu.Unlock()
	r.stream.emit(ports.DialogueEvent{
		Kind:           ports.DialogueStarted,
		MessageID:      id,
		UserMessageIDs: append([]string(nil), r.userMessageIDs...),
	})
}

func (r *replyRun) delta(delta string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.terminal {
		return
	}
	r.startLocked()
	r.dialogue.mu.Lock()
	r.message.Text += delta
	r.message.Status = statusStreaming
	id := r.message.ID
	r.dialogue.mu.Unlock()
	r.stream.emit(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: id, Delta: delta})
}

func (r *replyRun) complete() {
	r.terminate(statusCompleted, ports.DialogueDone, nil)
}

func (r *replyRun) fail(err error) {
	r.terminate(statusFailed, ports.DialogueFailed, err)
}

func (r *replyRun) cancelled() {
	r.terminate(statusCancelled, ports.DialogueCancelled, nil)
}

func (r *replyRun) terminate(status string, kind ports.DialogueEventKind, cause error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.terminal {
		return
	}
	r.startLocked()
	r.terminal = true
	r.dialogue.mu.Lock()
	r.message.Status = status
	id := r.message.ID
	text := r.message.Text
	r.dialogue.mu.Unlock()
	event := ports.DialogueEvent{Kind: kind, MessageID: id, Err: cause}
	if kind == ports.DialogueDone {
		event.Text = text
	}
	r.stream.emit(event)
	r.stream.finish()
	r.cancel()
}

type fakeReplyStream struct {
	mu       sync.Mutex
	cond     *sync.Cond
	items    []ports.DialogueEvent
	finished bool
	once     sync.Once
	cancel   context.CancelFunc
}

func newFakeReplyStream(cancel context.CancelFunc) *fakeReplyStream {
	s := &fakeReplyStream{cancel: cancel}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *fakeReplyStream) emit(ev ports.DialogueEvent) {
	s.mu.Lock()
	if !s.finished {
		s.items = append(s.items, ev)
		s.cond.Broadcast()
	}
	s.mu.Unlock()
}

func (s *fakeReplyStream) Recv() (ports.DialogueEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.items) == 0 && !s.finished {
		s.cond.Wait()
	}
	if len(s.items) == 0 {
		return ports.DialogueEvent{}, io.EOF
	}
	ev := s.items[0]
	s.items = s.items[1:]
	return ev, nil
}

func (s *fakeReplyStream) Close() error {
	s.once.Do(func() { s.cancel() })
	return nil
}

func (s *fakeReplyStream) finish() {
	s.mu.Lock()
	s.finished = true
	s.cond.Broadcast()
	s.mu.Unlock()
}

var _ ports.Dialogue = (*fakeDialogue)(nil)

// ---- audio input / capture ----

type fakeCaptureStream struct {
	info     ports.CaptureInfo
	frames   chan ports.AudioFrame
	closedCh chan struct{}
	errCh    chan error
	once     sync.Once
	closed   atomic.Bool
}

func newFakeCaptureStream(info ports.CaptureInfo) *fakeCaptureStream {
	return &fakeCaptureStream{
		info:     info,
		frames:   make(chan ports.AudioFrame, 512),
		closedCh: make(chan struct{}),
		errCh:    make(chan error, 1),
	}
}

func (s *fakeCaptureStream) Info() ports.CaptureInfo { return s.info }

func (s *fakeCaptureStream) Read(ctx context.Context) (ports.AudioFrame, error) {
	select {
	case err := <-s.errCh:
		return ports.AudioFrame{}, err
	case <-s.closedCh:
		return ports.AudioFrame{}, errors.New("test: capture closed")
	case <-ctx.Done():
		return ports.AudioFrame{}, ctx.Err()
	case frame := <-s.frames:
		return frame, nil
	}
}

// fail makes the next non-closed Read return err, simulating a device failure.
func (s *fakeCaptureStream) fail(err error) {
	select {
	case s.errCh <- err:
	default:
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
	mu       sync.Mutex
	info     ports.CaptureInfo
	streams  []*fakeCaptureStream
	reqs     []ports.CaptureRequest
	openErr  error
	openHook func(ctx context.Context, call int) error
}

func newFakeAudioInput(rate, channels int) *fakeAudioInput {
	return &fakeAudioInput{info: ports.CaptureInfo{SampleRate: rate, Channels: channels}}
}

func (f *fakeAudioInput) setOpenHook(hook func(ctx context.Context, call int) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.openHook = hook
}

func (f *fakeAudioInput) OpenCapture(ctx context.Context, req ports.CaptureRequest) (ports.CaptureStream, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	call := len(f.reqs)
	openErr := f.openErr
	hook := f.openHook
	info := f.info
	f.mu.Unlock()

	if openErr != nil {
		return nil, openErr
	}
	if hook != nil {
		if err := hook(ctx, call); err != nil {
			return nil, err
		}
	}
	stream := newFakeCaptureStream(info)
	f.mu.Lock()
	f.streams = append(f.streams, stream)
	f.mu.Unlock()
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

func (f *fakeAudioInput) firstStream() *fakeCaptureStream {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.streams) == 0 {
		return nil
	}
	return f.streams[0]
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
	mu        sync.Mutex
	buildErr  error
	synthFn   func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error)
	streaming bool
	streamFn  func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClipStream, error)
	buildIDs  []engines.ProfileID
	requests  []ports.SynthesizeRequest
	closes    int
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

func (f *fakeTTSFactory) enableStreaming(
	fn func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClipStream, error),
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.streaming = true
	f.streamFn = fn
}

func (f *fakeTTSFactory) Build(_ context.Context, profileID engines.ProfileID) (ports.Synthesizer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.buildIDs = append(f.buildIDs, profileID)
	if f.buildErr != nil {
		return nil, f.buildErr
	}
	if f.streaming {
		return &fakeStreamingSynthesizer{factory: f}, nil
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

type fakeStreamingSynthesizer struct {
	factory *fakeTTSFactory
	closed  atomic.Bool
}

func (s *fakeStreamingSynthesizer) record(req ports.SynthesizeRequest) func(context.Context, ports.SynthesizeRequest) (ports.AudioClipStream, error) {
	s.factory.mu.Lock()
	defer s.factory.mu.Unlock()
	s.factory.requests = append(s.factory.requests, req)
	return s.factory.streamFn
}

func (s *fakeStreamingSynthesizer) Synthesize(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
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

func (s *fakeStreamingSynthesizer) SynthesizeStream(
	ctx context.Context,
	req ports.SynthesizeRequest,
) (ports.AudioClipStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fn := s.record(req)
	if fn != nil {
		return fn(ctx, req)
	}
	return &fakeClipStream{chunks: []ports.AudioChunk{{
		Samples:    []float32{0.25, -0.25},
		SampleRate: 24000,
	}}}, nil
}

func (s *fakeStreamingSynthesizer) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	s.factory.mu.Lock()
	defer s.factory.mu.Unlock()
	s.factory.closes++
	return nil
}

type fakeClipStream struct {
	mu       sync.Mutex
	chunks   []ports.AudioChunk
	index    int
	recvFn   func() (ports.AudioChunk, error)
	closeFn  func()
	closeErr error
	closes   int
}

func (s *fakeClipStream) Recv() (ports.AudioChunk, error) {
	s.mu.Lock()
	if s.index < len(s.chunks) {
		chunk := s.chunks[s.index]
		s.index++
		s.mu.Unlock()
		return chunk, nil
	}
	fn := s.recvFn
	s.mu.Unlock()
	if fn != nil {
		return fn()
	}
	return ports.AudioChunk{}, io.EOF
}

func (s *fakeClipStream) Close() error {
	s.mu.Lock()
	s.closes++
	closeFn := s.closeFn
	s.mu.Unlock()
	if closeFn != nil {
		closeFn()
	}
	return s.closeErr
}

func (s *fakeClipStream) closeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closes
}

// ---- playback ----

type fakePlaybackStream struct {
	mu        sync.Mutex
	info      ports.PlaybackInfo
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

func (s *fakePlaybackStream) Info() ports.PlaybackInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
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
	mu             sync.Mutex
	streams        []*fakePlaybackStream
	reqs           []ports.PlaybackRequest
	negotiated     ports.PlaybackInfo
	haveNegotiated bool
	openErr        error
	openErrAt      int
	openErrByCall  map[int]error
	openCalls      int
	writeErr       error
	drainErr       error
	active         atomic.Int32
	maxActive      atomic.Int32
}

func newFakeAudioOutput() *fakeAudioOutput {
	return &fakeAudioOutput{}
}

func (f *fakeAudioOutput) setPlaybackInfo(rate, channels int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.negotiated = ports.PlaybackInfo{SampleRate: rate, Channels: channels}
	f.haveNegotiated = true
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

func (f *fakeAudioOutput) setOpenErrByCall(call int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.openErrByCall == nil {
		f.openErrByCall = map[int]error{}
	}
	f.openErrByCall[call] = err
}

func (f *fakeAudioOutput) OpenPlayback(_ context.Context, req ports.PlaybackRequest) (ports.PlaybackStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	f.openCalls++
	if err := f.openErrByCall[f.openCalls]; err != nil {
		return nil, err
	}
	if f.openErr != nil && (f.openErrAt == 0 || f.openCalls == f.openErrAt) {
		return nil, f.openErr
	}
	stream := newFakePlaybackStream()
	stream.info.SampleRate = req.SampleRate
	stream.info.Channels = req.Channels
	if f.haveNegotiated {
		stream.info = f.negotiated
	}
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

// ---- audio devices ----

type fakeAudioDevices struct {
	mu      sync.Mutex
	devices ports.AudioDevices
	err     error
}

func (f *fakeAudioDevices) ListAudioDevices(_ context.Context) (ports.AudioDevices, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return ports.AudioDevices{}, f.err
	}
	return f.devices, nil
}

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

type testArbiterConfig struct {
	DecisionProfileID    engines.ProfileID
	DecisionInstructions string
	MainSystemPrompt     string
	RetortPrompt         string
}

type testArbiterInput struct {
	ConversationID string
	CurrentReply   string
	UserPhrase     string
}

type testDecisionAnswer struct {
	QuestionKey   string
	Choice        string
	Confidence    *float64
	Threshold     *float64
	Probabilities map[string]float64
	Refusal       string
	ResponseID    string
	Model         string
	Provider      string
	RawResponse   json.RawMessage
}

type testArbiterResult struct {
	Decision  ports.ArbiterDecision
	Directive string
	Fallback  string
	Failed    bool
	Attempted *bool
	Usage     *ports.DecisionTokenUsage
	Answer    *testDecisionAnswer
}

type fakePreferences struct {
	mu             sync.Mutex
	bargeIn        bool
	bargeInErr     error
	microphone     bool
	microphoneErr  error
	lilyVoice      bool
	lilyVoiceErr   error
	volume         float64
	volumeErr      error
	ttsVoice       string
	ttsVoiceErr    error
	phraseLimit    int
	phraseLimitErr error
	phraseCalls    int
	playbackErr    error
	arbiterCfg     testArbiterConfig
	arbiterCfgErr  error
	noise          ports.NoiseSuppression
	noiseErr       error
	inputDevice    string
	inputDevErr    error
	outputDevice   string
	outputDevErr   error
}

func newFakePreferences() *fakePreferences {
	return &fakePreferences{
		microphone:  true,
		lilyVoice:   true,
		volume:      1.0,
		phraseLimit: 120,
		arbiterCfg: testArbiterConfig{
			DecisionProfileID: "decision-1",
		},
		noise: ports.NoiseSuppression{Enabled: true, Db: 15},
	}
}

func (p *fakePreferences) BargeInEnabled(_ context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bargeIn, p.bargeInErr
}

func (p *fakePreferences) MicrophoneEnabled(_ context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.microphone, p.microphoneErr
}

func (p *fakePreferences) LilyVoiceEnabled(_ context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lilyVoice, p.lilyVoiceErr
}

func (p *fakePreferences) setMicrophoneEnabled(enabled bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.microphone, p.microphoneErr = enabled, err
}

func (p *fakePreferences) setLilyVoiceEnabled(enabled bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lilyVoice, p.lilyVoiceErr = enabled, err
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

func (p *fakePreferences) TTSPhraseLimitRunes(_ context.Context) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.phraseCalls++
	if p.phraseLimitErr != nil {
		return 0, p.phraseLimitErr
	}
	return p.phraseLimit, nil
}

func (p *fakePreferences) setTTSPhraseLimit(limit int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.phraseLimit = limit
}

func (p *fakePreferences) setTTSPhraseLimitErr(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.phraseLimitErr = err
}

func (p *fakePreferences) phraseLimitCalls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.phraseCalls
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

func (p *fakePreferences) arbiterConfigSnapshot() (testArbiterConfig, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.arbiterCfgErr != nil {
		return testArbiterConfig{}, p.arbiterCfgErr
	}
	return p.arbiterCfg, nil
}

func (p *fakePreferences) setArbiterConfig(cfg testArbiterConfig) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.arbiterCfg = cfg
}

func (p *fakePreferences) setArbiterConfigErr(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.arbiterCfgErr = err
}

func (p *fakePreferences) NoiseSuppression(_ context.Context) (ports.NoiseSuppression, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.noiseErr != nil {
		return ports.NoiseSuppression{}, p.noiseErr
	}
	return p.noise, nil
}

func (p *fakePreferences) setNoiseSuppression(pref ports.NoiseSuppression) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.noise = pref
}

func (p *fakePreferences) setNoiseSuppressionErr(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.noiseErr = err
}

func (p *fakePreferences) AudioInputDevice(_ context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.inputDevice, p.inputDevErr
}

func (p *fakePreferences) AudioOutputDevice(_ context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.outputDevice, p.outputDevErr
}

func (p *fakePreferences) setAudioInputDevice(id string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inputDevice, p.inputDevErr = id, err
}

func (p *fakePreferences) setAudioOutputDevice(id string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.outputDevice, p.outputDevErr = id, err
}

type fakeArbiter struct {
	mu       sync.Mutex
	prefs    *fakePreferences
	decideFn func(ctx context.Context, cfg testArbiterConfig, in testArbiterInput) (testArbiterResult, error)
	configs  []testArbiterConfig
	inputs   []testArbiterInput
}

type fakeInterruptionPreparation struct {
	config     testArbiterConfig
	configured bool
}

func (p fakeInterruptionPreparation) Configured() bool { return p.configured }

func (a *fakeArbiter) setDecideFn(
	fn func(ctx context.Context, cfg testArbiterConfig, in testArbiterInput) (testArbiterResult, error),
) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.decideFn = fn
}

func (a *fakeArbiter) Prepare(context.Context) (ports.InterruptionPreparation, error) {
	cfg := testArbiterConfig{DecisionProfileID: "decision-1"}
	if a.prefs != nil {
		var err error
		cfg, err = a.prefs.arbiterConfigSnapshot()
		if err != nil {
			return nil, err
		}
	}
	return fakeInterruptionPreparation{
		config:     cfg,
		configured: strings.TrimSpace(string(cfg.DecisionProfileID)) != "",
	}, nil
}

func (a *fakeArbiter) Resolve(
	ctx context.Context,
	preparation ports.InterruptionPreparation,
	in ports.InterruptionInput,
) ports.InterruptionResult {
	prep, ok := preparation.(fakeInterruptionPreparation)
	if !ok {
		return ports.InterruptionResult{Decision: ports.ArbiterYield}
	}
	input := testArbiterInput{
		ConversationID: in.ConversationID,
		CurrentReply:   in.CurrentReply,
		UserPhrase:     in.UserPhrase,
	}
	a.mu.Lock()
	a.configs = append(a.configs, prep.config)
	a.inputs = append(a.inputs, input)
	fn := a.decideFn
	a.mu.Unlock()

	var (
		result testArbiterResult
		err    error
	)
	if fn != nil {
		result, err = fn(ctx, prep.config, input)
	} else {
		result = testArbiterResult{Decision: ports.ArbiterYield}
	}
	decision := result.Decision
	fallback := result.Fallback
	failed := result.Failed
	if err != nil {
		decision = ports.ArbiterYield
		failed = true
		if fallback == "" {
			fallback = testFallbackForError(err)
		}
	}
	switch decision {
	case ports.ArbiterYield, ports.ArbiterContinue, ports.ArbiterRetort:
	default:
		decision = ports.ArbiterYield
		failed = true
		if fallback == "" {
			fallback = "invalid_response"
		}
	}
	directive := result.Directive
	if decision == ports.ArbiterRetort && directive == "" && err == nil {
		directive = strings.TrimSpace(prep.config.RetortPrompt)
		if directive == "" {
			directive = testRetortPrompt
		}
	}
	attempted := true
	if result.Attempted != nil {
		attempted = *result.Attempted
	}
	return ports.InterruptionResult{
		Decision:  decision,
		Directive: directive,
		Fallback:  fallback,
		Attempted: attempted,
		Failed:    failed,
		ProfileID: prep.config.DecisionProfileID,
		Tokens:    result.Usage,
		Detail:    testDecisionDetail(decision, fallback, result.Answer),
		Err:       err,
	}
}

func testFallbackForError(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "provider_error"
	}
}

func testDecisionDetail(
	decision ports.ArbiterDecision,
	fallback string,
	answer *testDecisionAnswer,
) *ports.DecisionDetail {
	detail := &ports.DecisionDetail{
		Effective: string(decision),
		Fallback:  fallback,
	}
	if answer == nil {
		return detail
	}
	detail.QuestionKey = answer.QuestionKey
	detail.ModelChoice = answer.Choice
	detail.Confidence = answer.Confidence
	detail.Threshold = answer.Threshold
	detail.Probabilities = answer.Probabilities
	detail.Refusal = answer.Refusal
	detail.ResponseID = answer.ResponseID
	detail.Model = answer.Model
	detail.Provider = answer.Provider
	detail.Response = answer.RawResponse
	return detail
}

func (a *fakeArbiter) inputSnapshot() []testArbiterInput {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]testArbiterInput, len(a.inputs))
	copy(out, a.inputs)
	return out
}

func (a *fakeArbiter) configSnapshot() []testArbiterConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]testArbiterConfig, len(a.configs))
	copy(out, a.configs)
	return out
}

const testRetortPrompt = "test default retort directive"

// ---- test environment ----

type testEnv struct {
	t             *testing.T
	svc           *Service
	sink          *recordingSink
	dialogue      *fakeDialogue
	conversations ports.Dialogue
	convID        string
	profiles      *fakeProfiles
	prefs         *fakePreferences
	input         *fakeAudioInput
	output        *fakeAudioOutput
	vadFactory    *fakeVADFactory
	sttFactory    *fakeSTTFactory
	ttsFactory    *fakeTTSFactory
	arbiter       *fakeArbiter
	spool         *fakeEventSpool
	echo          ports.EchoCancellerFactory
	devices       *fakeAudioDevices
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dialogue := newFakeDialogue()
	convID := dialogue.createConversation("Test conversation")
	prefs := newFakePreferences()
	return &testEnv{
		t:          t,
		sink:       &recordingSink{},
		dialogue:   dialogue,
		convID:     convID,
		profiles:   newFakeProfiles(),
		prefs:      prefs,
		input:      newFakeAudioInput(16000, 1),
		output:     newFakeAudioOutput(),
		vadFactory: newFakeVADFactory(),
		sttFactory: newFakeSTTFactory(),
		ttsFactory: newFakeTTSFactory(),
		arbiter:    &fakeArbiter{prefs: prefs},
	}
}

func (e *testEnv) addControlledReply() *controlledDialogueReply {
	return e.dialogue.addControlledReply()
}

func (e *testEnv) start(opts ...Option) *testEnv {
	e.t.Helper()
	conversations := e.conversations
	if conversations == nil {
		conversations = e.dialogue
	}
	if e.arbiter.prefs == nil {
		e.arbiter.prefs = e.prefs
	}
	deps := Dependencies{
		Conversations: conversations,
		Profiles:      e.profiles,
		Preferences:   e.prefs,
		Interruptions: e.arbiter,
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
	if e.spool != nil {
		deps.Spool = e.spool
	}
	if e.echo != nil {
		deps.Echo = e.echo
	}
	if e.devices != nil {
		deps.AudioDevices = e.devices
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

func (e *testEnv) messages(convID string) []fakeMessage {
	e.t.Helper()
	return e.dialogue.messages(convID)
}

func messageRolesTexts(messages []fakeMessage) []string {
	out := make([]string, 0, len(messages))
	for _, m := range messages {
		out = append(out, m.Role+":"+m.Text)
	}
	return out
}
