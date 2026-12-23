//go:build cgo

package sileroonnx

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/voice/ports"
)

var (
	ortReady   bool
	ortInitErr error
)

func TestMain(m *testing.M) {
	libraryPath, found := findRuntimeLibrary()
	if found {
		if err := Initialize(libraryPath); err != nil {
			ortInitErr = err
		} else {
			ortReady = true
		}
	}
	code := m.Run()
	if ortReady {
		_ = CloseEnvironment()
	}
	os.Exit(code)
}

func requireORT(t *testing.T) {
	t.Helper()
	if ortReady {
		return
	}
	if ortInitErr != nil {
		t.Fatalf("initialize onnxruntime: %v", ortInitErr)
	}
	t.Skip("onnxruntime shared library not found")
}

func TestEnvironmentInitializeIsIdempotent(t *testing.T) {
	requireORT(t)
	require.NoError(t, Initialize(""))
	require.NoError(t, Initialize(""))
}

func TestEnvironmentCloseIsIdempotent(t *testing.T) {
	requireORT(t)
	require.NoError(t, CloseEnvironment())
	require.NoError(t, CloseEnvironment())

	libraryPath, found := findRuntimeLibrary()
	require.True(t, found)
	require.NoError(t, Initialize(libraryPath))
	ortReady = true
}

func TestResolveRuntimeLibraryErrors(t *testing.T) {
	t.Setenv(EnvironmentPathEnv, "")
	setExecutablePath(t, filepath.Join(t.TempDir(), "lily.exe"))

	missing := filepath.Join(t.TempDir(), "missing.dll")
	_, err := resolveLibraryPath(missing)
	require.ErrorIs(t, err, ErrLibraryNotFound)

	dir := t.TempDir()
	_, err = resolveLibraryPath(dir)
	require.ErrorIs(t, err, ErrLibraryNotFound)
}

func TestResolveRuntimeLibraryUsesArgumentAndEnvironment(t *testing.T) {
	library := filepath.Join(t.TempDir(), "custom.dll")
	require.NoError(t, os.WriteFile(library, []byte("stub"), 0o600))

	t.Setenv(EnvironmentPathEnv, "")
	got, err := resolveLibraryPath(library)
	require.NoError(t, err)
	require.Equal(t, library, got)

	t.Setenv(EnvironmentPathEnv, library)
	got, err = resolveLibraryPath("")
	require.NoError(t, err)
	require.Equal(t, library, got)
	require.True(t, filepath.IsAbs(got))

	other := filepath.Join(t.TempDir(), "other.dll")
	require.NoError(t, os.WriteFile(other, []byte("stub"), 0o600))
	got, err = resolveLibraryPath(other)
	require.NoError(t, err)
	require.Equal(t, other, got)

	// A relative environment path resolves to an absolute path.
	t.Chdir(filepath.Dir(library))
	t.Setenv(EnvironmentPathEnv, filepath.Base(library))
	got, err = resolveLibraryPath("")
	require.NoError(t, err)
	require.Equal(t, library, got)
}

func TestResolveRuntimeLibraryFromExecutableDirectory(t *testing.T) {
	t.Setenv(EnvironmentPathEnv, "")
	exeDir := t.TempDir()
	library := filepath.Join(exeDir, defaultLibraryName())
	require.NoError(t, os.WriteFile(library, []byte("stub"), 0o600))
	setExecutablePath(t, filepath.Join(exeDir, "lily.exe"))

	got, err := resolveLibraryPath("")
	require.NoError(t, err)
	require.Equal(t, library, got)
	require.True(t, filepath.IsAbs(got))
}

func TestResolveRuntimeLibraryIgnoresWorkingDirectory(t *testing.T) {
	t.Setenv(EnvironmentPathEnv, "")
	workDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(workDir, defaultLibraryName()), []byte("stub"), 0o600))
	t.Chdir(workDir)
	setExecutablePath(t, filepath.Join(t.TempDir(), "lily.exe"))

	_, err := resolveLibraryPath("")
	require.ErrorIs(t, err, ErrLibraryNotFound)
}

func setExecutablePath(t *testing.T, path string) {
	t.Helper()
	previous := executablePath
	executablePath = func() (string, error) { return path, nil }
	t.Cleanup(func() { executablePath = previous })
}

func TestModelFileChecksum(t *testing.T) {
	modelPath := findRepoFile(t, modelRelativePath)
	require.NoError(t, verifyModel(modelPath))

	info, err := os.Stat(modelPath)
	require.NoError(t, err)
	require.Equal(t, int64(ModelSize), info.Size())

	bad := filepath.Join(t.TempDir(), "bad.onnx")
	require.NoError(t, os.WriteFile(bad, []byte("not a model"), 0o600))
	err = verifyModel(bad)
	require.ErrorIs(t, err, ErrModelMismatch)
}

func TestResolveModelPath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.onnx")
	_, err := resolveModelPath(missing)
	require.ErrorIs(t, err, ErrModelNotFound)

	t.Setenv(ModelPathEnv, findRepoFile(t, modelRelativePath))
	path, err := resolveModelPath("")
	require.NoError(t, err)
	require.Equal(t, path, os.Getenv(ModelPathEnv))
}

func TestResolveModelPathFallsBackToEmbeddedCopy(t *testing.T) {
	t.Setenv(ModelPathEnv, "")
	t.Chdir(t.TempDir())
	cacheRoot := t.TempDir()
	userCacheDir = func() (string, error) { return cacheRoot, nil }
	t.Cleanup(func() { userCacheDir = os.UserCacheDir })

	path, err := resolveModelPath("")
	require.NoError(t, err)
	require.Equal(t, filepath.Join(cacheRoot, modelCacheDirName, modelCacheFileName), path)
	require.NoError(t, verifyModel(path))

	// A valid cache file is reused.
	pathAgain, err := resolveModelPath("")
	require.NoError(t, err)
	require.Equal(t, path, pathAgain)

	// A corrupt cache file is replaced with the embedded copy.
	require.NoError(t, os.WriteFile(path, []byte("corrupt"), 0o600))
	pathRewritten, err := resolveModelPath("")
	require.NoError(t, err)
	require.Equal(t, path, pathRewritten)
	require.NoError(t, verifyModel(path))
}

func TestMaterializeEmbeddedModelCacheWriteFailure(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))
	userCacheDir = func() (string, error) { return blocker, nil }
	t.Cleanup(func() { userCacheDir = os.UserCacheDir })

	_, err := materializeEmbeddedModel()
	require.Error(t, err)
	t.Logf("cache error: %v", err)
}

func TestMaterializeEmbeddedModelConcurrent(t *testing.T) {
	tests := []struct {
		name      string
		seedCache bool
	}{
		{name: "missing cache"},
		{name: "corrupt cache", seedCache: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cacheRoot := t.TempDir()
			userCacheDir = func() (string, error) { return cacheRoot, nil }
			t.Cleanup(func() { userCacheDir = os.UserCacheDir })

			expected := filepath.Join(cacheRoot, modelCacheDirName, modelCacheFileName)
			if tc.seedCache {
				require.NoError(t, os.MkdirAll(filepath.Dir(expected), 0o700))
				require.NoError(t, os.WriteFile(expected, []byte("corrupt"), 0o600))
			}

			const workers = 12
			var wg sync.WaitGroup
			paths := make(chan string, workers)
			errs := make(chan error, workers)
			for range workers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					path, err := materializeEmbeddedModel()
					if err != nil {
						errs <- err
						return
					}
					paths <- path
				}()
			}
			wg.Wait()
			close(paths)
			close(errs)

			for err := range errs {
				require.NoError(t, err)
			}
			var count int
			for path := range paths {
				count++
				require.Equal(t, expected, path)
			}
			require.Equal(t, workers, count)
			require.NoError(t, verifyModel(expected))
		})
	}
}

func TestVerifyModelBytesRejectsMismatch(t *testing.T) {
	require.ErrorIs(t, verifyModelBytes([]byte("not a model")), ErrModelMismatch)
}

func TestFactoryMissingAndMismatchedModel(t *testing.T) {
	requireORT(t)

	missing := filepath.Join(t.TempDir(), "missing.onnx")
	factory, err := NewFactory(WithModelPath(missing))
	require.NoError(t, err)
	_, err = factory.New(context.Background())
	require.ErrorIs(t, err, ErrModelNotFound)

	bad := filepath.Join(t.TempDir(), "bad.onnx")
	require.NoError(t, os.WriteFile(bad, []byte("not a model"), 0o600))
	factory, err = NewFactory(WithModelPath(bad))
	require.NoError(t, err)
	_, err = factory.New(context.Background())
	require.ErrorIs(t, err, ErrModelMismatch)
}

func TestFactoryNewRequiresContext(t *testing.T) {
	requireORT(t)
	factory, err := NewFactory()
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = factory.New(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

func TestDetectorFrameValidationAndContext(t *testing.T) {
	requireORT(t)
	ctx := context.Background()
	detector := newDetector(t, ctx)

	tests := []struct {
		name    string
		frame   []float32
		ctx     context.Context
		wantErr error
	}{
		{name: "short frame", frame: make([]float32, FrameSize-1), ctx: ctx, wantErr: ports.ErrInvalidRequest},
		{name: "long frame", frame: make([]float32, FrameSize+1), ctx: ctx, wantErr: ports.ErrInvalidRequest},
		{name: "nil frame", frame: nil, ctx: ctx, wantErr: ports.ErrInvalidRequest},
		{name: "cancelled context", frame: make([]float32, FrameSize), ctx: cancelledContext(), wantErr: context.Canceled},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prob, err := detector.ProcessFrame(tc.ctx, tc.frame)
			require.ErrorIs(t, err, tc.wantErr)
			require.Zero(t, prob)
		})
	}
	require.Equal(t, FrameSize, detector.FrameSize())
}

func TestDetectorSilenceAndNoiseAreNotSpeech(t *testing.T) {
	requireORT(t)
	ctx := context.Background()

	tests := []struct {
		name  string
		frame func(i int) []float32
	}{
		{name: "silence", frame: func(int) []float32 { return make([]float32, FrameSize) }},
		{name: "low white noise", frame: noiseFrames(0.01, 31, 7)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			detector := newDetector(t, ctx)
			var maxProb float64
			for i := range 31 {
				prob, err := detector.ProcessFrame(ctx, tc.frame(i))
				require.NoError(t, err)
				require.GreaterOrEqual(t, prob, 0.0)
				require.LessOrEqual(t, prob, 1.0)
				maxProb = math.Max(maxProb, prob)
			}
			t.Logf("%s: max speech probability = %.6f", tc.name, maxProb)
			require.Less(t, maxProb, 0.5)
		})
	}
}

func TestDetectorSpeechProbability(t *testing.T) {
	requireORT(t)
	ctx := context.Background()
	frames := speechFrames(t)

	detector := newDetector(t, ctx)
	var maxProb float64
	var speechFramesAbove int
	for i, frame := range frames {
		prob, err := detector.ProcessFrame(ctx, frame)
		require.NoError(t, err, "frame %d", i)
		require.GreaterOrEqual(t, prob, 0.0)
		require.LessOrEqual(t, prob, 1.0)
		maxProb = math.Max(maxProb, prob)
		if prob > 0.5 {
			speechFramesAbove++
		}
	}
	t.Logf("speech: frames=%d above_0.5=%d max probability=%.6f", len(frames), speechFramesAbove, maxProb)
	require.Greater(t, maxProb, 0.5)
	require.Greater(t, speechFramesAbove, 0)
}

func TestDetectorDeterministicAndReset(t *testing.T) {
	requireORT(t)
	ctx := context.Background()
	frames := speechFrames(t)[:16]
	baseline := runFrames(t, ctx, newDetector(t, ctx), frames)

	detector := newDetector(t, ctx)
	first := runFrames(t, ctx, detector, frames)
	require.InDeltaSlice(t, baseline, first, 1e-6)

	require.NoError(t, detector.Reset())
	second := runFrames(t, ctx, detector, frames)
	require.InDeltaSlice(t, baseline, second, 1e-6)
}

func TestDetectorSessionsAreIndependent(t *testing.T) {
	requireORT(t)
	ctx := context.Background()
	frames := speechFrames(t)[:20]

	factory, err := NewFactory()
	require.NoError(t, err)

	first, err := factory.New(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = first.Close() })
	second, err := factory.New(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = second.Close() })

	require.NoError(t, first.Reset())
	require.NoError(t, second.Reset())

	type result struct {
		probs []float64
		err   error
	}
	run := func(d ports.VoiceActivityDetector) result {
		probs := make([]float64, 0, len(frames))
		for _, frame := range frames {
			prob, err := d.ProcessFrame(ctx, frame)
			if err != nil {
				return result{err: err}
			}
			probs = append(probs, prob)
		}
		return result{probs: probs}
	}

	var wg sync.WaitGroup
	results := make([]result, 2)
	wg.Add(2)
	go func() { defer wg.Done(); results[0] = run(first) }()
	go func() { defer wg.Done(); results[1] = run(second) }()
	wg.Wait()

	require.NoError(t, results[0].err)
	require.NoError(t, results[1].err)
	require.InDeltaSlice(t, results[0].probs, results[1].probs, 1e-6)

	// Closing one detector must not affect the other session.
	require.NoError(t, first.Close())
	subsequent, err := second.ProcessFrame(ctx, frames[0])
	require.NoError(t, err)
	require.GreaterOrEqual(t, subsequent, 0.0)
	require.LessOrEqual(t, subsequent, 1.0)
}

func TestDetectorConcurrentProcessFrame(t *testing.T) {
	requireORT(t)
	ctx := context.Background()
	detector := newDetector(t, ctx)
	frame := make([]float32, FrameSize)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 4 {
				prob, err := detector.ProcessFrame(ctx, frame)
				if err != nil {
					errs <- err
					return
				}
				if prob < 0 || prob > 1 {
					errs <- fmt.Errorf("probability out of range: %v", prob)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
}

func TestDetectorCloseIsIdempotent(t *testing.T) {
	requireORT(t)
	ctx := context.Background()
	detector := newDetector(t, ctx)

	require.NoError(t, detector.Close())
	require.NoError(t, detector.Close())

	_, err := detector.ProcessFrame(ctx, make([]float32, FrameSize))
	require.ErrorIs(t, err, ErrClosed)
	require.ErrorIs(t, detector.Reset(), ErrClosed)
}

func newDetector(t *testing.T, ctx context.Context) *Detector {
	t.Helper()
	factory, err := NewFactory()
	require.NoError(t, err)
	detector, err := factory.New(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = detector.Close() })
	return detector.(*Detector)
}

func runFrames(t *testing.T, ctx context.Context, detector *Detector, frames [][]float32) []float64 {
	t.Helper()
	probs := make([]float64, 0, len(frames))
	for _, frame := range frames {
		prob, err := detector.ProcessFrame(ctx, frame)
		require.NoError(t, err)
		probs = append(probs, prob)
	}
	return probs
}

func speechFrames(t *testing.T) [][]float32 {
	t.Helper()
	// Fixture: first 2.0 s of tests/data/test.wav from snakers4/silero-vad
	// tag v6.3 (MIT license), 16 kHz mono PCM16.
	clip, err := audio.DecodeWAV(mustReadFile(t, filepath.Join("testdata", "speech.wav")))
	require.NoError(t, err)
	require.Equal(t, SampleRate, clip.SampleRate)

	frames := make([][]float32, 0, len(clip.Samples)/FrameSize)
	for offset := 0; offset+FrameSize <= len(clip.Samples); offset += FrameSize {
		frames = append(frames, clip.Samples[offset:offset+FrameSize])
	}
	require.NotEmpty(t, frames)
	return frames
}

func noiseFrames(amplitude float64, count, seed uint64) func(int) []float32 {
	random := rand.New(rand.NewPCG(seed, seed+1))
	frames := make([][]float32, count)
	for i := range frames {
		frame := make([]float32, FrameSize)
		for j := range frame {
			frame[j] = float32((random.Float64()*2 - 1) * amplitude)
		}
		frames[i] = frame
	}
	return func(i int) []float32 { return frames[i] }
}

func cancelledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

func findRepoFile(t *testing.T, relative string) string {
	t.Helper()
	if path, ok := findUpFrom(filepath.Dir(callerFile()), filepath.FromSlash(relative)); ok {
		return path
	}
	if wd, err := os.Getwd(); err == nil {
		if path, ok := findUpFrom(wd, filepath.FromSlash(relative)); ok {
			return path
		}
	}
	t.Fatalf("%s not found", relative)
	return ""
}

func findRuntimeLibrary() (string, bool) {
	if path := strings.TrimSpace(os.Getenv(EnvironmentPathEnv)); path != "" {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, true
		}
		return "", false
	}
	roots := []string{filepath.Dir(callerFile())}
	if wd, err := os.Getwd(); err == nil {
		roots = append(roots, wd)
	}
	for _, relative := range []string{
		filepath.Join("third_party", "onnxruntime", "win-x64", defaultLibraryName()),
		defaultLibraryName(),
	} {
		for _, root := range roots {
			if path, ok := findUpFrom(root, relative); ok {
				return path, true
			}
		}
	}
	return "", false
}

func findUpFrom(dir, relative string) (string, bool) {
	current := dir
	for range maxSearchDepth {
		candidate := filepath.Join(current, relative)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, true
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return "", false
}

func callerFile() string {
	_, file, _, _ := runtime.Caller(0)
	return file
}
