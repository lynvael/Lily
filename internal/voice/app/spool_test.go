package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

const testPlaybackClipRate = 48000

func testPlaybackClip() []float32 {
	samples := make([]float32, 64)
	for i := range samples {
		samples[i] = float32(i%7-3) / 8
	}
	return samples
}

func TestPlaybackUsesNegotiatedInfo(t *testing.T) {
	clip := testPlaybackClip()
	tests := []struct {
		name     string
		info     ports.PlaybackInfo
		wantInfo ports.PlaybackInfo
	}{
		{
			name:     "narrowed rate mono",
			info:     ports.PlaybackInfo{SampleRate: 44100, Channels: 1},
			wantInfo: ports.PlaybackInfo{SampleRate: 44100, Channels: 1},
		},
		{
			name:     "default format",
			info:     ports.PlaybackInfo{SampleRate: 48000, Channels: 2},
			wantInfo: ports.PlaybackInfo{SampleRate: 48000, Channels: 2},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.output.setPlaybackInfo(tc.info.SampleRate, tc.info.Channels)
			env.ttsFactory.setSynthFn(func(context.Context, ports.SynthesizeRequest) (ports.AudioClip, error) {
				return ports.AudioClip{Samples: clip, SampleRate: testPlaybackClipRate, Channels: 1}, nil
			})
			env.dialogue.addReply("Hello.")
			env.start()
			env.enableMic()
			mark := env.stateMark()
			env.feedSegment(8)
			env.waitLastStateAfter(mark, domain.VoiceListening, "")

			_, reqs := env.output.snapshot()
			require.Equal(t, []ports.PlaybackRequest{{SampleRate: 48000, Channels: 2}}, reqs)

			stream := env.output.lastStream()
			require.NotNil(t, stream)
			require.Equal(t, tc.wantInfo, stream.Info())
			samples, _, _, _ := stream.snapshot()
			require.Len(t, samples, 1)
			want, err := audio.ToPlayback(clip, testPlaybackClipRate, tc.wantInfo.SampleRate, tc.wantInfo.Channels)
			require.NoError(t, err)
			require.Equal(t, want, samples[0])
			require.NotEmpty(t, samples[0])

			defaultFormat, err := audio.ToPlayback(clip, testPlaybackClipRate, 48000, 2)
			require.NoError(t, err)
			if tc.wantInfo != (ports.PlaybackInfo{SampleRate: 48000, Channels: 2}) {
				require.NotEqual(t, len(defaultFormat), len(samples[0]))
			}
		})
	}
}

func TestPlaybackRejectsInvalidNegotiatedInfo(t *testing.T) {
	tests := []struct {
		name string
		info ports.PlaybackInfo
	}{
		{name: "rate too low", info: ports.PlaybackInfo{SampleRate: 100, Channels: 2}},
		{name: "rate too high", info: ports.PlaybackInfo{SampleRate: 400000, Channels: 2}},
		{name: "zero channels", info: ports.PlaybackInfo{SampleRate: 48000, Channels: 0}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.output.setPlaybackInfo(tc.info.SampleRate, tc.info.Channels)
			env.dialogue.addReply("Hello.")
			env.start()
			env.enableMic()
			mark := env.stateMark()
			env.feedSegment(8)
			ev := env.waitLastStateError(domain.VoiceListening)
			require.Equal(t, "speech synthesis failed", ev.Error)

			stream := env.output.lastStream()
			require.NotNil(t, stream)
			samples, _, _, closes := stream.snapshot()
			require.Empty(t, samples)
			require.GreaterOrEqual(t, closes, 1)
			states := env.stateNamesAfter(mark)
			require.True(t, containsState(states, domain.VoiceSpeaking), states)
		})
	}
}

func TestVoiceEventCodecRoundTrip(t *testing.T) {
	tests := []struct {
		name     string
		event    any
		wantKind string
	}{
		{
			name: "voice state",
			event: VoiceStateEvent{
				State:          domain.VoiceListening,
				SessionID:      "session_1",
				ConversationID: "conv_1",
				MicEnabled:     true,
				Error:          "oops",
			},
			wantKind: eventKindVoiceState,
		},
		{
			name:     "voice transcript",
			event:    VoiceTranscriptEvent{ConversationID: "conv_1", Text: "hi"},
			wantKind: eventKindVoiceTranscript,
		},
		{
			name: "conversation created",
			event: VoiceConversationCreatedEvent{
				ConversationID:       "conv_2",
				Title:                "Topic",
				MessageID:            "msg_1",
				UserMessageIDs:       []string{"msg_u1", "msg_u2"},
				OriginConversationID: "conv_1",
				OriginDeleted:        true,
			},
			wantKind: eventKindConversationCreated,
		},
		{
			name: "voice interruption",
			event: VoiceInterruptionEvent{
				SessionID:      "session_1",
				ConversationID: "conv_1",
				Decision:       domain.InterruptionRetort,
				Transcript:     "wait",
			},
			wantKind: eventKindVoiceInterruption,
		},
		{
			name:     "reply delta",
			event:    VoiceReplyDeltaEvent{ConversationID: "conv_1", MessageID: "msg_1", Delta: "Hel"},
			wantKind: eventKindReplyDelta,
		},
		{
			name:     "reply done",
			event:    VoiceReplyDoneEvent{ConversationID: "conv_1", MessageID: "msg_1", Text: "Hello"},
			wantKind: eventKindReplyDone,
		},
		{
			name:     "reply failed",
			event:    VoiceReplyFailedEvent{ConversationID: "conv_1", MessageID: "msg_1", Error: "boom"},
			wantKind: eventKindReplyFailed,
		},
		{
			name:     "reply cancelled",
			event:    VoiceReplyCancelledEvent{ConversationID: "conv_1", MessageID: "msg_1"},
			wantKind: eventKindReplyCancelled,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := encodeVoiceEvent(tc.event)
			require.NoError(t, err)

			var envelope struct {
				Version int             `json:"v"`
				Kind    string          `json:"kind"`
				Data    json.RawMessage `json:"data"`
			}
			require.NoError(t, json.Unmarshal(payload, &envelope))
			require.Equal(t, 1, envelope.Version)
			require.Equal(t, tc.wantKind, envelope.Kind)
			require.NotEmpty(t, envelope.Data)

			decoded, err := decodeVoiceEvent(payload)
			require.NoError(t, err)
			require.Equal(t, tc.event, decoded)
		})
	}
}

func TestVoiceEventCodecErrors(t *testing.T) {
	_, err := encodeVoiceEvent(struct{}{})
	require.ErrorContains(t, err, "unsupported type")

	tests := []struct {
		name    string
		payload string
		wantErr string
	}{
		{name: "not json", payload: "not json", wantErr: "decode event"},
		{name: "missing version", payload: `{"kind":"voice.state","data":{}}`, wantErr: "unsupported version"},
		{name: "unsupported version", payload: `{"v":2,"kind":"voice.state","data":{}}`, wantErr: "unsupported version"},
		{name: "unknown kind", payload: `{"v":1,"kind":"unknown","data":{}}`, wantErr: "unknown kind"},
		{name: "missing data", payload: `{"v":1,"kind":"voice.state"}`, wantErr: "missing data"},
		{name: "null data", payload: `{"v":1,"kind":"voice.state","data":null}`, wantErr: "missing data"},
		{name: "wrong data type", payload: `{"v":1,"kind":"voice.state","data":"oops"}`, wantErr: "decode voice.state event"},
		{name: "wrong field type", payload: `{"v":1,"kind":"reply.done","data":{"text":1}}`, wantErr: "decode reply.done event"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeVoiceEvent([]byte(tc.payload))
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestIsPriorityEvent(t *testing.T) {
	tests := []struct {
		name  string
		event any
		want  bool
	}{
		{name: "voice state", event: VoiceStateEvent{}, want: true},
		{name: "reply done", event: VoiceReplyDoneEvent{}, want: true},
		{name: "reply failed", event: VoiceReplyFailedEvent{}, want: true},
		{name: "reply cancelled", event: VoiceReplyCancelledEvent{}, want: true},
		{name: "voice transcript", event: VoiceTranscriptEvent{}, want: false},
		{name: "conversation created", event: VoiceConversationCreatedEvent{}, want: true},
		{name: "voice interruption", event: VoiceInterruptionEvent{}, want: false},
		{name: "reply delta", event: VoiceReplyDeltaEvent{}, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, isPriorityEvent(tc.event))
		})
	}
}

func TestEventQueueMemorySpillAndOverflow(t *testing.T) {
	spool := &fakeEventSpool{}
	sink := &recordingSink{}
	svc := newQueueService(t, sink, spool)

	for i := range maxEventQueue {
		svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(i)})
	}
	svc.events.mu.Lock()
	require.Len(t, svc.events.queue, maxEventQueue)
	require.Zero(t, svc.events.spillCount)
	svc.events.mu.Unlock()
	require.Zero(t, spool.count())

	for i := maxEventQueue; i < maxEventQueueTotal; i++ {
		svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(i)})
	}
	require.Equal(t, maxEventSpill, spool.count())
	svc.events.mu.Lock()
	require.Len(t, svc.events.queue, maxEventQueue)
	require.Equal(t, maxEventSpill, svc.events.spillCount)
	svc.events.mu.Unlock()

	svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: "dropped"})
	require.Equal(t, uint64(1), svc.events.dropped.Load())
	require.Equal(t, maxEventSpill, spool.count())

	svc.events.drain()
	deltas := sink.replyDeltasSnapshot()
	require.Len(t, deltas, maxEventQueueTotal)
	for i, ev := range deltas {
		require.Equal(t, deltaAt(i), ev.Delta, "event %d", i)
	}
	require.Zero(t, spool.count())
	svc.events.mu.Lock()
	require.Empty(t, svc.events.queue)
	require.Zero(t, svc.events.spillCount)
	svc.events.mu.Unlock()
}

func TestEventQueuePriorityEviction(t *testing.T) {
	t.Run("evicts oldest non-priority in memory", func(t *testing.T) {
		spool := &fakeEventSpool{}
		sink := &sequenceSink{}
		svc := newQueueService(t, sink, spool)
		for i := range maxEventQueueTotal {
			svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(i)})
		}
		svc.enqueueEvent(VoiceReplyDoneEvent{MessageID: "msg_done", Text: "done"})

		require.Equal(t, uint64(1), svc.events.dropped.Load())
		require.Equal(t, maxEventSpill, spool.count())
		svc.events.drain()

		events := sink.snapshot()
		require.Len(t, events, maxEventQueueTotal)
		require.Equal(t, "delta:"+deltaAt(1), events[0])
		require.Equal(t, "delta:"+deltaAt(maxEventQueueTotal-1), events[len(events)-2])
		require.Equal(t, "done:msg_done", events[len(events)-1])
	})

	t.Run("evicts oldest non-priority in spill when memory is priority", func(t *testing.T) {
		spool := &fakeEventSpool{}
		sink := &sequenceSink{}
		svc := newQueueService(t, sink, spool)
		for i := range maxEventQueue {
			svc.enqueueEvent(VoiceStateEvent{SessionID: fmt.Sprintf("s%d", i)})
		}
		for i := range maxEventSpill {
			svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(i)})
		}

		svc.enqueueEvent(VoiceReplyFailedEvent{MessageID: "msg_failed", Error: "x"})
		require.Equal(t, 1, spool.evictCount())
		require.Equal(t, uint64(1), svc.events.dropped.Load())
		require.Equal(t, maxEventSpill, spool.count())
		svc.events.drain()

		events := sink.snapshot()
		require.Len(t, events, maxEventQueueTotal)
		require.Equal(t, "state:s255", events[maxEventQueue-1])
		require.Equal(t, "delta:"+deltaAt(1), events[maxEventQueue])
		require.Equal(t, "delta:"+deltaAt(maxEventSpill-1), events[len(events)-2])
		require.Equal(t, "failed:msg_failed", events[len(events)-1])
	})

	t.Run("protects move notification in queue", func(t *testing.T) {
		spool := &fakeEventSpool{}
		sink := &sequenceSink{}
		svc := newQueueService(t, sink, spool)
		for i := range maxEventQueueTotal {
			svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(i)})
		}
		svc.enqueueEvent(VoiceConversationCreatedEvent{ConversationID: "conv_move", Title: "Topic"})

		require.Equal(t, uint64(1), svc.events.dropped.Load())
		require.Equal(t, maxEventSpill, spool.count())
		svc.events.drain()

		events := sink.snapshot()
		require.Len(t, events, maxEventQueueTotal)
		require.Equal(t, "delta:"+deltaAt(1), events[0])
		require.Equal(t, "created:conv_move", events[len(events)-1])
	})

	t.Run("all priority drops oldest", func(t *testing.T) {
		spool := &fakeEventSpool{}
		sink := &sequenceSink{}
		svc := newQueueService(t, sink, spool)
		for i := range maxEventQueueTotal {
			svc.enqueueEvent(VoiceStateEvent{SessionID: fmt.Sprintf("s%d", i)})
		}
		svc.enqueueEvent(VoiceReplyDoneEvent{MessageID: "msg_new", Text: "new"})

		require.Equal(t, uint64(1), svc.events.dropped.Load())
		require.Equal(t, maxEventSpill, spool.count())
		svc.events.drain()

		events := sink.snapshot()
		require.Len(t, events, maxEventQueueTotal)
		require.Equal(t, "state:s1", events[0])
		require.Equal(t, fmt.Sprintf("state:s%d", maxEventQueueTotal-1), events[len(events)-2])
		require.Equal(t, "done:msg_new", events[len(events)-1])
	})
}

func TestEventQueueSpoolErrors(t *testing.T) {
	t.Run("push error drops new event", func(t *testing.T) {
		spool := &fakeEventSpool{}
		sink := &recordingSink{}
		svc := newQueueService(t, sink, spool)
		for i := range maxEventQueue {
			svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(i)})
		}
		spool.setPushErr(errors.New("spool down"))

		svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: "lost"})
		require.Equal(t, uint64(1), svc.events.dropped.Load())
		require.Zero(t, spool.count())
		svc.events.mu.Lock()
		require.Len(t, svc.events.queue, maxEventQueue)
		require.Zero(t, svc.events.spillCount)
		svc.events.mu.Unlock()

		spool.setPushErr(nil)
		svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: "kept"})
		require.Equal(t, 1, spool.count())
		svc.events.drain()
		require.Len(t, sink.replyDeltasSnapshot(), maxEventQueue+1)
	})

	t.Run("evict error drops new priority event", func(t *testing.T) {
		spool := &fakeEventSpool{}
		svc := newQueueService(t, &sequenceSink{}, spool)
		for i := range maxEventQueueTotal {
			svc.enqueueEvent(VoiceStateEvent{SessionID: fmt.Sprintf("s%d", i)})
		}
		spool.setEvictErr(errors.New("evict down"))

		svc.enqueueEvent(VoiceStateEvent{SessionID: "lost"})
		require.Equal(t, uint64(1), svc.events.dropped.Load())
		require.Equal(t, maxEventSpill, spool.count())
		svc.events.mu.Lock()
		require.Len(t, svc.events.queue, maxEventQueue)
		require.Equal(t, maxEventSpill, svc.events.spillCount)
		svc.events.mu.Unlock()
	})

	t.Run("pop error ends drain until next pass", func(t *testing.T) {
		spool := &fakeEventSpool{}
		sink := &recordingSink{}
		svc := newQueueService(t, sink, spool)
		for i := range maxEventQueue + 5 {
			svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(i)})
		}
		require.Equal(t, 5, spool.count())
		spool.setPopErr(errors.New("pop down"))

		done := make(chan struct{})
		go func() {
			defer close(done)
			svc.events.drain()
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("svc.events.drain() did not return on spool pop error")
		}
		require.Len(t, sink.replyDeltasSnapshot(), maxEventQueue)
		require.Equal(t, 5, spool.count())

		spool.setPopErr(nil)
		svc.events.drain()
		deltas := sink.replyDeltasSnapshot()
		require.Len(t, deltas, maxEventQueue+5)
		for i, ev := range deltas {
			require.Equal(t, deltaAt(i), ev.Delta, "event %d", i)
		}
		require.Zero(t, spool.count())
	})
}

func TestEventQueueNilSpoolFallback(t *testing.T) {
	sink := &recordingSink{}
	svc := newQueueService(t, sink, nil)
	for i := range maxEventQueue + 50 {
		svc.enqueueEvent(VoiceStateEvent{Error: fmt.Sprintf("s%d", i)})
	}
	svc.events.mu.Lock()
	require.Len(t, svc.events.queue, maxEventQueue)
	svc.events.mu.Unlock()
	require.Equal(t, uint64(50), svc.events.dropped.Load())

	svc.events.drain()
	states := sink.statesSnapshot()
	require.Len(t, states, maxEventQueue)
	require.Equal(t, "s50", states[0].Error)
	require.Equal(t, fmt.Sprintf("s%d", maxEventQueue+49), states[len(states)-1].Error)
}

func TestEventQueueNilSpoolPriorityEviction(t *testing.T) {
	t.Run("evicts oldest non-priority for move notification", func(t *testing.T) {
		sink := &sequenceSink{}
		svc := newQueueService(t, sink, nil)
		for i := range maxEventQueue {
			svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(i)})
		}
		svc.enqueueEvent(VoiceConversationCreatedEvent{ConversationID: "conv_move", Title: "Topic"})

		require.Equal(t, uint64(1), svc.events.dropped.Load())
		svc.events.drain()
		events := sink.snapshot()
		require.Len(t, events, maxEventQueue)
		require.Equal(t, "delta:"+deltaAt(1), events[0])
		require.Equal(t, "created:conv_move", events[len(events)-1])
	})

	t.Run("move notification survives later deltas", func(t *testing.T) {
		sink := &sequenceSink{}
		svc := newQueueService(t, sink, nil)
		for i := range maxEventQueue {
			svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(i)})
		}
		svc.enqueueEvent(VoiceConversationCreatedEvent{ConversationID: "conv_move", Title: "Topic"})
		for i := range maxEventQueue {
			svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: fmt.Sprintf("after%d", i)})
		}

		require.Equal(t, uint64(maxEventQueue+1), svc.events.dropped.Load())
		svc.events.drain()
		events := sink.snapshot()
		require.Len(t, events, maxEventQueue)
		require.Contains(t, events, "created:conv_move")
	})

	t.Run("non-priority dropped when queue is all priority", func(t *testing.T) {
		sink := &sequenceSink{}
		svc := newQueueService(t, sink, nil)
		for i := range maxEventQueue {
			svc.enqueueEvent(VoiceStateEvent{SessionID: fmt.Sprintf("s%d", i)})
		}
		svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: "dropped"})

		require.Equal(t, uint64(1), svc.events.dropped.Load())
		svc.events.drain()
		events := sink.snapshot()
		require.Len(t, events, maxEventQueue)
		require.Equal(t, "state:s0", events[0])
		require.Equal(t, fmt.Sprintf("state:s%d", maxEventQueue-1), events[len(events)-1])
	})
}

func TestEventQueueConcurrentEnqueueDrain(t *testing.T) {
	spool := &fakeEventSpool{}
	sink := &countingSink{}
	svc := newQueueService(t, sink, spool)

	const (
		producers   = 4
		perProducer = 250
	)
	stop := make(chan struct{})
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		for {
			select {
			case <-stop:
				return
			default:
			}
			svc.events.drain()
			runtime.Gosched()
		}
	}()

	var wg sync.WaitGroup
	for p := range producers {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for i := range perProducer {
				n := p*perProducer + i
				if n%10 == 0 {
					svc.enqueueEvent(VoiceStateEvent{Error: fmt.Sprintf("s%d", n)})
				} else {
					svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(n)})
				}
			}
		}(p)
	}
	wg.Wait()
	close(stop)
	<-drainDone
	svc.events.drain()

	total := uint64(producers * perProducer)
	require.Equal(t, total, uint64(sink.count())+svc.events.dropped.Load())
}

func TestRunEventsFinalDrainIncludesSpill(t *testing.T) {
	spool := &fakeEventSpool{}
	sink := newGatedSink()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := &Service{
		logger: logger,
		events: newEventBuffer(spool, logger, sink),
	}
	svc.wg.Add(1)
	go svc.runEvents()

	const total = 262
	svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(0)})
	select {
	case <-sink.started:
	case <-time.After(2 * time.Second):
		t.Fatal("runEvents did not start delivering")
	}
	for i := 1; i < total; i++ {
		svc.enqueueEvent(VoiceReplyDeltaEvent{Delta: deltaAt(i)})
	}
	svc.events.mu.Lock()
	require.Len(t, svc.events.queue, maxEventQueue)
	require.Equal(t, total-1-maxEventQueue, svc.events.spillCount)
	svc.events.mu.Unlock()

	svc.events.shutdown()
	close(sink.release)

	done := make(chan struct{})
	go func() {
		svc.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runEvents did not finish after events.shutdown()")
	}
	events := sink.snapshot()
	require.Len(t, events, total)
	for i, ev := range events {
		require.Equal(t, deltaAt(i), ev, "event %d", i)
	}
}

func deltaAt(i int) string {
	return fmt.Sprintf("e%d", i)
}

func newQueueService(_ *testing.T, sink EventSink, spool ports.EventSpool) *Service {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &Service{
		logger: logger,
		events: newEventBuffer(spool, logger, sink),
	}
}

type fakeEventSpool struct {
	mu         sync.Mutex
	records    []ports.EventRecord
	pushErr    error
	popErr     error
	evictErr   error
	lenErr     error
	clearErr   error
	evicts     int
	pushCalls  int
	popCalls   int
	evictCalls int
	clearCalls int
}

var _ ports.EventSpool = (*fakeEventSpool)(nil)

func (f *fakeEventSpool) Push(ctx context.Context, record ports.EventRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushCalls++
	if f.pushErr != nil {
		return f.pushErr
	}
	payload := make([]byte, len(record.Payload))
	copy(payload, record.Payload)
	f.records = append(f.records, ports.EventRecord{Priority: record.Priority, Payload: payload})
	return nil
}

func (f *fakeEventSpool) Pop(ctx context.Context) (ports.EventRecord, bool, error) {
	if err := ctx.Err(); err != nil {
		return ports.EventRecord{}, false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.popCalls++
	if f.popErr != nil {
		return ports.EventRecord{}, false, f.popErr
	}
	if len(f.records) == 0 {
		return ports.EventRecord{}, false, nil
	}
	record := f.records[0]
	f.records[0] = ports.EventRecord{}
	f.records = f.records[1:]
	return record, true, nil
}

func (f *fakeEventSpool) Len(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lenErr != nil {
		return 0, f.lenErr
	}
	return len(f.records), nil
}

func (f *fakeEventSpool) EvictOldestNonPriority(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.evictCalls++
	if f.evictErr != nil {
		return false, f.evictErr
	}
	for i, record := range f.records {
		if record.Priority {
			continue
		}
		copy(f.records[i:], f.records[i+1:])
		f.records[len(f.records)-1] = ports.EventRecord{}
		f.records = f.records[:len(f.records)-1]
		f.evicts++
		return true, nil
	}
	return false, nil
}

func (f *fakeEventSpool) Clear(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clearCalls++
	if f.clearErr != nil {
		return f.clearErr
	}
	f.records = nil
	return nil
}

func (f *fakeEventSpool) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.records)
}

func (f *fakeEventSpool) evictCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.evicts
}

func (f *fakeEventSpool) setPushErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushErr = err
}

func (f *fakeEventSpool) setPopErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.popErr = err
}

func (f *fakeEventSpool) setEvictErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.evictErr = err
}

type sequenceSink struct {
	mu     sync.Mutex
	events []string
}

func (s *sequenceSink) add(event string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
}

func (s *sequenceSink) VoiceState(ev VoiceStateEvent) {
	s.add("state:" + ev.SessionID)
}

func (s *sequenceSink) VoiceTranscript(ev VoiceTranscriptEvent) {
	s.add("transcript:" + ev.Text)
}

func (s *sequenceSink) VoiceConversationCreated(ev VoiceConversationCreatedEvent) {
	s.add("created:" + ev.ConversationID)
}

func (s *sequenceSink) VoiceInterruption(ev VoiceInterruptionEvent) {
	s.add("interruption:" + ev.Transcript)
}

func (s *sequenceSink) VoiceReplyDelta(ev VoiceReplyDeltaEvent) {
	s.add("delta:" + ev.Delta)
}

func (s *sequenceSink) VoiceReplyDone(ev VoiceReplyDoneEvent) {
	s.add("done:" + ev.MessageID)
}

func (s *sequenceSink) VoiceReplyFailed(ev VoiceReplyFailedEvent) {
	s.add("failed:" + ev.MessageID)
}

func (s *sequenceSink) VoiceReplyCancelled(ev VoiceReplyCancelledEvent) {
	s.add("cancelled:" + ev.MessageID)
}

func (s *sequenceSink) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.events))
	copy(out, s.events)
	return out
}

type countingSink struct {
	n atomic.Int64
}

func (s *countingSink) VoiceState(VoiceStateEvent)                             { s.n.Add(1) }
func (s *countingSink) VoiceTranscript(VoiceTranscriptEvent)                   { s.n.Add(1) }
func (s *countingSink) VoiceConversationCreated(VoiceConversationCreatedEvent) { s.n.Add(1) }
func (s *countingSink) VoiceInterruption(VoiceInterruptionEvent)               { s.n.Add(1) }
func (s *countingSink) VoiceReplyDelta(VoiceReplyDeltaEvent)                   { s.n.Add(1) }
func (s *countingSink) VoiceReplyDone(VoiceReplyDoneEvent)                     { s.n.Add(1) }
func (s *countingSink) VoiceReplyFailed(VoiceReplyFailedEvent)                 { s.n.Add(1) }
func (s *countingSink) VoiceReplyCancelled(VoiceReplyCancelledEvent)           { s.n.Add(1) }

func (s *countingSink) count() int64 { return s.n.Load() }

type gatedSink struct {
	mu      sync.Mutex
	started chan struct{}
	release chan struct{}
	once    sync.Once
	events  []string
}

func newGatedSink() *gatedSink {
	return &gatedSink{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (s *gatedSink) gate() {
	s.once.Do(func() {
		close(s.started)
		<-s.release
	})
}

func (s *gatedSink) add(event string) {
	s.gate()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
}

func (s *gatedSink) VoiceState(VoiceStateEvent)                             { s.add("") }
func (s *gatedSink) VoiceTranscript(VoiceTranscriptEvent)                   { s.add("") }
func (s *gatedSink) VoiceConversationCreated(VoiceConversationCreatedEvent) { s.add("") }
func (s *gatedSink) VoiceInterruption(VoiceInterruptionEvent)               { s.add("") }
func (s *gatedSink) VoiceReplyDelta(ev VoiceReplyDeltaEvent)                { s.add(ev.Delta) }
func (s *gatedSink) VoiceReplyDone(VoiceReplyDoneEvent)                     { s.add("") }
func (s *gatedSink) VoiceReplyFailed(VoiceReplyFailedEvent)                 { s.add("") }
func (s *gatedSink) VoiceReplyCancelled(VoiceReplyCancelledEvent)           { s.add("") }

func (s *gatedSink) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.events))
	copy(out, s.events)
	return out
}
