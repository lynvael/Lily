//go:build integration

package bootstrap

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
)

func TestLLMSmokeIntegration(t *testing.T) {
	cfg := loadIntegrationConfig(t)
	profile := cfg.requireProfile(t, engines.EngineLLM)
	registries := newIntegrationRegistries(t)
	deps := integrationBuildDeps(t, cfg)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	chat, err := registries.llm.Build(ctx, profile, deps)
	if err != nil {
		t.Fatalf(
			"build llm profile %q: %s",
			integrationRedactSecrets(cfg, string(profile.ID)),
			integrationSafeError(cfg, err),
		)
	}
	t.Cleanup(func() {
		if err := chat.Close(); err != nil {
			t.Errorf("integration: close llm model: %s", integrationSafeError(cfg, err))
		}
	})

	stream, err := chat.Stream(ctx, convports.ChatRequest{
		SystemPrompt: "You are a terse assistant.",
		Messages: []convports.ChatMessage{{
			Role:    convdomain.RoleUser,
			Content: "Reply with one short word.",
		}},
		Params: convdomain.DefaultGenerationParams(),
	})
	if err != nil {
		t.Fatal(integrationSafeFailure(cfg, "llm smoke: open stream failed", err))
	}
	t.Cleanup(func() { _ = stream.Close() })

	var (
		text     strings.Builder
		usage    *convports.TokenUsage
		finished bool
	)
	for {
		chunk, recvErr := stream.Recv()
		if recvErr != nil {
			if errors.Is(recvErr, io.EOF) {
				finished = true
				break
			}
			t.Fatal(integrationSafeFailure(cfg, "llm smoke: stream receive failed", recvErr))
		}
		if chunk.FinishReason == convports.FinishError {
			t.Fatal("llm stream reported an error finish reason")
		}
		text.WriteString(chunk.TextDelta)
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
	}
	if !finished {
		t.Fatal("llm smoke: stream did not reach a clean terminal EOF")
	}
	if err := stream.Close(); err != nil {
		t.Fatal(integrationSafeFailure(cfg, "llm smoke: close stream failed", err))
	}
	if strings.TrimSpace(text.String()) == "" {
		t.Fatal("llm smoke: streamed reply text is empty")
	}
	if usage != nil && usage.TotalTokens <= 0 {
		t.Fatal("llm smoke: reported token usage total must be positive")
	}
}
