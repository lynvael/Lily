// Package enginecatalog adapts the registered engine registries to the
// settings engine catalog port.
package enginecatalog

import (
	"context"
	"fmt"

	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// Catalog lists and validates profiles against the registered engines.
type Catalog struct {
	llm      *engines.Registry[convports.ChatModel]
	stt      *engines.Registry[voiceports.Transcriber]
	tts      *engines.Registry[voiceports.Synthesizer]
	decision *engines.Registry[lilyports.DecisionModel]
}

var _ settingsports.EngineCatalog = (*Catalog)(nil)

// New creates the engine catalog over the four engine registries.
func New(
	llm *engines.Registry[convports.ChatModel],
	stt *engines.Registry[voiceports.Transcriber],
	tts *engines.Registry[voiceports.Synthesizer],
	decision *engines.Registry[lilyports.DecisionModel],
) *Catalog {
	return &Catalog{llm: llm, stt: stt, tts: tts, decision: decision}
}

func (c *Catalog) List(
	_ context.Context,
	kind engines.EngineType,
) ([]engines.Descriptor, error) {
	switch kind {
	case engines.EngineLLM:
		return c.llm.List(), nil
	case engines.EngineSTT:
		return c.stt.List(), nil
	case engines.EngineTTS:
		return c.tts.List(), nil
	case engines.EngineDecision:
		return c.decision.List(), nil
	default:
		return nil, fmt.Errorf("%w: %q", engines.ErrKindMismatch, kind)
	}
}

func (c *Catalog) ValidateProfile(_ context.Context, p engines.Profile) error {
	switch p.Type {
	case engines.EngineLLM:
		return c.llm.ValidateProfile(p)
	case engines.EngineSTT:
		return c.stt.ValidateProfile(p)
	case engines.EngineTTS:
		return c.tts.ValidateProfile(p)
	case engines.EngineDecision:
		return c.decision.ValidateProfile(p)
	default:
		return p.Type.Validate()
	}
}
