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

var envMu sync.Mutex

// Initialize loads the ONNX Runtime shared library and initializes the
// process-wide environment. libraryPath may be empty, in which case
// LILY_ONNXRUNTIME_PATH is used, falling back to onnxruntime.dll next to the
// executable. Calling it when the environment is already initialized is a
// no-op.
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
	if path := strings.TrimSpace(libraryPath); path != "" {
		return existingFile(path, ErrLibraryNotFound)
	}
	if path := strings.TrimSpace(os.Getenv(EnvironmentPathEnv)); path != "" {
		return existingFile(path, ErrLibraryNotFound)
	}
	defaultName := defaultLibraryName()
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), defaultName)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	if info, err := os.Stat(defaultName); err == nil && !info.IsDir() {
		return defaultName, nil
	}
	return "", fmt.Errorf(
		"%w: set %s to the %s file or place it next to the executable",
		ErrLibraryNotFound,
		EnvironmentPathEnv,
		defaultName,
	)
}

func existingFile(path string, sentinel error) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("%w: %s", sentinel, path)
		}
		return "", fmt.Errorf("silero vad: stat %s: %w", path, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%w: %s is a directory", sentinel, path)
	}
	return path, nil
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
