//go:build integration

package bootstrap

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

func TestSTTSmokeIntegration(t *testing.T) {
	cfg := loadIntegrationConfig(t)
	profiles := cfg.profilesOf(engines.EngineSTT)
	if len(profiles) == 0 {
		t.Skipf(
			"integration config %s has no stt profile: add a configured stt profile "+
				"(see integration.example.json)",
			cfg.path,
		)
	}
	samples := cfg.requireSpeechSamples(t, 16000)
	registries := newIntegrationRegistries(t)
	deps := integrationBuildDeps(t, cfg)

	for _, profile := range profiles {
		profile := profile
		t.Run(string(profile.ID), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			transcriber, err := registries.stt.Build(ctx, profile, deps)
			if err != nil {
				t.Fatalf("build stt profile %q: %s", profile.ID, integrationSafeError(cfg, err))
			}
			t.Cleanup(func() {
				if err := transcriber.Close(); err != nil {
					t.Errorf("integration: close transcriber: %s", integrationSafeError(cfg, err))
				}
			})

			transcript, err := transcriber.Transcribe(ctx, voiceports.TranscribeRequest{
				Audio: voiceports.AudioSegment{Samples: samples, SampleRate: 16000},
			})
			if err != nil {
				t.Fatalf("transcribe speech fixture: %s", integrationSafeError(cfg, err))
			}
			require.NotEmpty(t, strings.TrimSpace(transcript.Text), "non-empty transcript")
		})
	}
}
