package lily

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	vadModelSize   = 2204103
	vadModelSHA256 = "f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31"
)

func TestVADModelEmbeddedAndCommittedChecksum(t *testing.T) {
	require.Len(t, VADModel, vadModelSize)
	embeddedHash := sha256.Sum256(VADModel)
	require.Equal(t, vadModelSHA256, hex.EncodeToString(embeddedHash[:]))

	// The committed model is resolved relative to the repository root, which is
	// the package directory when `go test .` runs.
	filePath := filepath.Join("assets", "models", "silero_vad.onnx")
	fileData, err := os.ReadFile(filePath)
	require.NoError(t, err)
	require.Len(t, fileData, vadModelSize)
	fileHash := sha256.Sum256(fileData)
	require.Equal(t, vadModelSHA256, hex.EncodeToString(fileHash[:]))
	require.True(t, bytes.Equal(VADModel, fileData))
}
