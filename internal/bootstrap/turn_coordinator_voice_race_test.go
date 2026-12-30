package bootstrap

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sqliteadapter "github.com/lynvael/Lily/adapters/persistence/sqlite"
	"github.com/lynvael/Lily/internal/audio"
	dialogueadapter "github.com/lynvael/Lily/internal/bootstrap/internal/dialogue"
	toolsexecutor "github.com/lynvael/Lily/internal/bootstrap/internal/toolsexecutor"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type raceEmitter struct {
	mu           sync.Mutex
	events       []speechFlowEvent
	blockStarted bool
	startedOnce  sync.Once
	startedIn    chan struct{}
	startedOut   chan struct{}
	blockDelta   bool
	deltaOnce    sync.Once
	deltaIn      chan struct{}
	deltaOut     chan struct{}
}

func newRaceEmitter(blockStarted bool) *raceEmitter {
	return &raceEmitter{
		blockStarted: blockStarted,
		startedIn:    make(chan struct{}),
		startedOut:   make(chan struct{}),
		deltaIn:      make(chan struct{}),
		deltaOut:     make(chan struct{}),
	}
}

func (e *raceEmitter) armDeltaBlock() {
	e.mu.Lock()
	e.blockDelta = true
	e.mu.Unlock()
}

func (e *raceEmitter) Emit(name string, data any) {
	if name == ui.EventReplyStarted && e.blockStarted {
		e.startedOnce.Do(func() {
			close(e.startedIn)
			<-e.startedOut
		})
	}
	if name == ui.EventReplyDelta {
		e.mu.Lock()
		block := e.blockDelta
		e.mu.Unlock()
		if block {
			e.deltaOnce.Do(func() {
				close(e.deltaIn)
				<-e.deltaOut
			})
		}
	}
	e.mu.Lock()
	e.events = append(e.events, speechFlowEvent{name: name, data: data})
	e.mu.Unlock()
}

func (e *raceEmitter) snapshotEvents() []speechFlowEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]speechFlowEvent(nil), e.events...)
}

func (e *raceEmitter) releaseDelta() {
	select {
	case <-e.deltaOut:
	default:
		close(e.deltaOut)
	}
}

func (e *raceEmitter) has(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, ev := range e.events {
		if ev.name == name {
			return true
		}
	}
	return false
}

func (e *raceEmitter) count(name string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, ev := range e.events {
		if ev.name == name {
			n++
		}
	}
	return n
}

func (e *raceEmitter) releaseStarted() {
	select {
	case <-e.startedOut:
	default:
		close(e.startedOut)
	}
}

type raceVoiceUsage struct {
	mu     sync.Mutex
	speech []voiceports.SpeechUsageEntry
}

func (u *raceVoiceUsage) RecordSpeechUsage(_ context.Context, entry voiceports.SpeechUsageEntry) error {
	u.mu.Lock()
	u.speech = append(u.speech, entry)
	u.mu.Unlock()
	return nil
}

func (u *raceVoiceUsage) RecordDecisionUsage(context.Context, voiceports.DecisionUsageEntry) error {
	return nil
}

func (u *raceVoiceUsage) speechEntries() []voiceports.SpeechUsageEntry {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]voiceports.SpeechUsageEntry(nil), u.speech...)
}

type raceSTTFactory struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	calls   atomic.Int32
}

func newRaceSTTFactory() *raceSTTFactory {
	return &raceSTTFactory{entered: make(chan struct{}), release: make(chan struct{})}
}

func (f *raceSTTFactory) Build(context.Context, engines.ProfileID) (voiceports.Transcriber, error) {
	return &raceTranscriber{factory: f}, nil
}

type raceTranscriber struct{ factory *raceSTTFactory }

func (t *raceTranscriber) Transcribe(ctx context.Context, _ voiceports.TranscribeRequest) (voiceports.Transcript, error) {
	t.factory.calls.Add(1)
	t.factory.once.Do(func() { close(t.factory.entered) })
	select {
	case <-t.factory.release:
		return voiceports.Transcript{Text: "stale voice input"}, nil
	case <-ctx.Done():
		return voiceports.Transcript{}, ctx.Err()
	}
}

func (t *raceTranscriber) Close() error { return nil }

type raceDialogue struct {
	inner      voiceports.Dialogue
	mu         sync.Mutex
	calls      int
	entered    chan struct{}
	returned   chan error
	enterOnce  sync.Once
	returnOnce sync.Once
}

func newRaceDialogue(inner voiceports.Dialogue) *raceDialogue {
	return &raceDialogue{
		inner:    inner,
		entered:  make(chan struct{}),
		returned: make(chan error, 1),
	}
}

func (d *raceDialogue) SendMessages(ctx context.Context, texts []string, directive string) (string, error) {
	d.mu.Lock()
	d.calls++
	d.mu.Unlock()
	d.enterOnce.Do(func() { close(d.entered) })
	replyID, err := d.inner.SendMessages(ctx, texts, directive)
	d.returnOnce.Do(func() { d.returned <- err })
	return replyID, err
}

func (d *raceDialogue) AppendUserMessages(ctx context.Context, texts []string) ([]string, error) {
	return d.inner.AppendUserMessages(ctx, texts)
}

func (d *raceDialogue) CancelReply(ctx context.Context, replyID string) error {
	return d.inner.CancelReply(ctx, replyID)
}

func (d *raceDialogue) callCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

type raceAssembledEnv struct {
	db       *sqliteadapter.DB
	conv     *conversationapp.Service
	coord    *turnCoordinator
	emitter  *raceEmitter
	voice    *voiceapp.Service
	dialogue *raceDialogue
	stt      *raceSTTFactory
	usage    *raceVoiceUsage
	sink     *sqliteE2ESink
	input    *sqliteE2EInput
	tts      *speechFlowTTSFactory
	prefs    *sqliteE2EPrefs
}

func newRaceAssembledEnv(
	t *testing.T,
	model convports.ChatModel,
	blockStarted bool,
) *raceAssembledEnv {
	t.Helper()
	return newRaceAssembledEnvWith(t, model, blockStarted, speechFlowAudioOutput{})
}

func newRaceAssembledEnvWith(
	t *testing.T,
	model convports.ChatModel,
	blockStarted bool,
	output voiceports.AudioOutput,
	voiceOpts ...voiceapp.Option,
) *raceAssembledEnv {
	t.Helper()
	ctx := context.Background()
	db := openTempDialogueDB(t)
	repo := sqliteadapter.NewDialogueRepository(db)
	convSvc := conversationapp.NewService(
		repo,
		sqliteTestFactory{model: model},
		sqliteE2EProfiles{},
		toolsexecutor.NewExecutor(nil),
		conversationapp.WithLogger(discardLogger()),
	)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, convSvc.Shutdown(stopCtx))
	})
	settingsSvc := newTestSettingsService(t, &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())})
	require.NoError(t, settingsSvc.Load(ctx))
	lilySvc := newLilyTestService(t, convSvc, settingsSvc, newTestDecisionFactory())
	emitter := newRaceEmitter(blockStarted)
	coord := newTurnCoordinator(convSvc, lilySvc, ui.NewReplyEventSink(emitter, nil), discardLogger())
	stt := newRaceSTTFactory()
	tts := &speechFlowTTSFactory{}
	input := newSQLiteE2EInput()
	usage := &raceVoiceUsage{}
	sink := &sqliteE2ESink{}
	prefs := &sqliteE2EPrefs{lilyVoice: true}
	dialogue := newRaceDialogue(dialogueadapter.New(coord))
	allOpts := []voiceapp.Option{
		voiceapp.WithLogger(discardLogger()), voiceapp.WithEventSink(sink),
		voiceapp.WithSentenceSplitterConfig(voiceapp.SentenceSplitterConfig{SoftLimitRunes: 5}),
		voiceapp.WithCaptureBufferCapacity(64),
	}
	allOpts = append(allOpts, voiceOpts...)
	voiceSvc, err := voiceapp.NewService(ctx, voiceapp.Dependencies{
		Conversations: dialogue,
		Profiles:      sqliteE2EProfiles{},
		Preferences:   prefs,
		Interruptions: unconfiguredInterruption{},
		Transcribers:  stt,
		Synthesizers:  tts,
		VAD:           newSQLiteE2EVADFactory(0.01),
		AudioInput:    input,
		AudioOutput:   output,
		Usage:         usage,
	}, allOpts...)
	require.NoError(t, err)
	coord.setVoice(voiceSvc)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, voiceSvc.Stop(stopCtx))
	})
	return &raceAssembledEnv{
		db: db, conv: convSvc, coord: coord, emitter: emitter, voice: voiceSvc,
		dialogue: dialogue, stt: stt, usage: usage, sink: sink, input: input, tts: tts, prefs: prefs,
	}
}

func (e *raceAssembledEnv) pushSpeech(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	capture := e.input.current()
	require.NotNil(t, capture)
	for i := 0; i < 10; i++ {
		samples := make([]float32, audio.FrameSize)
		for j := range samples {
			samples[j] = 0.3
		}
		require.True(t, capture.push(ctx, voiceports.AudioFrame{
			Samples: samples, SampleRate: 16000, Channels: 1,
		}))
	}
	for i := 0; i < 8; i++ {
		require.True(t, capture.push(ctx, voiceports.AudioFrame{
			Samples: make([]float32, audio.FrameSize), SampleRate: 16000, Channels: 1,
		}))
	}
}

func waitRaceFor(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	require.Eventually(t, cond, 5*time.Second, 2*time.Millisecond, desc)
}

type raceBlockingChatModel struct {
	block chan struct{}
}

func (m *raceBlockingChatModel) Stream(context.Context, convports.ChatRequest) (convports.ChatStream, error) {
	return &raceBlockingChatStream{model: m}, nil
}

func (m *raceBlockingChatModel) Close() error { return nil }

type raceBlockingChatStream struct {
	model *raceBlockingChatModel
	done  bool
}

func (s *raceBlockingChatStream) Recv() (convports.ChatChunk, error) {
	if s.done {
		return convports.ChatChunk{}, io.EOF
	}
	if s.model.block != nil {
		<-s.model.block
	}
	s.done = true
	return convports.ChatChunk{TextDelta: "text answer.", FinishReason: convports.FinishStop}, nil
}

func (s *raceBlockingChatStream) Close() error { return nil }

func TestAssembledStaleSTTAtTextBeginTurnBarrierActiveText(t *testing.T) {
	model := &raceBlockingChatModel{block: make(chan struct{})}
	env := newRaceAssembledEnv(t, model, true)
	ctx := context.Background()
	require.NoError(t, env.voice.EnableMic(ctx))
	waitRaceFor(t, "voice listening", func() bool {
		return env.voice.GetVoiceStatus().State == domain.VoiceListening
	})
	env.pushSpeech(t)
	select {
	case <-env.stt.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("voice STT did not start")
	}

	sendDone := make(chan struct {
		id  convdomain.MessageID
		err error
	}, 1)
	go func() {
		id, err := env.coord.SendText(ctx, "typed text")
		sendDone <- struct {
			id  convdomain.MessageID
			err error
		}{id: id, err: err}
	}()
	select {
	case <-env.emitter.startedIn:
	case <-time.After(3 * time.Second):
		t.Fatal("text turn did not reach ReplyStarted after BeginTurn")
	}

	// STT finishes after text BeginTurn committed but before Started reaches
	// voice. The stale voice send must be stopped at coordinator admission.
	close(env.stt.release)
	select {
	case <-env.dialogue.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("stale voice send did not reach dialogue adapter")
	}
	env.emitter.releaseStarted()

	var sendResult struct {
		id  convdomain.MessageID
		err error
	}
	select {
	case sendResult = <-sendDone:
	case <-time.After(3 * time.Second):
		t.Fatal("text send did not return")
	}
	require.NoError(t, sendResult.err)
	select {
	case err := <-env.dialogue.returned:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("stale voice send did not return after cancellation")
	}
	waitRaceFor(t, "stale STT usage recorded unattributed", func() bool {
		return env.sttUsageCount() == 1 && env.sttUsageMessageID() == ""
	})
	require.Equal(t, 1, env.dialogue.callCount())
	require.False(t, env.emitter.has(ui.EventReplyFailed))

	close(model.block)
	waitRaceFor(t, "text reply done", func() bool {
		return env.emitter.count(ui.EventReplyDone) == 1
	})
	waitRaceFor(t, "voice listening after text reply", func() bool {
		env.sink.mu.Lock()
		defer env.sink.mu.Unlock()
		return len(env.sink.states) > 0 &&
			env.sink.states[len(env.sink.states)-1].State == domain.VoiceListening &&
			env.sink.states[len(env.sink.states)-1].Error == ""
	})
	messages := sqliteHistoryMessages(t, &sqliteE2EEnv{convSvc: env.conv})
	require.Len(t, messages, 2)
	require.Equal(t, "typed text", messages[0].Text())
	require.Equal(t, "text answer.", messages[1].Text())
	require.Equal(t, convdomain.MessageCompleted, messages[1].Status())
	require.Equal(t, []string{"text answer."}, env.tts.texts())
	env.sink.mu.Lock()
	require.Empty(t, env.sink.transcripts)
	for _, state := range env.sink.states {
		require.NotEqual(t, "failed to send message", state.Error)
		require.Empty(t, state.Error)
	}
	env.sink.mu.Unlock()
}

func TestAssembledStaleSTTAtTextBeginTurnBarrierFastTextCompletion(t *testing.T) {
	model := &sqliteTestModel{script: []func(context.Context) (convports.ChatStream, error){
		func(context.Context) (convports.ChatStream, error) {
			return &sqliteTestStream{chunks: []convports.ChatChunk{
				{TextDelta: "text answer.", FinishReason: convports.FinishStop},
			}}, nil
		},
	}}
	env := newRaceAssembledEnv(t, model, true)
	ctx := context.Background()
	require.NoError(t, env.voice.EnableMic(ctx))
	waitRaceFor(t, "voice listening", func() bool {
		return env.voice.GetVoiceStatus().State == domain.VoiceListening
	})
	env.pushSpeech(t)
	select {
	case <-env.stt.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("voice STT did not start")
	}

	sendErr := make(chan error, 1)
	go func() {
		_, err := env.coord.SendText(ctx, "typed text")
		sendErr <- err
	}()
	select {
	case <-env.emitter.startedIn:
	case <-time.After(3 * time.Second):
		t.Fatal("text turn did not reach ReplyStarted after BeginTurn")
	}
	// Let the text generation finish in the database while voice has not yet
	// received Started; a late stale voice send must still be rejected.
	waitRaceFor(t, "text finalized while Started is pending", func() bool {
		page, err := env.conv.GetHistory(ctx, convports.HistoryPageQuery{Limit: 10})
		if err != nil || len(page.Messages) != 2 {
			return false
		}
		return page.Messages[1].Message.Status() == convdomain.MessageCompleted
	})

	close(env.stt.release)
	select {
	case <-env.dialogue.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("stale voice send did not reach dialogue adapter")
	}
	env.emitter.releaseStarted()
	select {
	case err := <-env.dialogue.returned:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("stale voice send did not return after cancellation")
	}
	select {
	case err := <-sendErr:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("text SendText did not return")
	}
	waitRaceFor(t, "text reply done", func() bool {
		return env.emitter.count(ui.EventReplyDone) == 1
	})
	waitRaceFor(t, "voice listening after fast text reply", func() bool {
		env.sink.mu.Lock()
		defer env.sink.mu.Unlock()
		return len(env.sink.states) > 0 &&
			env.sink.states[len(env.sink.states)-1].State == domain.VoiceListening &&
			env.sink.states[len(env.sink.states)-1].Error == ""
	})
	// Give a potential stale BeginTurn time to surface; no extra history row
	// or failed event may appear.
	time.Sleep(30 * time.Millisecond)
	messages := sqliteHistoryMessages(t, &sqliteE2EEnv{convSvc: env.conv})
	require.Len(t, messages, 2)
	require.Equal(t, "typed text", messages[0].Text())
	require.Equal(t, "text answer.", messages[1].Text())
	require.Equal(t, convdomain.MessageCompleted, messages[1].Status())
	require.Equal(t, 1, env.dialogue.callCount())
	require.Equal(t, 1, env.emitter.count(ui.EventReplyStarted))
	require.Equal(t, 1, env.emitter.count(ui.EventReplyDone))
	require.False(t, env.emitter.has(ui.EventReplyFailed))
	require.Equal(t, []string{"text answer."}, env.tts.texts())
	env.sink.mu.Lock()
	require.Empty(t, env.sink.transcripts)
	for _, state := range env.sink.states {
		require.Empty(t, state.Error)
	}
	env.sink.mu.Unlock()
	waitRaceFor(t, "stale STT usage recorded unattributed", func() bool {
		return env.sttUsageCount() == 1 && env.sttUsageMessageID() == ""
	})
}

func (e *raceAssembledEnv) sttUsageCount() int {
	n := 0
	for _, entry := range e.usage.speechEntries() {
		if entry.Kind == voiceports.UsageKindSTT {
			n++
		}
	}
	return n
}

func (e *raceAssembledEnv) sttUsageMessageID() string {
	for _, entry := range e.usage.speechEntries() {
		if entry.Kind == voiceports.UsageKindSTT {
			return entry.MessageID
		}
	}
	return "missing"
}

type raceVoiceRecorder struct {
	inner   replyEventHandler
	mu      sync.Mutex
	events  []voiceports.DialogueEvent
	settled []string
}

func (r *raceVoiceRecorder) HandleReplyEvent(ev voiceports.DialogueEvent) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
	r.inner.HandleReplyEvent(ev)
}

func (r *raceVoiceRecorder) HandleReplySettled(replyID string, err error) {
	r.mu.Lock()
	r.settled = append(r.settled, replyID)
	r.mu.Unlock()
	r.inner.HandleReplySettled(replyID, err)
}

func (r *raceVoiceRecorder) snapshot() ([]voiceports.DialogueEvent, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]voiceports.DialogueEvent(nil), r.events...),
		append([]string(nil), r.settled...)
}

func TestAssembledPreviousTerminalDeliveredBeforeNextStarted(t *testing.T) {
	model := &sqliteTestModel{script: []func(context.Context) (convports.ChatStream, error){
		func(context.Context) (convports.ChatStream, error) {
			return &sqliteTestStream{chunks: []convports.ChatChunk{
				{TextDelta: "first answer.", FinishReason: convports.FinishStop},
			}}, nil
		},
		func(context.Context) (convports.ChatStream, error) {
			return &sqliteTestStream{chunks: []convports.ChatChunk{
				{TextDelta: "second answer.", FinishReason: convports.FinishStop},
			}}, nil
		},
	}}
	env := newRaceAssembledEnv(t, model, false)
	ctx := context.Background()
	env.prefs.lilyVoice = false
	env.emitter.armDeltaBlock()
	recorder := &raceVoiceRecorder{inner: env.voice}
	env.coord.setVoice(recorder)

	firstID, err := env.coord.SendText(ctx, "first")
	require.NoError(t, err)
	select {
	case <-env.emitter.deltaIn:
	case <-time.After(3 * time.Second):
		t.Fatal("first delta dispatch did not block")
	}
	waitRaceFor(t, "first terminal persisted while delta pending", func() bool {
		page, queryErr := env.conv.GetHistory(ctx, convports.HistoryPageQuery{Limit: 10})
		if queryErr != nil || len(page.Messages) != 2 {
			return false
		}
		return page.Messages[1].Message.Status() == convdomain.MessageCompleted
	})

	secondDone := make(chan struct {
		id  convdomain.MessageID
		err error
	}, 1)
	go func() {
		id, sendErr := env.coord.SendText(ctx, "second")
		secondDone <- struct {
			id  convdomain.MessageID
			err error
		}{id: id, err: sendErr}
	}()
	waitRaceFor(t, "second turn accepted while old terminal pending delivery", func() bool {
		page, queryErr := env.conv.GetHistory(ctx, convports.HistoryPageQuery{Limit: 10})
		return queryErr == nil && len(page.Messages) == 4
	})
	events, _ := recorder.snapshot()
	for _, ev := range events {
		if ev.MessageID != string(firstID) && ev.Kind == voiceports.DialogueStarted {
			t.Fatal("second Started dispatched before previous terminal delivery")
		}
	}
	env.emitter.releaseDelta()
	var second struct {
		id  convdomain.MessageID
		err error
	}
	select {
	case second = <-secondDone:
	case <-time.After(3 * time.Second):
		t.Fatal("second SendText deadlocked behind previous pump")
	}
	require.NoError(t, second.err)
	require.NotEqual(t, firstID, second.id)
	waitRaceFor(t, "second reply settled", func() bool {
		events, settled := recorder.snapshot()
		_ = events
		return len(settled) >= 2 && settled[len(settled)-1] == string(second.id)
	})
	events, settled := recorder.snapshot()
	oldDoneIdx, newStartedIdx := -1, -1
	for i, ev := range events {
		if ev.MessageID == string(firstID) && ev.Kind == voiceports.DialogueDone {
			oldDoneIdx = i
		}
		if ev.MessageID == string(second.id) && ev.Kind == voiceports.DialogueStarted {
			newStartedIdx = i
		}
	}
	require.GreaterOrEqual(t, oldDoneIdx, 0)
	require.GreaterOrEqual(t, newStartedIdx, 0)
	require.Less(t, oldDoneIdx, newStartedIdx, "old terminal must dispatch before new Started")
	require.Len(t, settled, 2)
	require.Equal(t, string(firstID), settled[0])
	messages := sqliteHistoryMessages(t, &sqliteE2EEnv{convSvc: env.conv})
	require.Len(t, messages, 4)
	require.Equal(t, "first", messages[0].Text())
	require.Equal(t, "first answer.", messages[1].Text())
	require.Equal(t, "second", messages[2].Text())
	require.Equal(t, "second answer.", messages[3].Text())
	require.Equal(t, convdomain.MessageCompleted, messages[1].Status())
	require.Equal(t, convdomain.MessageCompleted, messages[3].Status())
}

func phraseToolModel() *sqliteTestModel {
	return &sqliteTestModel{script: []func(context.Context) (convports.ChatStream, error){
		func(context.Context) (convports.ChatStream, error) {
			return &sqliteTestStream{chunks: []convports.ChatChunk{
				{TextDelta: "One. "},
				{TextDelta: "Two. "},
				{
					ToolCalls: []convports.ToolCallDelta{{
						Index:          0,
						ID:             "call_1",
						Name:           "custom",
						ArgumentsDelta: `{"title":"x"}`,
					}},
					FinishReason: convports.FinishToolCalls,
				},
			}}, nil
		},
		func(context.Context) (convports.ChatStream, error) {
			return &sqliteTestStream{chunks: []convports.ChatChunk{
				{TextDelta: "Three."},
				{FinishReason: convports.FinishStop},
			}}, nil
		},
		func(context.Context) (convports.ChatStream, error) {
			return &sqliteTestStream{chunks: []convports.ChatChunk{
				{TextDelta: "Second answer.", FinishReason: convports.FinishStop},
			}}, nil
		},
	}}
}

func phraseStreamedModel() *sqliteTestModel {
	return &sqliteTestModel{script: []func(context.Context) (convports.ChatStream, error){
		func(context.Context) (convports.ChatStream, error) {
			return &sqliteTestStream{chunks: []convports.ChatChunk{
				{TextDelta: "One. "},
				{TextDelta: "Two. "},
				{TextDelta: "Three.", FinishReason: convports.FinishStop},
			}}, nil
		},
		func(context.Context) (convports.ChatStream, error) {
			return &sqliteTestStream{chunks: []convports.ChatChunk{
				{TextDelta: "Second answer.", FinishReason: convports.FinishStop},
			}}, nil
		},
	}}
}

func installBlockingSynth(
	t *testing.T,
	env *raceAssembledEnv,
) (started <-chan struct{}, canceled <-chan struct{}) {
	t.Helper()
	startedCh := make(chan struct{})
	canceledCh := make(chan struct{})
	var startOnce, cancelOnce sync.Once
	env.tts.setSynthFn(func(ctx context.Context, req voiceports.SynthesizeRequest) (voiceports.AudioClip, error) {
		if req.Text == "One." {
			startOnce.Do(func() { close(startedCh) })
			<-ctx.Done()
			cancelOnce.Do(func() { close(canceledCh) })
			return voiceports.AudioClip{}, ctx.Err()
		}
		return voiceports.AudioClip{Samples: []float32{0.1, -0.2}, SampleRate: 24000, Channels: 1}, nil
	})
	return startedCh, canceledCh
}

func interfaceIndex(events []speechFlowEvent, name string, pred func(any) bool) int {
	for i, ev := range events {
		if ev.name == name && (pred == nil || pred(ev.data)) {
			return i
		}
	}
	return -1
}

func TestAssembledNewTextCancelsBlockedTerminalPhraseAck(t *testing.T) {
	env := newRaceAssembledEnvWith(t, phraseToolModel(), false, speechFlowAudioOutput{},
		voiceapp.WithPhraseQueueCapacity(1),
		voiceapp.WithSentenceSplitterConfig(voiceapp.SentenceSplitterConfig{SoftLimitRunes: 4}))
	ctx := context.Background()
	synthStarted, synthCanceled := installBlockingSynth(t, env)

	firstID, err := env.coord.SendText(ctx, "first text")
	require.NoError(t, err)
	select {
	case <-synthStarted:
	case <-time.After(3 * time.Second):
		events := env.emitter.snapshotEvents()
		names := make([]string, 0, len(events))
		for _, ev := range events {
			names = append(names, ev.name)
		}
		t.Fatalf("first phrase synthesis did not start; events=%v tts=%v status=%+v", names, env.tts.texts(), env.voice.GetVoiceStatus())
	}
	waitRaceFor(t, "UI old reply.done while voice terminal ack is blocked", func() bool {
		return env.emitter.count(ui.EventReplyDone) == 1
	})
	require.Equal(t, []string{"One."}, env.tts.texts())

	secondDone := make(chan struct {
		id  convdomain.MessageID
		err error
	}, 1)
	go func() {
		id, sendErr := env.coord.SendText(ctx, "second text")
		secondDone <- struct {
			id  convdomain.MessageID
			err error
		}{id: id, err: sendErr}
	}()
	select {
	case second := <-secondDone:
		require.NoError(t, second.err)
		require.NotEqual(t, firstID, second.id)
	case <-time.After(3 * time.Second):
		t.Fatal("new text SendText deadlocked behind old terminal deferredAck")
	}
	select {
	case <-synthCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis was not canceled on admission")
	}
	waitRaceFor(t, "new reply done", func() bool {
		return env.emitter.count(ui.EventReplyDone) == 2
	})
	waitRaceFor(t, "voice idle after replacement", func() bool {
		return env.voice.GetVoiceStatus().State == domain.VoiceIdle
	})
	waitRaceFor(t, "only old and new phrases synthesized", func() bool {
		texts := env.tts.texts()
		return len(texts) == 2 && texts[0] == "One." && texts[1] == "Second answer."
	})
	events := env.emitter.snapshotEvents()
	firstDone := interfaceIndex(events, ui.EventReplyDone, func(data any) bool {
		payload, ok := data.(ui.ReplyDonePayload)
		return ok && payload.MessageID == string(firstID)
	})
	secondStarted := interfaceIndex(events, ui.EventReplyStarted, func(data any) bool {
		payload, ok := data.(ui.ReplyStartedPayload)
		return ok && payload.MessageID != string(firstID) && payload.MessageID != ""
	})
	require.GreaterOrEqual(t, firstDone, 0)
	require.GreaterOrEqual(t, secondStarted, 0)
	require.Less(t, firstDone, secondStarted, "old reply.done must precede new reply.started in UI")
	messages := sqliteHistoryMessages(t, &sqliteE2EEnv{convSvc: env.conv})
	require.Len(t, messages, 4)
	require.Equal(t, "first text", messages[0].Text())
	require.Equal(t, convdomain.MessageCompleted, messages[1].Status())
	require.Equal(t, "second text", messages[2].Text())
	require.Equal(t, "Second answer.", messages[3].Text())
	require.Equal(t, convdomain.MessageCompleted, messages[3].Status())
}

func TestAssembledNewTextCancelsBlockedDeltaAckBeforeOldDone(t *testing.T) {
	env := newRaceAssembledEnvWith(t, phraseStreamedModel(), false, speechFlowAudioOutput{},
		voiceapp.WithPhraseQueueCapacity(1),
		voiceapp.WithSentenceSplitterConfig(voiceapp.SentenceSplitterConfig{SoftLimitRunes: 4}))
	ctx := context.Background()
	synthStarted, synthCanceled := installBlockingSynth(t, env)

	firstID, err := env.coord.SendText(ctx, "first text")
	require.NoError(t, err)
	select {
	case <-synthStarted:
	case <-time.After(3 * time.Second):
		events := env.emitter.snapshotEvents()
		names := make([]string, 0, len(events))
		for _, ev := range events {
			names = append(names, ev.name)
		}
		t.Fatalf("first phrase synthesis did not start; events=%v tts=%v status=%+v", names, env.tts.texts(), env.voice.GetVoiceStatus())
	}
	// Delta 3 is held in deferredAck and the old terminal has not reached UI yet.
	waitRaceFor(t, "old generation finalized while delta ack is blocked", func() bool {
		page, queryErr := env.conv.GetHistory(ctx, convports.HistoryPageQuery{Limit: 10})
		return queryErr == nil && len(page.Messages) == 2 &&
			page.Messages[1].Message.Status() == convdomain.MessageCompleted
	})
	require.Zero(t, env.emitter.count(ui.EventReplyDone))

	secondDone := make(chan error, 1)
	go func() {
		_, sendErr := env.coord.SendText(ctx, "second text")
		secondDone <- sendErr
	}()
	select {
	case sendErr := <-secondDone:
		require.NoError(t, sendErr)
	case <-time.After(3 * time.Second):
		t.Fatal("new text SendText deadlocked behind old delta deferredAck")
	}
	select {
	case <-synthCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis was not canceled on admission")
	}
	waitRaceFor(t, "both replies done", func() bool {
		return env.emitter.count(ui.EventReplyDone) == 2
	})
	waitRaceFor(t, "only old and new phrases synthesized", func() bool {
		texts := env.tts.texts()
		return len(texts) == 2 && texts[0] == "One." && texts[1] == "Second answer."
	})
	events := env.emitter.snapshotEvents()
	firstDone := interfaceIndex(events, ui.EventReplyDone, func(data any) bool {
		payload, ok := data.(ui.ReplyDonePayload)
		return ok && payload.MessageID == string(firstID)
	})
	secondStarted := interfaceIndex(events, ui.EventReplyStarted, func(data any) bool {
		payload, ok := data.(ui.ReplyStartedPayload)
		return ok && payload.MessageID != string(firstID) && payload.MessageID != ""
	})
	require.GreaterOrEqual(t, firstDone, 0)
	require.GreaterOrEqual(t, secondStarted, 0)
	require.Less(t, firstDone, secondStarted)
}

type raceBlockingWriteOutput struct {
	mu           sync.Mutex
	streams      int
	writeIn      chan struct{}
	writeRelease chan struct{}
	writeInOnce  sync.Once
	writeRelOnce sync.Once
}

func newRaceBlockingWriteOutput() *raceBlockingWriteOutput {
	return &raceBlockingWriteOutput{
		writeIn:      make(chan struct{}),
		writeRelease: make(chan struct{}),
	}
}

func (o *raceBlockingWriteOutput) OpenPlayback(
	_ context.Context,
	req voiceports.PlaybackRequest,
) (voiceports.PlaybackStream, error) {
	o.mu.Lock()
	o.streams++
	first := o.streams == 1
	o.mu.Unlock()
	return &raceBlockingWriteStream{
		info:   voiceports.PlaybackInfo{SampleRate: req.SampleRate, Channels: req.Channels},
		output: o,
		block:  first,
	}, nil
}

type raceBlockingWriteStream struct {
	info      voiceports.PlaybackInfo
	output    *raceBlockingWriteOutput
	block     bool
	closeOnce sync.Once
	closed    chan struct{}
}

func (s *raceBlockingWriteStream) Info() voiceports.PlaybackInfo { return s.info }
func (s *raceBlockingWriteStream) Write(ctx context.Context, _ []float32) error {
	if !s.block {
		return nil
	}
	s.output.writeInOnce.Do(func() { close(s.output.writeIn) })
	select {
	case <-s.output.writeRelease:
		s.output.writeRelOnce.Do(func() { close(s.output.writeRelease) })
		return errors.New("blocked write released")
	case <-ctx.Done():
		s.output.writeRelOnce.Do(func() { close(s.output.writeRelease) })
		return ctx.Err()
	}
}
func (s *raceBlockingWriteStream) SetVolume(float64) error { return nil }
func (s *raceBlockingWriteStream) Drain(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}
func (s *raceBlockingWriteStream) Close() error {
	s.closeOnce.Do(func() {
		if s.closed != nil {
			close(s.closed)
		}
		s.output.writeRelOnce.Do(func() { close(s.output.writeRelease) })
	})
	return nil
}

func TestAssembledNewTextCancelsBlockedPlaybackWrite(t *testing.T) {
	output := newRaceBlockingWriteOutput()
	env := newRaceAssembledEnvWith(t, phraseToolModel(), false, output,
		voiceapp.WithPhraseQueueCapacity(1),
		voiceapp.WithSentenceSplitterConfig(voiceapp.SentenceSplitterConfig{SoftLimitRunes: 4}))
	ctx := context.Background()
	firstID, err := env.coord.SendText(ctx, "first text")
	require.NoError(t, err)
	select {
	case <-output.writeIn:
	case <-time.After(3 * time.Second):
		t.Fatal("first playback Write did not block")
	}
	waitRaceFor(t, "UI old reply.done while Write is blocked", func() bool {
		return env.emitter.count(ui.EventReplyDone) == 1
	})

	secondDone := make(chan struct {
		id  convdomain.MessageID
		err error
	}, 1)
	go func() {
		id, sendErr := env.coord.SendText(ctx, "second text")
		secondDone <- struct {
			id  convdomain.MessageID
			err error
		}{id: id, err: sendErr}
	}()
	select {
	case second := <-secondDone:
		require.NoError(t, second.err)
		require.NotEqual(t, firstID, second.id)
	case <-time.After(3 * time.Second):
		t.Fatal("new text SendText deadlocked behind blocked Write")
	}
	select {
	case <-output.writeRelease:
	case <-time.After(3 * time.Second):
		t.Fatal("blocked Write was not released on turn retirement")
	}
	waitRaceFor(t, "new reply done", func() bool {
		return env.emitter.count(ui.EventReplyDone) == 2
	})
	waitRaceFor(t, "voice idle after write replacement", func() bool {
		return env.voice.GetVoiceStatus().State == domain.VoiceIdle
	})
	waitRaceFor(t, "only old and new phrases synthesized", func() bool {
		texts := env.tts.texts()
		return len(texts) == 2 && texts[0] == "One." && texts[1] == "Second answer."
	})
	events := env.emitter.snapshotEvents()
	firstDone := interfaceIndex(events, ui.EventReplyDone, func(data any) bool {
		payload, ok := data.(ui.ReplyDonePayload)
		return ok && payload.MessageID == string(firstID)
	})
	secondStarted := interfaceIndex(events, ui.EventReplyStarted, func(data any) bool {
		payload, ok := data.(ui.ReplyStartedPayload)
		return ok && payload.MessageID != string(firstID) && payload.MessageID != ""
	})
	require.GreaterOrEqual(t, firstDone, 0)
	require.GreaterOrEqual(t, secondStarted, 0)
	require.Less(t, firstDone, secondStarted)
}
