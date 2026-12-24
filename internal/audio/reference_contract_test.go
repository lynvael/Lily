package audio_test

import (
	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/voice/ports"
)

var _ ports.RenderReference = (*audio.ReferenceRing)(nil)
