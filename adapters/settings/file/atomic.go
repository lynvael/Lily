package file

import (
	"fmt"

	"github.com/lynvael/Lily/internal/platform/atomicfile"
)

// writeFileAtomic writes through the shared helper with the settings/file error prefix.
func writeFileAtomic(path string, data []byte) error {
	if err := atomicfile.Write(path, data); err != nil {
		return fmt.Errorf("settings/file: %w", err)
	}
	return nil
}
