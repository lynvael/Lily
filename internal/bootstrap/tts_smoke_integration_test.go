//go:build integration

package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	ttsomnivoice "github.com/lynvael/Lily/adapters/tts/omnivoice"
	"github.com/lynvael/Lily/internal/engines"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

func TestTTSSmokeIntegration(t *testing.T) {
	cfg := loadIntegrationConfig(t)
	profiles := cfg.profilesOf(engines.EngineTTS)
	if len(profiles) == 0 {
		t.Skipf(
			"integration config %s has no tts profile: add a configured tts profile "+
				"(see integration.example.json)",
			cfg.path,
		)
	}
	registries := newIntegrationRegistries(t)
	deps := integrationBuildDeps(t, cfg)

	for _, profile := range profiles {
		profile := profile
		t.Run(string(profile.ID), func(t *testing.T) {
			oneShotCtx, cancelOneShot := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancelOneShot()
			synth, err := registries.tts.Build(oneShotCtx, profile, deps)
			if err != nil {
				t.Fatalf("build tts profile %q: %s", profile.ID, integrationSafeError(cfg, err))
			}
			t.Cleanup(func() {
				if err := synth.Close(); err != nil {
					t.Errorf("integration: close synthesizer: %s", integrationSafeError(cfg, err))
				}
			})

			request := voiceports.SynthesizeRequest{Text: "Hello from Lily."}
			clip, err := synth.Synthesize(oneShotCtx, request)
			if err != nil {
				t.Fatalf("one-shot synthesis: %s", integrationSafeError(cfg, err))
			}
			require.Positive(t, len(clip.Samples), "one-shot audio samples")
			require.Positive(t, clip.SampleRate, "one-shot sample rate")

			if !integrationTTSUsesPCM(t, profile) {
				return
			}
			streaming, ok := synth.(voiceports.StreamingSynthesizer)
			require.True(t, ok, "omnivoice pcm profile must implement StreamingSynthesizer")

			streamCtx, cancelStream := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancelStream()
			stream, err := streaming.SynthesizeStream(streamCtx, request)
			if err != nil {
				t.Fatalf("open synthesis stream: %s", integrationSafeError(cfg, err))
			}
			require.NotNil(t, stream)
			t.Cleanup(func() { _ = stream.Close() })

			var (
				chunks   int
				samples  int
				finished bool
			)
			for {
				chunk, recvErr := stream.Recv()
				if recvErr != nil {
					if errors.Is(recvErr, io.EOF) {
						finished = true
						break
					}
					t.Fatalf("synthesis stream must end cleanly: %s", integrationSafeError(cfg, recvErr))
				}
				if len(chunk.Samples) == 0 {
					continue
				}
				chunks++
				samples += len(chunk.Samples)
				require.Positive(t, chunk.SampleRate, "chunk sample rate")
			}
			require.True(t, finished, "synthesis stream must reach a clean EOF")
			require.GreaterOrEqual(t, chunks, 1, "streaming must yield at least one chunk")
			require.Positive(t, samples, "streamed audio samples")
			if err := stream.Close(); err != nil {
				t.Fatalf("close synthesis stream: %s", integrationSafeError(cfg, err))
			}
		})
	}
}

// integrationTTSUsesPCM reports whether a profile's omnivoice engine serves
// streamable PCM (the default when response_format is absent).
func integrationTTSUsesPCM(t *testing.T, profile engines.Profile) bool {
	t.Helper()
	if profile.Engine != ttsomnivoice.EngineID {
		return false
	}
	if len(bytes.TrimSpace(profile.Params)) == 0 {
		return true
	}
	var params struct {
		ResponseFormat string `json:"response_format"`
	}
	require.NoError(t, json.Unmarshal(profile.Params, &params))
	format := strings.ToLower(strings.TrimSpace(params.ResponseFormat))
	return format == "" || format == "pcm"
}
