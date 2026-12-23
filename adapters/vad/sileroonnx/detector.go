//go:build cgo

package sileroonnx

import (
	"context"
	"errors"
	"fmt"
	"sync"

	ort "github.com/yalue/onnxruntime_go"

	"github.com/lynvael/Lily/internal/voice/ports"
)

const (
	// FrameSize is the number of samples in one 16 kHz Silero frame (32 ms).
	FrameSize = 512
	// SampleRate is the fixed sample rate of the model contract.
	SampleRate = 16000

	contextSize = 64
	inputSize   = contextSize + FrameSize
	outputDims  = 1
	numThreads  = 1
)

var (
	// ErrClosed is returned when a detector has been closed.
	ErrClosed = errors.New("silero vad: detector closed")

	inputNames  = []string{"input", "state", "sr"}
	outputNames = []string{"output", "stateN"}
)

// Option configures a Factory.
type Option func(*Factory)

// WithModelPath overrides the Silero VAD model file path.
func WithModelPath(path string) Option {
	return func(f *Factory) { f.modelPath = path }
}

// Factory creates independent per-session detectors, each with its own ONNX
// Runtime session and tensors.
type Factory struct {
	modelPath string
}

var _ ports.VoiceActivityDetectorFactory = (*Factory)(nil)

// NewFactory builds a detector factory. Initialize must be called once in the
// composition root before New creates detectors.
func NewFactory(opts ...Option) (*Factory, error) {
	f := &Factory{}
	for _, opt := range opts {
		opt(f)
	}
	return f, nil
}

// New creates a detector with a fresh ONNX Runtime session and its own
// tensors and state. The model size and checksum are verified before loading.
func (f *Factory) New(ctx context.Context) (ports.VoiceActivityDetector, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !ort.IsInitialized() {
		return nil, errors.New("silero vad: onnxruntime environment is not initialized (call sileroonnx.Initialize)")
	}
	modelPath, err := resolveModelPath(f.modelPath)
	if err != nil {
		return nil, err
	}

	options, err := ort.NewSessionOptions()
	if err != nil {
		return nil, fmt.Errorf("silero vad: create session options: %w", err)
	}
	defer func() { _ = options.Destroy() }()
	if err := options.SetIntraOpNumThreads(numThreads); err != nil {
		return nil, fmt.Errorf("silero vad: set intra-op threads: %w", err)
	}
	if err := options.SetInterOpNumThreads(numThreads); err != nil {
		return nil, fmt.Errorf("silero vad: set inter-op threads: %w", err)
	}

	inputTensor, err := ort.NewEmptyTensor[float32](ort.NewShape(1, inputSize))
	if err != nil {
		return nil, fmt.Errorf("silero vad: create input tensor: %w", err)
	}
	stateTensor, err := ort.NewEmptyTensor[float32](ort.NewShape(2, 1, 128))
	if err != nil {
		_ = inputTensor.Destroy()
		return nil, fmt.Errorf("silero vad: create state tensor: %w", err)
	}
	rateScalar, err := ort.NewScalar[int64](SampleRate)
	if err != nil {
		_ = inputTensor.Destroy()
		_ = stateTensor.Destroy()
		return nil, fmt.Errorf("silero vad: create sample rate scalar: %w", err)
	}
	outputTensor, err := ort.NewEmptyTensor[float32](ort.NewShape(1, outputDims))
	if err != nil {
		_ = inputTensor.Destroy()
		_ = stateTensor.Destroy()
		_ = rateScalar.Destroy()
		return nil, fmt.Errorf("silero vad: create output tensor: %w", err)
	}
	nextStateTensor, err := ort.NewEmptyTensor[float32](ort.NewShape(2, 1, 128))
	if err != nil {
		_ = inputTensor.Destroy()
		_ = stateTensor.Destroy()
		_ = rateScalar.Destroy()
		_ = outputTensor.Destroy()
		return nil, fmt.Errorf("silero vad: create next state tensor: %w", err)
	}

	session, err := ort.NewAdvancedSession(
		modelPath,
		inputNames,
		outputNames,
		[]ort.Value{inputTensor, stateTensor, rateScalar},
		[]ort.Value{outputTensor, nextStateTensor},
		options,
	)
	if err != nil {
		_ = inputTensor.Destroy()
		_ = stateTensor.Destroy()
		_ = rateScalar.Destroy()
		_ = outputTensor.Destroy()
		_ = nextStateTensor.Destroy()
		return nil, fmt.Errorf("silero vad: create session: %w", err)
	}

	return &Detector{
		session:         session,
		inputTensor:     inputTensor,
		stateTensor:     stateTensor,
		rateScalar:      rateScalar,
		outputTensor:    outputTensor,
		nextStateTensor: nextStateTensor,
	}, nil
}

// Detector is one session's Silero VAD state and ONNX Runtime session.
type Detector struct {
	mu sync.Mutex

	session         *ort.AdvancedSession
	inputTensor     *ort.Tensor[float32]
	stateTensor     *ort.Tensor[float32]
	rateScalar      *ort.Scalar[int64]
	outputTensor    *ort.Tensor[float32]
	nextStateTensor *ort.Tensor[float32]

	context [contextSize]float32
	closed  bool
}

var _ ports.VoiceActivityDetector = (*Detector)(nil)

// FrameSize returns 512 samples (32 ms at 16 kHz).
func (d *Detector) FrameSize() int { return FrameSize }

// ProcessFrame runs the model on one 512-sample frame and returns the speech
// probability in [0,1]. Calls on one detector are serialized.
func (d *Detector) ProcessFrame(ctx context.Context, frame []float32) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if len(frame) != FrameSize {
		return 0, fmt.Errorf(
			"%w: silero vad: frame has %d samples, want %d",
			ports.ErrInvalidRequest,
			len(frame),
			FrameSize,
		)
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.closed {
		return 0, ErrClosed
	}

	input := d.inputTensor.GetData()
	copy(input[:contextSize], d.context[:])
	copy(input[contextSize:], frame)

	if err := d.session.Run(); err != nil {
		return 0, fmt.Errorf("silero vad: run session: %w", err)
	}

	copy(d.context[:], frame[FrameSize-contextSize:])
	copy(d.stateTensor.GetData(), d.nextStateTensor.GetData())

	prob := float64(d.outputTensor.GetData()[0])
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return prob, nil
}

// Reset zeroes the recurrent state and the 64-sample context.
func (d *Detector) Reset() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.closed {
		return ErrClosed
	}
	d.context = [contextSize]float32{}
	clear(d.stateTensor.GetData())
	clear(d.nextStateTensor.GetData())
	clear(d.outputTensor.GetData())
	return nil
}

// Close releases the ONNX Runtime session and tensors. Repeated calls are
// no-ops.
func (d *Detector) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.closed {
		return nil
	}
	d.closed = true

	var errs []error
	destroy := func(name string, value ort.Value) {
		if value == nil {
			return
		}
		if err := value.Destroy(); err != nil {
			errs = append(errs, fmt.Errorf("silero vad: destroy %s: %w", name, err))
		}
	}
	if d.session != nil {
		if err := d.session.Destroy(); err != nil {
			errs = append(errs, fmt.Errorf("silero vad: destroy session: %w", err))
		}
		d.session = nil
	}
	destroy("output tensor", d.outputTensor)
	destroy("next state tensor", d.nextStateTensor)
	destroy("input tensor", d.inputTensor)
	destroy("state tensor", d.stateTensor)
	destroy("sample rate scalar", d.rateScalar)
	d.inputTensor = nil
	d.stateTensor = nil
	d.rateScalar = nil
	d.outputTensor = nil
	d.nextStateTensor = nil
	return errors.Join(errs...)
}
