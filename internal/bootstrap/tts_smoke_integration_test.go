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
			integrationRedactSecrets(cfg, cfg.path),
		)
	}
	registries := newIntegrationRegistries(t)
	deps := integrationBuildDeps(t, cfg)

	for index, profile := range profiles {
		profile := profile
		t.Run(integrationProfileSubtestName(index), func(t *testing.T) {
			oneShotCtx, cancelOneShot := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancelOneShot()
			synth, err := registries.tts.Build(oneShotCtx, profile, deps)
			if err != nil {
				t.Fatalf(
					"build tts profile %q: %s",
					integrationRedactSecrets(cfg, string(profile.ID)),
					integrationSafeError(cfg, err),
				)
			}
			t.Cleanup(func() {
				if err := synth.Close(); err != nil {
					t.Errorf("integration: close synthesizer: %s", integrationSafeError(cfg, err))
				}
			})

			request := voiceports.SynthesizeRequest{Text: "Hello from Lily."}
			clip, err := synth.Synthesize(oneShotCtx, request)
			if err != nil {
				t.Fatal(integrationSafeFailure(cfg, "tts smoke: one-shot synthesis failed", err))
			}
			if len(clip.Samples) == 0 {
				t.Fatal("tts smoke: one-shot audio has no samples")
			}
			if clip.SampleRate <= 0 {
				t.Fatal("tts smoke: one-shot audio sample rate must be positive")
			}

			if !integrationTTSUsesPCM(t, profile) {
				return
			}
			streaming, ok := synth.(voiceports.StreamingSynthesizer)
			if !ok {
				t.Fatal("tts smoke: omnivoice pcm profile does not implement StreamingSynthesizer")
			}

			streamCtx, cancelStream := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancelStream()
			stream, err := streaming.SynthesizeStream(streamCtx, request)
			if err != nil {
				t.Fatal(integrationSafeFailure(cfg, "tts smoke: open synthesis stream failed", err))
			}
			if stream == nil {
				t.Fatal("tts smoke: synthesis stream is nil")
			}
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
					t.Fatal(integrationSafeFailure(cfg, "tts smoke: stream receive failed", recvErr))
				}
				if len(chunk.Samples) == 0 {
					continue
				}
				chunks++
				samples += len(chunk.Samples)
				if chunk.SampleRate <= 0 {
					t.Fatal("tts smoke: streamed chunk sample rate must be positive")
				}
			}
			if !finished {
				t.Fatal("tts smoke: synthesis stream did not reach a clean EOF")
			}
			if chunks < 1 {
				t.Fatal("tts smoke: streaming yielded no chunks")
			}
			if samples <= 0 {
				t.Fatal("tts smoke: streaming yielded no audio samples")
			}
			if err := stream.Close(); err != nil {
				t.Fatal(integrationSafeFailure(cfg, "tts smoke: close synthesis stream failed", err))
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
	if err := json.Unmarshal(profile.Params, &params); err != nil {
		t.Fatal("tts profile params are not a valid JSON object")
	}
	format := strings.ToLower(strings.TrimSpace(params.ResponseFormat))
	return format == "" || format == "pcm"
}
