//go:build cgo

package malgo

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ma "github.com/gen2brain/malgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestResolveCaptureRequest(t *testing.T) {
	tests := []struct {
		name         string
		req          ports.CaptureRequest
		wantRate     int
		wantChannels int
		wantErr      error
	}{
		{name: "zero defaults", req: ports.CaptureRequest{}, wantRate: 16000, wantChannels: 1},
		{name: "native rate stereo", req: ports.CaptureRequest{SampleRate: 48000, Channels: 2}, wantRate: 48000, wantChannels: 2},
		{name: "zero channels defaults to mono", req: ports.CaptureRequest{SampleRate: 44100}, wantRate: 44100, wantChannels: 1},
		{name: "negative rate", req: ports.CaptureRequest{SampleRate: -1, Channels: 1}, wantErr: ports.ErrInvalidRequest},
		{name: "negative channels", req: ports.CaptureRequest{SampleRate: 16000, Channels: -2}, wantErr: ports.ErrInvalidRequest},
		{name: "rate too low", req: ports.CaptureRequest{SampleRate: 7999, Channels: 1}, wantErr: ports.ErrInvalidRequest},
		{name: "rate too high", req: ports.CaptureRequest{SampleRate: 384001, Channels: 1}, wantErr: ports.ErrInvalidRequest},
		{name: "too many channels", req: ports.CaptureRequest{SampleRate: 16000, Channels: 65}, wantErr: ports.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rate, channels, err := resolveCaptureRequest(tc.req)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantRate, rate)
			require.Equal(t, tc.wantChannels, channels)
		})
	}
}

func TestResolvePlaybackRequest(t *testing.T) {
	tests := []struct {
		name    string
		req     ports.PlaybackRequest
		wantErr error
	}{
		{name: "zero rate", req: ports.PlaybackRequest{Channels: 1}, wantErr: ports.ErrInvalidRequest},
		{name: "zero channels", req: ports.PlaybackRequest{SampleRate: 48000}, wantErr: ports.ErrInvalidRequest},
		{name: "negative rate", req: ports.PlaybackRequest{SampleRate: -48000, Channels: 2}, wantErr: ports.ErrInvalidRequest},
		{name: "negative channels", req: ports.PlaybackRequest{SampleRate: 48000, Channels: -1}, wantErr: ports.ErrInvalidRequest},
		{name: "valid", req: ports.PlaybackRequest{SampleRate: 48000, Channels: 2}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := resolvePlaybackRequest(tc.req)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestNegotiatedPlaybackInfo(t *testing.T) {
	tests := []struct {
		name        string
		actualRate  int
		actualChans int
		reqRate     int
		reqChans    int
		want        ports.PlaybackInfo
		wantErr     error
	}{
		{name: "actual format", actualRate: 44100, actualChans: 1, reqRate: 48000, reqChans: 2, want: ports.PlaybackInfo{SampleRate: 44100, Channels: 1}},
		{name: "zero rate falls back", actualRate: 0, actualChans: 2, reqRate: 48000, reqChans: 2, want: ports.PlaybackInfo{SampleRate: 48000, Channels: 2}},
		{name: "zero channels fall back", actualRate: 48000, actualChans: 0, reqRate: 48000, reqChans: 1, want: ports.PlaybackInfo{SampleRate: 48000, Channels: 1}},
		{name: "negative rate falls back", actualRate: -1, actualChans: 1, reqRate: 44100, reqChans: 1, want: ports.PlaybackInfo{SampleRate: 44100, Channels: 1}},
		{name: "rate too low", actualRate: 100, actualChans: 1, reqRate: 48000, reqChans: 2, wantErr: ports.ErrInvalidRequest},
		{name: "rate too high", actualRate: 400000, actualChans: 1, reqRate: 48000, reqChans: 2, wantErr: ports.ErrInvalidRequest},
		{name: "channels too many", actualRate: 48000, actualChans: 65, reqRate: 48000, reqChans: 2, wantErr: ports.ErrInvalidRequest},
		{name: "fallback invalid rate", actualRate: 0, actualChans: 1, reqRate: 0, reqChans: 1, wantErr: ports.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			info, err := negotiatedPlaybackInfo(tc.actualRate, tc.actualChans, tc.reqRate, tc.reqChans)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, info)
		})
	}
}

func TestPlaybackStreamInfo(t *testing.T) {
	stream := newTestPlaybackStream()
	t.Cleanup(func() { _ = stream.Close() })
	require.Equal(t, ports.PlaybackInfo{SampleRate: 44100, Channels: 1}, stream.Info())
}

func TestDeviceConfigIsSharedF32(t *testing.T) {
	tests := []struct {
		name       string
		deviceType ma.DeviceType
	}{
		{name: "capture", deviceType: ma.Capture},
		{name: "playback", deviceType: ma.Playback},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := deviceConfig(tc.deviceType, 48000, 2, nil)
			require.Equal(t, uint32(48000), cfg.SampleRate)
			require.Equal(t, uint32(devicePeriodMilliseconds), cfg.PeriodSizeInMilliseconds)
			sub := cfg.Capture
			if tc.deviceType == ma.Playback {
				sub = cfg.Playback
			}
			require.Equal(t, ma.FormatF32, sub.Format)
			require.Equal(t, uint32(2), sub.Channels)
			require.Equal(t, ma.Shared, sub.ShareMode)
			require.NotEqual(t, ma.Exclusive, sub.ShareMode)
		})
	}
}

func TestOpenRejectsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	adapter := New()

	_, err := adapter.OpenCapture(ctx, ports.CaptureRequest{})
	require.ErrorIs(t, err, context.Canceled)

	_, err = adapter.OpenPlayback(ctx, ports.PlaybackRequest{SampleRate: 48000, Channels: 2})
	require.ErrorIs(t, err, context.Canceled)
}

func TestFrameQueueDropsOnOverflow(t *testing.T) {
	queue := newFrameQueue(2, 1)
	for i := range 4 {
		queue.push(ports.AudioFrame{Samples: []float32{float32(i)}})
	}
	require.Len(t, queue.frames, 2)
	require.Equal(t, uint64(2), queue.droppedCount())

	first := <-queue.frames
	second := <-queue.frames
	require.Equal(t, []float32{0}, first.Samples)
	require.Equal(t, []float32{1}, second.Samples)
}

func TestSampleQueueReadAppliesVolumeAndZeroPads(t *testing.T) {
	queue := newSampleQueue(8)
	require.NoError(t, queue.setVolume(0.5))
	require.NoError(t, queue.write(context.Background(), []float32{1, 2, 3}))

	dst := make([]float32, 5)
	require.Equal(t, 3, queue.read(dst))
	require.InDeltaSlice(t, []float32{0.5, 1, 1.5, 0, 0}, dst, 1e-6)
	require.Zero(t, queue.pending())

	// Volume changes affect buffered samples at read time.
	require.NoError(t, queue.write(context.Background(), []float32{2, 4}))
	require.NoError(t, queue.setVolume(1))
	out := make([]float32, 2)
	require.Equal(t, 2, queue.read(out))
	require.InDeltaSlice(t, []float32{2, 4}, out, 1e-6)
}

func TestSampleQueueWrapsAround(t *testing.T) {
	queue := newSampleQueue(4)
	require.NoError(t, queue.write(context.Background(), []float32{1, 2, 3}))
	out := make([]float32, 2)
	require.Equal(t, 2, queue.read(out))
	require.Equal(t, []float32{1, 2}, out)

	require.NoError(t, queue.write(context.Background(), []float32{4, 5, 6}))
	all := make([]float32, 8)
	require.Equal(t, 4, queue.read(all))
	require.Equal(t, []float32{3, 4, 5, 6, 0, 0, 0, 0}, all)
	require.Zero(t, queue.pending())

	require.NoError(t, queue.write(context.Background(), []float32{7, 8}))
	require.Equal(t, 2, queue.read(out))
	require.Equal(t, []float32{7, 8}, out)
}

func TestSampleQueueWriteBlocksAndResumes(t *testing.T) {
	queue := newSampleQueue(4)
	require.NoError(t, queue.write(context.Background(), []float32{1, 2, 3, 4}))

	done := make(chan error, 1)
	go func() {
		done <- queue.write(context.Background(), []float32{5, 6})
	}()

	select {
	case err := <-done:
		t.Fatalf("write returned while queue full: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	require.Equal(t, 4, queue.pending())

	out := make([]float32, 2)
	require.Equal(t, 2, queue.read(out))
	require.Equal(t, []float32{1, 2}, out)

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("write did not resume after space was freed")
	}
	require.Equal(t, 4, queue.pending())
}

func TestSampleQueueWriteHonoursContext(t *testing.T) {
	queue := newSampleQueue(2)
	require.NoError(t, queue.write(context.Background(), []float32{1, 2}))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := queue.write(ctx, []float32{3, 4, 5})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, 2, queue.pending())
}

func TestSampleQueueCloseUnblocksWriterAndDrain(t *testing.T) {
	tests := []struct {
		name string
		call func(*sampleQueue, context.Context) error
	}{
		{
			name: "write",
			call: func(q *sampleQueue, ctx context.Context) error {
				return q.write(ctx, []float32{3, 4, 5})
			},
		},
		{
			name: "waitEmpty",
			call: func(q *sampleQueue, ctx context.Context) error {
				return q.waitEmpty(ctx)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			queue := newSampleQueue(2)
			require.NoError(t, queue.write(context.Background(), []float32{1, 2}))

			done := make(chan error, 1)
			go func() { done <- tc.call(queue, context.Background()) }()
			time.Sleep(20 * time.Millisecond)

			queue.close()
			queue.close()

			select {
			case err := <-done:
				require.ErrorIs(t, err, ErrClosed)
			case <-time.After(time.Second):
				t.Fatal("wait did not unblock after close")
			}
			require.ErrorIs(t, queue.write(context.Background(), []float32{9}), ErrClosed)
		})
	}
}

func TestSampleQueueWaitEmptyAndContext(t *testing.T) {
	queue := newSampleQueue(4)
	require.NoError(t, queue.write(context.Background(), []float32{1, 2}))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, queue.waitEmpty(ctx), context.DeadlineExceeded)

	done := make(chan error, 1)
	go func() { done <- queue.waitEmpty(context.Background()) }()
	time.Sleep(10 * time.Millisecond)

	out := make([]float32, 4)
	require.Equal(t, 2, queue.read(out))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("waitEmpty did not return after queue drained")
	}
}

func TestSampleQueueSteadyStateNoAllocs(t *testing.T) {
	queue := newSampleQueue(8)
	ctx := context.Background()
	src := []float32{1, 2, 3, 4}
	dst := make([]float32, 4)
	// Warm up the queue and wake paths.
	for range 2 {
		require.NoError(t, queue.write(ctx, src))
		require.Equal(t, len(dst), queue.read(dst))
	}

	allocs := testing.AllocsPerRun(100, func() {
		if err := queue.write(ctx, src); err != nil {
			panic(err)
		}
		if n := queue.read(dst); n != len(dst) {
			panic(n)
		}
	})
	require.Zero(t, allocs)
}

func TestSampleQueueWaitEmptyBroadcastsToAllWaiters(t *testing.T) {
	queue := newSampleQueue(4)
	require.NoError(t, queue.write(context.Background(), []float32{1, 2}))
	const waiters = 3
	errs := make(chan error, waiters)
	for range waiters {
		go func() { errs <- queue.waitEmpty(context.Background()) }()
	}
	time.Sleep(20 * time.Millisecond)

	out := make([]float32, 2)
	require.Equal(t, 2, queue.read(out))
	for range waiters {
		select {
		case err := <-errs:
			require.NoError(t, err)
		case <-time.After(time.Second):
			t.Fatal("waitEmpty did not return")
		}
	}
}

func TestPlaybackStreamSetVolumeValidation(t *testing.T) {
	stream := newTestPlaybackStream()
	t.Cleanup(func() { _ = stream.Close() })

	tests := []struct {
		name    string
		volume  float64
		wantErr error
	}{
		{name: "zero", volume: 0},
		{name: "one", volume: 1},
		{name: "half", volume: 0.5},
		{name: "negative", volume: -0.1, wantErr: ports.ErrInvalidRequest},
		{name: "above one", volume: 1.1, wantErr: ports.ErrInvalidRequest},
		{name: "nan", volume: math.NaN(), wantErr: ports.ErrInvalidRequest},
		{name: "positive infinity", volume: math.Inf(1), wantErr: ports.ErrInvalidRequest},
		{name: "negative infinity", volume: math.Inf(-1), wantErr: ports.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := stream.SetVolume(tc.volume)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestPlaybackStreamWriteAndDrain(t *testing.T) {
	stream := newTestPlaybackStream()
	t.Cleanup(func() { _ = stream.Close() })

	require.NoError(t, stream.Write(context.Background(), []float32{1, 2, 3}))
	out := make([]float32, 2)
	require.Equal(t, 2, stream.queue.read(out))
	require.Equal(t, []float32{1, 2}, out)

	done := make(chan error, 1)
	go func() { done <- stream.Drain(context.Background()) }()
	time.Sleep(10 * time.Millisecond)
	require.Equal(t, 1, stream.queue.read(out))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("Drain did not return")
	}
}

func TestPlaybackStreamDrainContext(t *testing.T) {
	stream := newTestPlaybackStream()
	t.Cleanup(func() { _ = stream.Close() })
	require.NoError(t, stream.Write(context.Background(), []float32{1, 2}))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, stream.Drain(ctx), context.DeadlineExceeded)
}

func TestPlaybackStreamCloseIsIdempotent(t *testing.T) {
	stream := newTestPlaybackStream()
	require.NoError(t, stream.Close())
	require.NoError(t, stream.Close())

	require.ErrorIs(t, stream.Write(context.Background(), []float32{1}), ErrClosed)
	require.ErrorIs(t, stream.SetVolume(0.5), ErrClosed)
	require.ErrorIs(t, stream.Drain(context.Background()), ErrClosed)
}

func TestCaptureStreamReadAndClose(t *testing.T) {
	stream := newTestCaptureStream(ports.CaptureInfo{SampleRate: 48000, Channels: 2})
	require.Equal(t, ports.CaptureInfo{SampleRate: 48000, Channels: 2}, stream.Info())

	want := ports.AudioFrame{Samples: []float32{1, 2}, SampleRate: 48000, Channels: 2}
	stream.queue.push(want)
	frame, err := stream.Read(context.Background())
	require.NoError(t, err)
	require.Equal(t, want, frame)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err = stream.Read(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	require.NoError(t, stream.Close())
	require.NoError(t, stream.Close())
	_, err = stream.Read(context.Background())
	require.ErrorIs(t, err, ErrClosed)
}

func TestCaptureStreamReadAfterCloseIgnoresBufferedFrames(t *testing.T) {
	stream := newTestCaptureStream(ports.CaptureInfo{SampleRate: 48000, Channels: 1})
	stream.queue.push(ports.AudioFrame{Samples: []float32{1}, SampleRate: 48000, Channels: 1})
	require.NoError(t, stream.Close())

	require.Empty(t, stream.queue.frames)
	_, err := stream.Read(context.Background())
	require.ErrorIs(t, err, ErrClosed)
}

func TestCaptureStreamQueueCapacityIsEight(t *testing.T) {
	stream := newTestCaptureStream(ports.CaptureInfo{SampleRate: 16000, Channels: 1})
	t.Cleanup(func() { _ = stream.Close() })
	require.Equal(t, 8, cap(stream.queue.frames))
}

func TestCaptureDataProcUsesNegotiatedFormat(t *testing.T) {
	queue := newFrameQueue(frameBufferCapacity, captureFrameCapacity(48000, 2))
	source := &captureSource{}
	source.queue.Store(queue)
	var rate, channels atomic.Int64
	rate.Store(48000)
	channels.Store(2)
	proc := captureDataProc(source, &rate, &channels)

	input := make([]byte, 2*4) // two interleaved float32 samples (one frame of 1 channel pair)
	binary.NativeEndian.PutUint32(input[0:4], math.Float32bits(0.25))
	binary.NativeEndian.PutUint32(input[4:8], math.Float32bits(-0.5))
	proc(nil, input, 1)

	frame := <-queue.frames
	require.Equal(t, []float32{0.25, -0.5}, frame.Samples)
	require.Equal(t, 48000, frame.SampleRate)
	require.Equal(t, 2, frame.Channels)

	// The callback follows the format that Info() reports after negotiation.
	rate.Store(44100)
	channels.Store(1)
	proc(nil, input, 2)
	frame = <-queue.frames
	require.Equal(t, 44100, frame.SampleRate)
	require.Equal(t, 1, frame.Channels)
}

func TestCaptureDataProcNoAllocs(t *testing.T) {
	const (
		rate      = 48000
		channels  = 2
		sampleCnt = 2 * rate * devicePeriodMilliseconds / 1000
	)
	queue := newFrameQueue(frameBufferCapacity, captureFrameCapacity(rate, channels))
	source := &captureSource{}
	source.queue.Store(queue)
	var rateBits, channelBits atomic.Int64
	rateBits.Store(rate)
	channelBits.Store(channels)
	proc := captureDataProc(source, &rateBits, &channelBits)

	input := make([]byte, sampleCnt*4)
	for i := range sampleCnt {
		binary.NativeEndian.PutUint32(input[i*4:], math.Float32bits(float32(i%8)))
	}
	const batch = 4
	// Warm up pooled buffers and the callback closure.
	for range batch {
		proc(nil, input, 0)
	}
	for range batch {
		frame := <-queue.frames
		queue.recycle(frame.Samples)
	}
	require.Zero(t, queue.droppedCount())

	allocs := testing.AllocsPerRun(50, func() {
		for range batch {
			proc(nil, input, 0)
		}
		for range batch {
			frame := <-queue.frames
			queue.recycle(frame.Samples)
		}
	})
	require.Zero(t, allocs)
}

func TestCaptureStreamFramePoolIsBoundedAndRecycles(t *testing.T) {
	stream := newTestCaptureStream(ports.CaptureInfo{SampleRate: 16000, Channels: 1})
	t.Cleanup(func() { _ = stream.Close() })
	frameSize := captureFrameCapacity(16000, 1)
	slots := captureFrameSlots(frameSize)
	require.Equal(t, frameBufferCapacity, slots)
	require.Equal(t, slots, cap(stream.queue.free))

	inputA := make([]byte, 4)
	binary.NativeEndian.PutUint32(inputA, math.Float32bits(0.25))
	inputB := make([]byte, 4)
	binary.NativeEndian.PutUint32(inputB, math.Float32bits(-0.5))
	require.True(t, stream.queue.pushPCM(inputA, 16000, 1))
	require.True(t, stream.queue.pushPCM(inputB, 16000, 1))

	first, err := stream.Read(context.Background())
	require.NoError(t, err)
	require.Equal(t, []float32{0.25}, first.Samples)
	require.Equal(t, frameSize, cap(first.Samples))
	firstPtr := &first.Samples[0]

	second, err := stream.Read(context.Background())
	require.NoError(t, err)
	require.Equal(t, []float32{-0.5}, second.Samples)
	require.NotEqual(t, firstPtr, &second.Samples[0], "queued frames must use distinct pooled buffers")
	// No producer has reused the recycled first buffer yet, so its contents
	// stay intact until the next callback overwrites it.
	require.Equal(t, float32(0.25), *firstPtr)

	seen := make(map[*float32]struct{})
	for range 3 * slots {
		require.True(t, stream.queue.pushPCM(inputA, 16000, 1))
		frame, readErr := stream.Read(context.Background())
		require.NoError(t, readErr)
		seen[&frame.Samples[0]] = struct{}{}
	}
	require.LessOrEqual(t, len(seen), slots, "buffers must be recycled within the bounded pool")
}

func TestCaptureFrameSlotsClamped(t *testing.T) {
	tests := []struct {
		name     string
		rate     int
		channels int
		want     int
	}{
		{name: "16k mono keeps all slots", rate: 16000, channels: 1, want: frameBufferCapacity},
		{name: "48k stereo keeps all slots", rate: 48000, channels: 2, want: frameBufferCapacity},
		{name: "worst validated format clamped", rate: maxSampleRate, channels: maxChannels, want: 4},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frameSamples := captureFrameCapacity(tc.rate, tc.channels)
			slots := captureFrameSlots(frameSamples)
			require.Equal(t, tc.want, slots)
			require.GreaterOrEqual(t, slots, 1)
			require.LessOrEqual(t, slots*frameSamples*4, maxCaptureBufferBytes)
		})
	}
	t.Run("oversized frame keeps one slot", func(t *testing.T) {
		require.Equal(t, 1, captureFrameSlots(maxCaptureBufferBytes/4+1))
	})
}

func TestCaptureStreamCloseRecyclesBufferedFrames(t *testing.T) {
	stream := newTestCaptureStream(ports.CaptureInfo{SampleRate: 16000, Channels: 1})
	slots := cap(stream.queue.free)
	input := make([]byte, 4)
	require.True(t, stream.queue.pushPCM(input, 16000, 1))
	require.True(t, stream.queue.pushPCM(input, 16000, 1))
	require.Len(t, stream.queue.free, slots-2)

	require.NoError(t, stream.Close())
	require.Empty(t, stream.queue.frames)
	require.Len(t, stream.queue.free, slots)
}

func TestPlaybackQueueCapacityClamped(t *testing.T) {
	const maxSamples = maxPlaybackBufferBytes / 4
	tests := []struct {
		name     string
		rate     int
		channels int
		want     int
	}{
		{name: "48k stereo two seconds", rate: 48000, channels: 2, want: 48000 * 2 * 2},
		{name: "44.1k mono two seconds", rate: 44100, channels: 1, want: 44100 * 2},
		{name: "8k mono minimum", rate: 8000, channels: 1, want: 16000},
		{name: "extreme format clamped", rate: 384000, channels: 64, want: maxSamples},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			capacity := playbackQueueCapacity(tc.rate, tc.channels)
			require.Equal(t, tc.want, capacity)
			require.LessOrEqual(t, capacity*4, maxPlaybackBufferBytes)
			require.Greater(t, capacity, 0)
		})
	}
}

func TestSampleQueueWriteRollsBackPartialWriteOnCancel(t *testing.T) {
	queue := newSampleQueue(4)
	require.NoError(t, queue.write(context.Background(), []float32{1, 2}))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- queue.write(ctx, []float32{3, 4, 5, 6})
	}()
	require.Eventually(t, func() bool { return queue.pending() == 4 }, time.Second, time.Millisecond)
	cancel()

	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("write did not return after cancel")
	}
	require.Equal(t, 2, queue.pending())

	out := make([]float32, 4)
	require.Equal(t, 2, queue.read(out))
	require.Equal(t, []float32{1, 2, 0, 0}, out)
}

func TestSampleQueueWriteRollsBackAfterPartialConsumption(t *testing.T) {
	queue := newSampleQueue(5)
	require.NoError(t, queue.write(context.Background(), []float32{1, 2}))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- queue.write(ctx, []float32{3, 4, 5, 6, 7})
	}()
	// First chunk fills the queue to capacity (2 old + 3 new).
	require.Eventually(t, func() bool { return queue.pending() == 5 }, time.Second, time.Millisecond)

	// Consume one old sample; the write enqueues one more sample (6) and blocks again.
	out := make([]float32, 1)
	require.Equal(t, 1, queue.read(out))
	require.Equal(t, []float32{1}, out)
	require.Eventually(t, func() bool { return queue.pending() == 5 }, time.Second, time.Millisecond)
	cancel()

	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("write did not return after cancel")
	}
	// Only the old sample 2 remains; the partial tail (3,4,5,6) is rolled back.
	require.Equal(t, 1, queue.pending())
	all := make([]float32, 5)
	require.Equal(t, 1, queue.read(all))
	require.Equal(t, []float32{2, 0, 0, 0, 0}, all)
}

func TestSampleQueueWriteRollbackKeepsOtherWritersSerialized(t *testing.T) {
	queue := newSampleQueue(2)
	require.NoError(t, queue.write(context.Background(), []float32{1, 2}))

	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	second := make(chan error, 1)
	go func() { first <- queue.write(ctx, []float32{3}) }()
	go func() { second <- queue.write(ctx, []float32{4}) }()
	time.Sleep(20 * time.Millisecond)
	cancel()

	require.ErrorIs(t, <-first, context.Canceled)
	require.ErrorIs(t, <-second, context.Canceled)
	require.Equal(t, 2, queue.pending())
	out := make([]float32, 2)
	require.Equal(t, 2, queue.read(out))
	require.Equal(t, []float32{1, 2}, out)
}

type recordingReference struct {
	calls   int
	samples []float32
}

func (r *recordingReference) PushRender(samples []float32) {
	r.calls++
	r.samples = append(r.samples[:0], samples...)
}

type countingReference struct {
	calls   int
	samples int
}

func (r *countingReference) PushRender(samples []float32) {
	r.calls++
	r.samples += len(samples)
}

func decodePlaybackF32(out []byte) []float32 {
	samples := make([]float32, len(out)/4)
	for i := range samples {
		samples[i] = math.Float32frombits(binary.NativeEndian.Uint32(out[i*4:]))
	}
	return samples
}

func TestPlaybackSourceTapForwardsPostVolumeSamples(t *testing.T) {
	queue := newSampleQueue(16)
	require.NoError(t, queue.setVolume(0.5))
	require.NoError(t, queue.write(context.Background(), []float32{1, 2, 3, 4}))
	ref := &recordingReference{}
	source := &playbackSource{reference: ref}
	source.queue.Store(queue)

	out := make([]byte, 16)
	source.fill(out)
	want := []float32{0.5, 1, 1.5, 2}
	require.InDeltaSlice(t, want, decodePlaybackF32(out), 1e-6)
	require.Equal(t, 1, ref.calls)
	require.InDeltaSlice(t, want, ref.samples, 1e-6)

	// An empty queue outputs and taps silence, keeping the reference timeline
	// continuous with the device playback timeline.
	source.fill(out)
	require.Equal(t, 2, ref.calls)
	require.InDeltaSlice(t, []float32{0, 0, 0, 0}, ref.samples, 1e-6)
	require.InDeltaSlice(t, []float32{0, 0, 0, 0}, decodePlaybackF32(out), 1e-6)
}

func TestPlaybackSourceTapBeforeQueueAndNilReference(t *testing.T) {
	out := make([]byte, 16)

	t.Run("queue not published yet", func(t *testing.T) {
		ref := &recordingReference{}
		source := &playbackSource{reference: ref}
		source.fill(out)
		require.Zero(t, ref.calls)
		require.InDeltaSlice(t, []float32{0, 0, 0, 0}, decodePlaybackF32(out), 1e-6)
	})

	t.Run("no reference configured", func(t *testing.T) {
		queue := newSampleQueue(16)
		require.NoError(t, queue.write(context.Background(), []float32{0.25, -0.5}))
		source := &playbackSource{}
		source.queue.Store(queue)
		source.fill(out[:8])
		require.InDeltaSlice(t, []float32{0.25, -0.5}, decodePlaybackF32(out[:8]), 1e-6)
	})

	t.Run("short output ignored", func(t *testing.T) {
		ref := &recordingReference{}
		source := &playbackSource{reference: ref}
		source.fill([]byte{1, 2, 3})
		require.Zero(t, ref.calls)
	})
}

func TestPlaybackSourceFillNoAllocs(t *testing.T) {
	queue := newSampleQueue(8)
	ref := &countingReference{}
	source := &playbackSource{reference: ref}
	source.queue.Store(queue)
	out := make([]byte, 16)
	source.fill(out) // allocates scratch once

	allocs := testing.AllocsPerRun(100, func() {
		source.fill(out)
	})
	require.Zero(t, allocs)
	require.Positive(t, ref.calls)
}

func newTestPlaybackStream() *playbackStream {
	return &playbackStream{
		info:  ports.PlaybackInfo{SampleRate: 44100, Channels: 1},
		queue: newSampleQueue(8),
		done:  make(chan struct{}),
	}
}

func newTestCaptureStream(info ports.CaptureInfo) *captureStream {
	frameSamples := captureFrameCapacity(info.SampleRate, info.Channels)
	return &captureStream{
		info:  info,
		queue: newFrameQueue(captureFrameSlots(frameSamples), frameSamples),
		done:  make(chan struct{}),
	}
}

func TestParseDeviceID(t *testing.T) {
	tests := []struct {
		name         string
		raw          string
		wantExplicit bool
		wantErr      error
	}{
		{name: "empty is default device", raw: "", wantExplicit: false},
		{name: "valid hex", raw: "0a1b2c", wantExplicit: true},
		{name: "single byte", raw: "ff", wantExplicit: true},
		{name: "odd length invalid", raw: "abc", wantErr: ports.ErrInvalidDevice},
		{name: "non hex invalid", raw: "zzzz", wantErr: ports.ErrInvalidDevice},
		{
			name:    "too long invalid",
			raw:     strings.Repeat("ab", len(ma.DeviceID{})+1),
			wantErr: ports.ErrInvalidDevice,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id, explicit, err := parseDeviceID(tc.raw)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.False(t, explicit)
				require.Contains(t, err.Error(), tc.raw)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantExplicit, explicit)
			if tc.wantExplicit {
				require.Equal(t, tc.raw, id.String(), "device id hex must round-trip")
			}
		})
	}
}

func TestDeviceInfoToPort(t *testing.T) {
	id := ma.DeviceID{0x0a, 0x1b, 0x2c}
	// DeviceInfo.name is unexported, so only the ID/default mapping is
	// asserted here; the name is passed through by deviceInfoToPort.
	info := ma.DeviceInfo{ID: id, IsDefault: 1}

	got := deviceInfoToPort(&info)
	require.Equal(t, ports.AudioDevice{
		ID:        id.String(),
		Name:      "",
		IsDefault: true,
	}, got)

	info.IsDefault = 0
	require.False(t, deviceInfoToPort(&info).IsDefault)
}

func TestDeviceConfigExplicitDevice(t *testing.T) {
	id := ma.DeviceID{0x01, 0x02}
	tests := []struct {
		name         string
		deviceType   ma.DeviceType
		deviceID     *ma.DeviceID
		wantCapture  bool
		wantPlayback bool
	}{
		{name: "capture default device", deviceType: ma.Capture, wantCapture: false, wantPlayback: false},
		{name: "playback default device", deviceType: ma.Playback, wantCapture: false, wantPlayback: false},
		{name: "capture explicit device", deviceType: ma.Capture, deviceID: &id, wantCapture: true, wantPlayback: false},
		{name: "playback explicit device", deviceType: ma.Playback, deviceID: &id, wantCapture: false, wantPlayback: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := deviceConfig(tc.deviceType, 48000, 1, tc.deviceID)
			require.Equal(t, tc.wantCapture, cfg.Capture.DeviceID != nil)
			require.Equal(t, tc.wantPlayback, cfg.Playback.DeviceID != nil)
			sub := cfg.Capture
			if tc.deviceType == ma.Playback {
				sub = cfg.Playback
			}
			require.Equal(t, ma.FormatF32, sub.Format)
			require.Equal(t, ma.Shared, sub.ShareMode)
			require.Equal(t, uint32(1), sub.Channels)
		})
	}
}

func TestDeviceKindName(t *testing.T) {
	require.Equal(t, "capture", deviceKindName(ma.Capture))
	require.Equal(t, "playback", deviceKindName(ma.Playback))
	require.Equal(t, "audio", deviceKindName(ma.DeviceType(99)))
}

func TestOpenRejectsInvalidDeviceID(t *testing.T) {
	ctx := context.Background()
	adapter := New()

	_, err := adapter.OpenCapture(ctx, ports.CaptureRequest{DeviceID: "not-hex"})
	require.ErrorIs(t, err, ports.ErrInvalidDevice)

	_, err = adapter.OpenPlayback(ctx, ports.PlaybackRequest{SampleRate: 48000, Channels: 2, DeviceID: "abc"})
	require.ErrorIs(t, err, ports.ErrInvalidDevice)
}

func TestDeviceSmoke(t *testing.T) {
	if os.Getenv("LILY_AUDIO_DEVICE_TEST") != "1" {
		t.Skip("set LILY_AUDIO_DEVICE_TEST=1 to run a real audio device smoke test")
	}
	ctx := context.Background()
	adapter := New()

	t.Run("capture", func(t *testing.T) {
		stream, err := adapter.OpenCapture(ctx, ports.CaptureRequest{SampleRate: 48000, Channels: 1})
		if err != nil {
			t.Skipf("capture device unavailable: %v", err)
		}
		defer func() {
			require.NoError(t, stream.Close())
			require.NoError(t, stream.Close())
		}()

		info := stream.Info()
		require.Equal(t, 48000, info.SampleRate)
		require.Equal(t, 1, info.Channels)

		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		frame, err := stream.Read(readCtx)
		require.NoError(t, err)
		require.NotEmpty(t, frame.Samples)
		require.Equal(t, info, ports.CaptureInfo{SampleRate: frame.SampleRate, Channels: frame.Channels})
	})

	t.Run("playback", func(t *testing.T) {
		const rate = 48000
		stream, err := adapter.OpenPlayback(ctx, ports.PlaybackRequest{SampleRate: rate, Channels: 1})
		if err != nil {
			t.Skipf("playback device unavailable: %v", err)
		}
		defer func() {
			require.NoError(t, stream.Close())
			require.NoError(t, stream.Close())
		}()

		require.NoError(t, stream.SetVolume(0.1))
		silence := make([]float32, rate/10) // 100 ms
		require.NoError(t, stream.Write(ctx, silence))
		drainCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		require.NoError(t, stream.Drain(drainCtx))
	})
}

func TestDroppedFramesCounterDefault(t *testing.T) {
	stream := newTestCaptureStream(ports.CaptureInfo{SampleRate: 16000, Channels: 1})
	t.Cleanup(func() { assert.NoError(t, stream.Close()) })
	require.Equal(t, uint64(0), stream.queue.droppedCount())
}
