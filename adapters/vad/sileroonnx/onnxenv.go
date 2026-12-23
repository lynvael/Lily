//go:build cgo

// Package sileroonnx implements the voice VoiceActivityDetector port on
// Silero VAD via ONNX Runtime (cgo).
package sileroonnx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
)

// EnvironmentPathEnv is the environment variable holding the path to the
// ONNX Runtime shared library file (onnxruntime.dll on Windows).
const EnvironmentPathEnv = "LILY_ONNXRUNTIME_PATH"

var (
	// ErrLibraryNotFound is returned when the ONNX Runtime shared library
	// file cannot be located.
	ErrLibraryNotFound = errors.New("silero vad: onnxruntime library not found")
)

var (
	envMu sync.Mutex

	// executablePath is a seam for tests; it mirrors os.Executable.
	executablePath = os.Executable
)

// Initialize loads the ONNX Runtime shared library and initializes the
// process-wide environment. libraryPath may be empty, in which case
// LILY_ONNXRUNTIME_PATH is used, falling back to onnxruntime.dll next to the
// executable. The working directory is never searched. Calling it when the
// environment is already initialized is a no-op.
func Initialize(libraryPath string) error {
	envMu.Lock()
	defer envMu.Unlock()

	if ort.IsInitialized() {
		return nil
	}
	path, err := resolveLibraryPath(libraryPath)
	if err != nil {
		return err
	}
	ort.SetSharedLibraryPath(path)
	if err := ort.InitializeEnvironment(); err != nil {
		return fmt.Errorf("silero vad: initialize onnxruntime (%s): %w", path, err)
	}
	return nil
}

// CloseEnvironment destroys the process-wide ONNX Runtime environment.
// Calling it when the environment is not initialized is a no-op.
func CloseEnvironment() error {
	envMu.Lock()
	defer envMu.Unlock()

	if !ort.IsInitialized() {
		return nil
	}
	if err := ort.DestroyEnvironment(); err != nil {
		return fmt.Errorf("silero vad: destroy onnxruntime environment: %w", err)
	}
	return nil
}

func resolveLibraryPath(libraryPath string) (string, error) {
	for _, candidate := range []string{
		strings.TrimSpace(libraryPath),
		strings.TrimSpace(os.Getenv(EnvironmentPathEnv)),
	} {
		if candidate == "" {
			continue
		}
		return existingFile(candidate, ErrLibraryNotFound)
	}

	defaultName := defaultLibraryName()
	if exe, err := executablePath(); err == nil {
		if absoluteExe, absErr := filepath.Abs(exe); absErr == nil {
			candidate := filepath.Join(filepath.Dir(absoluteExe), defaultName)
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf(
		"%w: set %s to an absolute path to the %s file or place it next to the executable",
		ErrLibraryNotFound,
		EnvironmentPathEnv,
		defaultName,
	)
}

func existingFile(path string, sentinel error) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("silero vad: resolve %s: %w", path, err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("%w: %s", sentinel, absolute)
		}
		return "", fmt.Errorf("silero vad: stat %s: %w", absolute, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%w: %s is a directory", sentinel, absolute)
	}
	return absolute, nil
}

func defaultLibraryName() string {
	switch runtime.GOOS {
	case "windows":
		return "onnxruntime.dll"
	case "darwin":
		return "libonnxruntime.dylib"
	default:
		return "libonnxruntime.so"
	}
}
