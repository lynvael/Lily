// Package lily embeds the built frontend for desktop distribution.
// The embed directive must live at the repository root because Go does not
// allow embedding files from parent directories.
package lily

import "embed"

//go:embed all:frontend/dist
var Assets embed.FS
