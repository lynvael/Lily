// Package lily embeds the built frontend for desktop distribution and the
// pinned Silero VAD model.
// The embed directives must live at the repository root because Go does not
// allow embedding files from parent directories.
package lily

import "embed"

//go:embed all:frontend/dist
var Assets embed.FS

//go:embed assets/models/silero_vad.onnx
var VADModel []byte
