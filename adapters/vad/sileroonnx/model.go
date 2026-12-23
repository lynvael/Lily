//go:build cgo

package sileroonnx

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	lily "github.com/lynvael/Lily"
)

const (
	// ModelPathEnv overrides the Silero VAD model path.
	ModelPathEnv = "LILY_VAD_MODEL_PATH"

	// ModelSize is the pinned size of the supported silero_vad.onnx (v6.3).
	ModelSize = 2204103
	// ModelSHA256 is the pinned checksum of the supported silero_vad.onnx.
	ModelSHA256 = "f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31"

	modelRelativePath  = "assets/models/silero_vad.onnx"
	modelCacheDirName  = "Lily"
	modelCacheFileName = "silero_vad.onnx"
	maxSearchDepth     = 8
)

var (
	// ErrModelNotFound is returned when no model file can be located.
	ErrModelNotFound = errors.New("silero vad: model not found")
	// ErrModelMismatch is returned when the model size or checksum differs
	// from the pinned values.
	ErrModelMismatch = errors.New("silero vad: model mismatch")

	// userCacheDir is a seam for tests; it mirrors os.UserCacheDir.
	userCacheDir = os.UserCacheDir

	modelMaterializeMu sync.Mutex
)

// resolveModelPath follows the documented order: explicit override, environment
// override, repository/binary-relative file, and finally the embedded copy
// materialized to a disk cache. Every source is verified against the pinned
// size and checksum.
func resolveModelPath(explicit string) (string, error) {
	for _, specified := range []string{strings.TrimSpace(explicit), strings.TrimSpace(os.Getenv(ModelPathEnv))} {
		if specified == "" {
			continue
		}
		if err := verifyModel(specified); err != nil {
			return "", err
		}
		return specified, nil
	}

	var roots []string
	if wd, err := os.Getwd(); err == nil {
		roots = append(roots, wd)
	}
	if exe, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Dir(exe))
	}
	for _, root := range roots {
		if path, ok := findModelUp(root); ok {
			if err := verifyModel(path); err != nil {
				return "", err
			}
			return path, nil
		}
	}
	return materializeEmbeddedModel()
}

func findModelUp(dir string) (string, bool) {
	current := dir
	for range maxSearchDepth {
		candidate := filepath.Join(current, filepath.FromSlash(modelRelativePath))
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

func verifyModel(path string) error {
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrModelNotFound, path)
		}
		return fmt.Errorf("silero vad: open model %s: %w", path, err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("silero vad: stat model %s: %w", path, err)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fmt.Errorf("silero vad: read model %s: %w", path, err)
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if info.Size() != ModelSize || digest != ModelSHA256 {
		return fmt.Errorf(
			"%w: %s has %d bytes, sha256 %s (want %d bytes, sha256 %s)",
			ErrModelMismatch,
			path,
			info.Size(),
			digest,
			ModelSize,
			ModelSHA256,
		)
	}
	return nil
}

func verifyModelBytes(data []byte) error {
	digest := sha256.Sum256(data)
	got := hex.EncodeToString(digest[:])
	if len(data) != ModelSize || got != ModelSHA256 {
		return fmt.Errorf(
			"%w: embedded model has %d bytes, sha256 %s (want %d bytes, sha256 %s)",
			ErrModelMismatch,
			len(data),
			got,
			ModelSize,
			ModelSHA256,
		)
	}
	return nil
}

// materializeEmbeddedModel writes the embedded model to a per-user cache file
// and returns its path. An existing cache file with the pinned checksum is
// reused; otherwise the file is written via a temp file and rename and then
// verified before use. Calls are serialized so concurrent callers cannot
// remove or race each other's cache file.
func materializeEmbeddedModel() (string, error) {
	modelMaterializeMu.Lock()
	defer modelMaterializeMu.Unlock()

	if err := verifyModelBytes(lily.VADModel); err != nil {
		return "", fmt.Errorf("silero vad: embedded model: %w", err)
	}

	dir := cacheModelDir()
	path := filepath.Join(dir, modelCacheFileName)
	switch err := verifyModel(path); {
	case err == nil:
		return path, nil
	case !errors.Is(err, ErrModelNotFound) && !errors.Is(err, ErrModelMismatch):
		return "", err
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("silero vad: create model cache dir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "silero_vad-*.onnx.tmp")
	if err != nil {
		return "", fmt.Errorf("silero vad: create temp model file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(lily.VADModel); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", fmt.Errorf("silero vad: write embedded model to %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", fmt.Errorf("silero vad: close embedded model temp file %s: %w", tmpName, err)
	}

	replaceErr := replaceModelFile(tmpName, path)
	_ = os.Remove(tmpName)
	if replaceErr != nil {
		return "", replaceErr
	}
	if err := verifyModel(path); err != nil {
		return "", fmt.Errorf("silero vad: verify materialized model %s: %w", path, err)
	}
	return path, nil
}

// replaceModelFile moves tmpName to path, reusing a valid cache file if one
// appeared concurrently. Windows cannot rename over an existing file, so a
// stale invalid file is removed and the rename is retried once.
func replaceModelFile(tmpName, path string) error {
	renameErr := os.Rename(tmpName, path)
	if renameErr == nil {
		return nil
	}
	if err := verifyModel(path); err == nil {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("silero vad: replace model cache %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		if verifyErr := verifyModel(path); verifyErr == nil {
			return nil
		}
		return fmt.Errorf("silero vad: write embedded model to %s: %w", path, err)
	}
	return nil
}

func cacheModelDir() string {
	if dir, err := userCacheDir(); err == nil && strings.TrimSpace(dir) != "" {
		return filepath.Join(dir, modelCacheDirName)
	}
	return filepath.Join(os.TempDir(), modelCacheDirName)
}
