//go:build cgo

// Package malgo implements the voice audio ports (AudioInput/AudioOutput) on
// gen2brain/malgo (miniaudio) using shared-mode float32 interleaved devices.
package malgo

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	ma "github.com/gen2brain/malgo"

	"github.com/lynvael/Lily/internal/voice/ports"
)

const (
	defaultCaptureSampleRate = 16000
	defaultCaptureChannels   = 1
	devicePeriodMilliseconds = 20
	frameBufferCapacity      = 8
	// captureFramePeriods gives each pooled capture frame headroom for backends
	// that deliver more than one nominal device period per callback.
	captureFramePeriods = 2
	// maxCaptureBufferBytes caps the capture frame pool at 16 MiB, by analogy
	// with maxPlaybackBufferBytes: extreme validated formats get fewer queued
	// frames instead of an unbounded preallocation.
	maxCaptureBufferBytes = 16 << 20
	playbackBufferSeconds = 2
	// maxPlaybackBufferBytes caps the playback queue at 16 MiB (~4.2M float32
	// samples). The requested 2 seconds are clamped to this ceiling so extreme
	// formats (e.g. 384 kHz x 64 channels) do not allocate hundreds of MiB.
	maxPlaybackBufferBytes = 16 << 20
	// playbackDrainTail covers the device period that remains after the last
	// samples leave the queue and before miniaudio finishes playing them.
	playbackDrainTail = 50 * time.Millisecond
	minSampleRate     = 8000
	maxSampleRate     = 384000
	maxChannels       = 64
)

// playbackQueueCapacity returns the sample capacity for the playback ring
// buffer: two seconds of audio, clamped to maxPlaybackBufferBytes.
func playbackQueueCapacity(rate, channels int) int {
	maxSamples := maxPlaybackBufferBytes / 4
	samples := rate * channels * playbackBufferSeconds
	return max(min(samples, maxSamples), 1)
}

// captureFrameCapacity returns the interleaved sample capacity of one pooled
// capture frame for the negotiated format and device callback period. Two
// nominal 20 ms periods cover backends that coalesce periods; a callback buffer
// larger than this is dropped and counted rather than allocated on the audio
// thread.
func captureFrameCapacity(rate, channels int) int {
	samples := rate * channels * devicePeriodMilliseconds * captureFramePeriods / 1000
	return max(samples, 1)
}

// captureFrameSlots bounds the pool byte budget while keeping full slot count
// for real formats and at least one slot for extreme ones.
func captureFrameSlots(frameSamples int) int {
	if frameSamples < 1 {
		frameSamples = 1
	}
	maxSamples := maxCaptureBufferBytes / 4
	return max(1, min(frameBufferCapacity, maxSamples/frameSamples))
}

// Adapter opens malgo capture and playback streams. It implements
// ports.AudioInput, ports.AudioOutput and ports.AudioDeviceLister.
type Adapter struct{}

var (
	_ ports.AudioInput        = (*Adapter)(nil)
	_ ports.AudioOutput       = (*Adapter)(nil)
	_ ports.AudioDeviceLister = (*Adapter)(nil)
)

// New returns a stateless adapter; each stream owns its own miniaudio context
// and device.
func New() *Adapter { return &Adapter{} }

func resolveCaptureRequest(req ports.CaptureRequest) (rate, channels int, err error) {
	rate = req.SampleRate
	if rate == 0 {
		rate = defaultCaptureSampleRate
	}
	channels = req.Channels
	if channels == 0 {
		channels = defaultCaptureChannels
	}
	if err := validateDeviceFormat(rate, channels); err != nil {
		return 0, 0, err
	}
	return rate, channels, nil
}

func resolvePlaybackRequest(req ports.PlaybackRequest) (rate, channels int, err error) {
	if err := validateDeviceFormat(req.SampleRate, req.Channels); err != nil {
		return 0, 0, err
	}
	return req.SampleRate, req.Channels, nil
}

// negotiatedPlaybackInfo reports the device's client format; non-positive
// device values fall back to the requested format before validation.
func negotiatedPlaybackInfo(actualRate, actualChannels, requestedRate, requestedChannels int) (ports.PlaybackInfo, error) {
	info := ports.PlaybackInfo{SampleRate: actualRate, Channels: actualChannels}
	if info.SampleRate <= 0 {
		info.SampleRate = requestedRate
	}
	if info.Channels <= 0 {
		info.Channels = requestedChannels
	}
	if err := validateDeviceFormat(info.SampleRate, info.Channels); err != nil {
		return ports.PlaybackInfo{}, err
	}
	return info, nil
}

func validateDeviceFormat(rate, channels int) error {
	if rate < minSampleRate || rate > maxSampleRate {
		return fmt.Errorf(
			"%w: malgo: sample rate %d out of [%d,%d]",
			ports.ErrInvalidRequest,
			rate,
			minSampleRate,
			maxSampleRate,
		)
	}
	if channels < 1 || channels > maxChannels {
		return fmt.Errorf(
			"%w: malgo: channel count %d out of [1,%d]",
			ports.ErrInvalidRequest,
			channels,
			maxChannels,
		)
	}
	return nil
}

func deviceConfig(deviceType ma.DeviceType, rate, channels int, deviceID *ma.DeviceID) ma.DeviceConfig {
	cfg := ma.DefaultDeviceConfig(deviceType)
	cfg.SampleRate = uint32(rate)
	cfg.PeriodSizeInMilliseconds = devicePeriodMilliseconds
	sub := &cfg.Capture
	if deviceType == ma.Playback {
		sub = &cfg.Playback
	}
	sub.Format = ma.FormatF32
	sub.Channels = uint32(channels)
	// Always shared: exclusive mode is never requested so other applications
	// keep access to the device.
	sub.ShareMode = ma.Shared
	if deviceID != nil {
		sub.DeviceID = unsafe.Pointer(deviceID)
	}
	return cfg
}

// parseDeviceID parses an adapter device ID; an empty ID selects the system
// default device.
func parseDeviceID(raw string) (id ma.DeviceID, explicit bool, err error) {
	if raw == "" {
		return ma.DeviceID{}, false, nil
	}
	id, err = ma.ParseDeviceID(raw)
	if err != nil {
		return ma.DeviceID{}, false, fmt.Errorf("%w: malgo: parse device id %q: %w", ports.ErrInvalidDevice, raw, err)
	}
	return id, true, nil
}

func explicitDevice(id ma.DeviceID, explicit bool) *ma.DeviceID {
	if !explicit {
		return nil
	}
	return &id
}

func deviceKindName(kind ma.DeviceType) string {
	switch kind {
	case ma.Capture:
		return "capture"
	case ma.Playback:
		return "playback"
	default:
		return "audio"
	}
}

// deviceInfoToPort maps a malgo device description onto the port DTO.
func deviceInfoToPort(info *ma.DeviceInfo) ports.AudioDevice {
	return ports.AudioDevice{
		ID:        info.ID.String(),
		Name:      info.Name(),
		IsDefault: info.IsDefault != 0,
	}
}

func listDevices(ctx ma.Context, kind ma.DeviceType) ([]ports.AudioDevice, error) {
	infos, err := ctx.Devices(kind)
	if err != nil {
		return nil, fmt.Errorf(
			"%w: malgo: list %s devices: %w",
			ports.ErrDeviceUnavailable,
			deviceKindName(kind),
			err,
		)
	}
	out := make([]ports.AudioDevice, 0, len(infos))
	for i := range infos {
		out = append(out, deviceInfoToPort(&infos[i]))
	}
	return out, nil
}

// ListAudioDevices enumerates the active capture and playback devices.
func (a *Adapter) ListAudioDevices(ctx context.Context) (ports.AudioDevices, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ports.AudioDevices{}, err
	}
	mctx, err := ma.InitContext(nil, ma.ContextConfig{}, nil)
	if err != nil {
		return ports.AudioDevices{}, fmt.Errorf("%w: malgo: init context: %w", ports.ErrDeviceUnavailable, err)
	}
	defer func() {
		_ = mctx.Uninit()
		mctx.Free()
	}()
	inputs, err := listDevices(mctx.Context, ma.Capture)
	if err != nil {
		return ports.AudioDevices{}, err
	}
	outputs, err := listDevices(mctx.Context, ma.Playback)
	if err != nil {
		return ports.AudioDevices{}, err
	}
	return ports.AudioDevices{Inputs: inputs, Outputs: outputs}, nil
}

// OpenCapture opens the default capture device in shared mode at the requested
// (or native) format. Frames are delivered in AudioFrame.Samples as
// interleaved float32.
func (a *Adapter) OpenCapture(ctx context.Context, req ports.CaptureRequest) (ports.CaptureStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rate, channels, err := resolveCaptureRequest(req)
	if err != nil {
		return nil, err
	}
	deviceID, explicit, err := parseDeviceID(req.DeviceID)
	if err != nil {
		return nil, err
	}

	mctx, err := ma.InitContext(nil, ma.ContextConfig{}, nil)
	if err != nil {
		return nil, fmt.Errorf("malgo: init context: %w", err)
	}

	source := &captureSource{}
	formatRate := &atomic.Int64{}
	formatChannels := &atomic.Int64{}
	formatRate.Store(int64(rate))
	formatChannels.Store(int64(channels))
	dataProc := captureDataProc(source, formatRate, formatChannels)

	cfg := deviceConfig(ma.Capture, rate, channels, explicitDevice(deviceID, explicit))
	dev, err := ma.InitDevice(mctx.Context, cfg, ma.DeviceCallbacks{Data: dataProc})
	if explicit {
		// InitDevice copies the device ID into the C config synchronously.
		runtime.KeepAlive(deviceID)
	}
	if err != nil {
		_ = mctx.Uninit()
		mctx.Free()
		if explicit {
			return nil, fmt.Errorf(
				"%w: malgo: init capture device %q: %w",
				ports.ErrDeviceUnavailable,
				req.DeviceID,
				err,
			)
		}
		return nil, fmt.Errorf("malgo: init capture device: %w", err)
	}

	info := ports.CaptureInfo{
		SampleRate: int(dev.SampleRate()),
		Channels:   int(dev.CaptureChannels()),
	}
	if info.SampleRate <= 0 {
		info.SampleRate = rate
	}
	if info.Channels <= 0 {
		info.Channels = channels
	}
	// Tag callback frames with the negotiated format reported by Info().
	formatRate.Store(int64(info.SampleRate))
	formatChannels.Store(int64(info.Channels))

	// The callback starts only after dev.Start(); publish the pool sized for
	// the negotiated format before starting the device.
	frameSamples := captureFrameCapacity(info.SampleRate, info.Channels)
	queue := newFrameQueue(captureFrameSlots(frameSamples), frameSamples)
	source.queue.Store(queue)

	stream := &captureStream{
		info:  info,
		queue: queue,
		ctx:   mctx,
		dev:   dev,
		done:  make(chan struct{}),
	}

	if err := dev.Start(); err != nil {
		dev.Uninit()
		_ = mctx.Uninit()
		mctx.Free()
		return nil, fmt.Errorf("malgo: start capture device: %w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return stream, nil
}

// captureSource holds the frame queue published before the capture device
// starts; the audio callback loads it atomically.
type captureSource struct {
	queue atomic.Pointer[frameQueue]
}

func captureDataProc(source *captureSource, rate, channels *atomic.Int64) ma.DataProc {
	return func(_, input []byte, _ uint32) {
		queue := source.queue.Load()
		if queue == nil || len(input) < 4 {
			return
		}
		queue.pushPCM(input, int(rate.Load()), int(channels.Load()))
	}
}

type captureStream struct {
	mu     sync.Mutex
	closed bool

	info  ports.CaptureInfo
	queue *frameQueue
	ctx   *ma.AllocatedContext
	dev   *ma.Device
	done  chan struct{}
	// held is the frame returned by the last Read; it is recycled on the next
	// Read per the single-consumer CaptureStream ownership contract.
	held []float32
}

var _ ports.CaptureStream = (*captureStream)(nil)

func (s *captureStream) Info() ports.CaptureInfo { return s.info }

func (s *captureStream) Read(ctx context.Context) (ports.AudioFrame, error) {
	s.recycleHeld()
	if err := ctx.Err(); err != nil {
		return ports.AudioFrame{}, err
	}
	select {
	case <-s.done:
		return ports.AudioFrame{}, ErrClosed
	default:
	}
	select {
	case frame := <-s.queue.frames:
		// Close wins over a concurrently available buffered frame.
		select {
		case <-s.done:
			if s.queue != nil {
				s.queue.recycle(frame.Samples)
			}
			return ports.AudioFrame{}, ErrClosed
		default:
			s.held = frame.Samples
			return frame, nil
		}
	case <-s.done:
		return ports.AudioFrame{}, ErrClosed
	case <-ctx.Done():
		return ports.AudioFrame{}, ctx.Err()
	}
}

func (s *captureStream) recycleHeld() {
	if s.held == nil {
		return
	}
	buf := s.held
	s.held = nil
	if s.queue != nil {
		s.queue.recycle(buf)
	}
}

func (s *captureStream) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	close(s.done)

	var errs []error
	if s.dev != nil {
		s.dev.Uninit()
		s.dev = nil
	}
	if s.queue != nil {
		s.queue.reset()
	}
	if s.ctx != nil {
		if err := s.ctx.Uninit(); err != nil {
			errs = append(errs, fmt.Errorf("malgo: uninit context: %w", err))
		}
		s.ctx.Free()
		s.ctx = nil
	}
	return errors.Join(errs...)
}

// OpenPlayback opens the default playback device in shared mode at the
// requested format. If the backend negotiates a different client format, the
// stream reports it from Info and Write expects samples in that format.
func (a *Adapter) OpenPlayback(ctx context.Context, req ports.PlaybackRequest) (ports.PlaybackStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rate, channels, err := resolvePlaybackRequest(req)
	if err != nil {
		return nil, err
	}
	deviceID, explicit, err := parseDeviceID(req.DeviceID)
	if err != nil {
		return nil, err
	}

	mctx, err := ma.InitContext(nil, ma.ContextConfig{}, nil)
	if err != nil {
		return nil, fmt.Errorf("malgo: init context: %w", err)
	}

	// The callback starts only after dev.Start(); the queue is published on
	// the source with the negotiated format before starting the device.
	source := &playbackSource{reference: req.Reference}

	callbacks := ma.DeviceCallbacks{
		Data: func(output, _ []byte, _ uint32) {
			source.fill(output)
		},
	}

	cfg := deviceConfig(ma.Playback, rate, channels, explicitDevice(deviceID, explicit))
	dev, err := ma.InitDevice(mctx.Context, cfg, callbacks)
	if explicit {
		// InitDevice copies the device ID into the C config synchronously.
		runtime.KeepAlive(deviceID)
	}
	if err != nil {
		_ = mctx.Uninit()
		mctx.Free()
		if explicit {
			return nil, fmt.Errorf(
				"%w: malgo: init playback device %q: %w",
				ports.ErrDeviceUnavailable,
				req.DeviceID,
				err,
			)
		}
		return nil, fmt.Errorf("malgo: init playback device: %w", err)
	}

	info, err := negotiatedPlaybackInfo(
		int(dev.SampleRate()),
		int(dev.PlaybackChannels()),
		rate,
		channels,
	)
	if err != nil {
		dev.Uninit()
		_ = mctx.Uninit()
		mctx.Free()
		return nil, fmt.Errorf("malgo: negotiated playback format: %w", err)
	}
	queue := newSampleQueue(playbackQueueCapacity(info.SampleRate, info.Channels))
	source.queue.Store(queue)

	stream := &playbackStream{
		info:  info,
		queue: queue,
		ctx:   mctx,
		dev:   dev,
		done:  make(chan struct{}),
		tail:  playbackDrainTail,
	}

	if err := dev.Start(); err != nil {
		dev.Uninit()
		_ = mctx.Uninit()
		mctx.Free()
		return nil, fmt.Errorf("malgo: start playback device: %w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return stream, nil
}

// playbackSource fills one device playback buffer from the sample queue and
// forwards the post-volume interleaved samples to the optional echo reference
// tap. The queue is an atomic pointer because the device callback can run
// before the queue is published. Only the device callback uses it.
type playbackSource struct {
	queue     atomic.Pointer[sampleQueue]
	reference ports.RenderReference
	scratch   []float32
}

func (s *playbackSource) fill(output []byte) {
	if len(output) < 4 {
		return
	}
	sampleCount := len(output) / 4
	if cap(s.scratch) < sampleCount {
		s.scratch = make([]float32, sampleCount)
	}
	dst := s.scratch[:sampleCount]
	if queue := s.queue.Load(); queue != nil {
		queue.read(dst)
		if s.reference != nil {
			s.reference.PushRender(dst)
		}
	} else {
		clear(dst)
	}
	for i, sample := range dst {
		binary.NativeEndian.PutUint32(output[i*4:], math.Float32bits(sample))
	}
}

type playbackStream struct {
	mu     sync.Mutex
	closed bool

	info  ports.PlaybackInfo
	queue *sampleQueue
	ctx   *ma.AllocatedContext
	dev   *ma.Device
	done  chan struct{}
	tail  time.Duration
}

var _ ports.PlaybackStream = (*playbackStream)(nil)

func (s *playbackStream) Info() ports.PlaybackInfo { return s.info }

func (s *playbackStream) Write(ctx context.Context, samples []float32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.queue.write(ctx, samples)
}

func (s *playbackStream) SetVolume(volume float64) error {
	if math.IsNaN(volume) || volume < 0 || volume > 1 {
		return fmt.Errorf("%w: malgo: volume %v out of [0,1]", ports.ErrInvalidRequest, volume)
	}
	return s.queue.setVolume(volume)
}

func (s *playbackStream) Drain(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.queue.waitEmpty(ctx); err != nil {
		return err
	}
	if s.tail <= 0 {
		return nil
	}
	timer := time.NewTimer(s.tail)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return ErrClosed
	}
}

func (s *playbackStream) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	close(s.done)
	if s.queue != nil {
		s.queue.close()
	}

	var errs []error
	if s.dev != nil {
		s.dev.Uninit()
		s.dev = nil
	}
	if s.ctx != nil {
		if err := s.ctx.Uninit(); err != nil {
			errs = append(errs, fmt.Errorf("malgo: uninit context: %w", err))
		}
		s.ctx.Free()
		s.ctx = nil
	}
	return errors.Join(errs...)
}
