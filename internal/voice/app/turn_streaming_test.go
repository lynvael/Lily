package app

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func flattenPlaybackWrites(stream *fakePlaybackStream) []float32 {
	writes, _, _, _ := stream.snapshot()
	var out []float32
	for _, write := range writes {
		out = append(out, write...)
	}
	return out
}

func TestPlaybackStreamingWritesBeforeEOF(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setTTSVoice("stream-voice")
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	env.dialogue.addReply("Long answer.")

	var wroteBeforeEOF atomic.Bool
	stream := &fakeClipStream{}
	var state int
	stream.recvFn = func() (ports.AudioChunk, error) {
		state++
		switch state {
		case 1:
			return ports.AudioChunk{Samples: nil, SampleRate: 0}, nil
		case 2:
			return ports.AudioChunk{Samples: []float32{0.5, -0.5}, SampleRate: 24000}, nil
		case 3:
			streams, _ := env.output.snapshot()
			if len(streams) > 0 {
				wroteBeforeEOF.Store(len(flattenPlaybackWrites(streams[0])) > 0)
			}
			return ports.AudioChunk{Samples: []float32{0.25}, SampleRate: 24000}, nil
		default:
			return ports.AudioChunk{}, io.EOF
		}
	}
	env.ttsFactory.enableStreaming(func(context.Context, ports.SynthesizeRequest) (ports.AudioClipStream, error) {
		return stream, nil
	})

	env.start()
	env.enableMic()
	env.feedSegment(8)
	env.waitListeningClean(1)
	env.waitFor("stream closed", func() bool { return stream.closeCount() == 1 })
	require.True(t, wroteBeforeEOF.Load(), "first chunk must be written before the stream reaches EOF")

	reqs := env.ttsFactory.requestsSnapshot()
	require.Len(t, reqs, 1)
	require.Equal(t, "Long answer.", reqs[0].Text)
	require.Equal(t, "stream-voice", reqs[0].Voice)
	require.Empty(t, reqs[0].Language)
	require.Zero(t, reqs[0].Speed)

	streams, _ := env.output.snapshot()
	require.Len(t, streams, 1)
	writes, _, drains, closes := streams[0].snapshot()
	require.NotEmpty(t, writes)
	require.Equal(t, 1, drains)
	require.GreaterOrEqual(t, closes, 1)

	got := flattenPlaybackWrites(streams[0])
	want, err := audio.ToPlayback([]float32{0.5, -0.5, 0.25}, 24000, 48000, 2)
	require.NoError(t, err)
	require.Equal(t, want, got, "streamed chunks plus flushed tail match full conversion")
}

func TestPlaybackStreamingSampleRateAndStreamErrors(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(env *testEnv, stream **fakeClipStream)
		wantOpen  int
		wantClose bool
	}{
		{
			name: "invalid chunk sample rate",
			setup: func(_ *testEnv, stream **fakeClipStream) {
				s := &fakeClipStream{chunks: []ports.AudioChunk{
					{Samples: []float32{0.5}, SampleRate: 100},
				}}
				*stream = s
			},
			wantOpen:  0,
			wantClose: true,
		},
		{
			name: "sample rate changes between chunks",
			setup: func(_ *testEnv, stream **fakeClipStream) {
				s := &fakeClipStream{chunks: []ports.AudioChunk{
					{Samples: []float32{0.5}, SampleRate: 24000},
					{Samples: []float32{0.25}, SampleRate: 48000},
				}}
				*stream = s
			},
			wantOpen:  1,
			wantClose: true,
		},
		{
			name: "recv error",
			setup: func(_ *testEnv, stream **fakeClipStream) {
				s := &fakeClipStream{chunks: []ports.AudioChunk{
					{Samples: []float32{0.5}, SampleRate: 24000},
				}}
				s.recvFn = func() (ports.AudioChunk, error) {
					return ports.AudioChunk{}, ports.ErrProviderUnavailable
				}
				*stream = s
			},
			wantOpen:  1,
			wantClose: true,
		},
		{
			name: "empty stream",
			setup: func(_ *testEnv, stream **fakeClipStream) {
				*stream = &fakeClipStream{}
			},
			wantOpen:  0,
			wantClose: true,
		},
		{
			name: "only empty chunks",
			setup: func(_ *testEnv, stream **fakeClipStream) {
				*stream = &fakeClipStream{chunks: []ports.AudioChunk{
					{Samples: nil, SampleRate: 24000},
					{Samples: []float32{}, SampleRate: 0},
				}}
			},
			wantOpen:  0,
			wantClose: true,
		},
		{
			name: "stream creation error",
			setup: func(env *testEnv, stream **fakeClipStream) {
				env.ttsFactory.enableStreaming(func(context.Context, ports.SynthesizeRequest) (ports.AudioClipStream, error) {
					return nil, ports.ErrProviderUnavailable
				})
			},
			wantOpen:  0,
			wantClose: false,
		},
		{
			name: "nil stream without error",
			setup: func(env *testEnv, stream **fakeClipStream) {
				env.ttsFactory.enableStreaming(func(context.Context, ports.SynthesizeRequest) (ports.AudioClipStream, error) {
					return nil, nil
				})
			},
			wantOpen:  0,
			wantClose: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
			env.dialogue.addReply("Hi.")

			var created *fakeClipStream
			tc.setup(env, &created)
			if created != nil {
				stream := created
				env.ttsFactory.enableStreaming(func(context.Context, ports.SynthesizeRequest) (ports.AudioClipStream, error) {
					return stream, nil
				})
			}

			env.start()
			env.enableMic()
			env.feedSegment(8)
			env.waitStateError(domain.VoiceListening, "speech synthesis failed")
			if tc.wantClose {
				env.waitFor("stream closed", func() bool { return created.closeCount() >= 1 })
			}
			env.waitFor("playback state settled", func() bool {
				streams, _ := env.output.snapshot()
				for _, stream := range streams {
					_, _, _, closes := stream.snapshot()
					if closes == 0 {
						return false
					}
				}
				return true
			})
			require.Equal(t, tc.wantOpen, env.output.openCount())
		})
	}
}

func TestPlaybackStreamingBargeInCancelsStream(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterConfig, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterYield}, nil
	})

	var (
		mu      sync.Mutex
		streams []*fakeClipStream
	)
	var calls atomic.Int32
	env.ttsFactory.enableStreaming(func(ctx context.Context, _ ports.SynthesizeRequest) (ports.AudioClipStream, error) {
		call := calls.Add(1)
		stream := &fakeClipStream{}
		if call == 1 {
			var state int
			stream.recvFn = func() (ports.AudioChunk, error) {
				state++
				if state == 1 {
					return ports.AudioChunk{Samples: []float32{0.5}, SampleRate: 24000}, nil
				}
				<-ctx.Done()
				return ports.AudioChunk{}, ctx.Err()
			}
		} else {
			stream.chunks = []ports.AudioChunk{{Samples: []float32{0.25}, SampleRate: 24000}}
		}
		mu.Lock()
		streams = append(streams, stream)
		mu.Unlock()
		return stream, nil
	})

	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("After.")

	env.start(WithArbiter(env.arbiter), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first streaming playback opened", func() bool { return env.output.openCount() == 1 })
	env.waitFor("first streaming request", func() bool { return len(env.ttsFactory.requestsSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	require.Equal(t, domain.InterruptionYield, interruptions[0].Decision)
	env.waitListeningClean(2)
	env.waitFor("second streaming request", func() bool { return len(env.ttsFactory.requestsSnapshot()) == 2 })

	var first, second *fakeClipStream
	env.waitFor("two clip streams created", func() bool {
		mu.Lock()
		defer mu.Unlock()
		if len(streams) < 2 {
			return false
		}
		first, second = streams[0], streams[1]
		return true
	})
	env.waitFor("first clip stream closed", func() bool { return first.closeCount() >= 1 })

	require.NoError(t, env.svc.DisableMic(context.Background()))
	env.waitFor("second reply finished", func() bool {
		messages := env.messages(env.convID)
		return hasCompletedAssistantText(messages, "After.")
	})
	env.waitFor("second clip stream closed", func() bool { return second.closeCount() >= 1 })
	require.GreaterOrEqual(t, first.closeCount(), 1)
	require.GreaterOrEqual(t, second.closeCount(), 1)

	reqs := env.ttsFactory.requestsSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, "Long answer.", reqs[0].Text)
	require.Equal(t, "After.", reqs[1].Text)
	for _, ev := range env.statesAfter(mark) {
		require.Empty(t, ev.Error, "canceled stream must not surface a playback error")
	}
	require.LessOrEqual(t, env.output.maxOpen(), 1)
}

func TestPlaybackStreamingMultiplePhrases(t *testing.T) {
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	env.dialogue.addReply("First. Second.")

	var (
		mu      sync.Mutex
		streams []*fakeClipStream
	)
	env.ttsFactory.enableStreaming(func(_ context.Context, _ ports.SynthesizeRequest) (ports.AudioClipStream, error) {
		mu.Lock()
		stream := &fakeClipStream{}
		if len(streams) == 0 {
			stream.chunks = []ports.AudioChunk{{Samples: []float32{0.5}, SampleRate: 24000}}
		} else {
			stream.chunks = []ports.AudioChunk{{Samples: []float32{-0.5}, SampleRate: 24000}}
		}
		streams = append(streams, stream)
		mu.Unlock()
		return stream, nil
	})

	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	env.waitListeningClean(1)
	env.waitFor("two stream requests", func() bool { return len(env.ttsFactory.requestsSnapshot()) == 2 })

	reqs := env.ttsFactory.requestsSnapshot()
	require.Equal(t, "First.", reqs[0].Text)
	require.Equal(t, "Second.", reqs[1].Text)

	mu.Lock()
	require.Len(t, streams, 2)
	require.Equal(t, 1, streams[0].closeCount())
	require.Equal(t, 1, streams[1].closeCount())
	mu.Unlock()

	streamsOut, _ := env.output.snapshot()
	require.Len(t, streamsOut, 1)
	require.Equal(t, 1, env.output.openCount(), "playback stream is reused across phrases")
	_, _, drains, _ := streamsOut[0].snapshot()
	require.Equal(t, 1, drains)

	firstConverted, err := audio.ToPlayback([]float32{0.5}, 24000, 48000, 2)
	require.NoError(t, err)
	secondConverted, err := audio.ToPlayback([]float32{-0.5}, 24000, 48000, 2)
	require.NoError(t, err)
	want := append(append([]float32{}, firstConverted...), secondConverted...)
	require.Equal(t, want, flattenPlaybackWrites(streamsOut[0]))
}
