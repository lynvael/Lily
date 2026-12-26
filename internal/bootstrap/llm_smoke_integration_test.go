//go:build integration

package bootstrap

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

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
		t.Fatalf("build llm profile %q: %s", profile.ID, integrationSafeError(cfg, err))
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
		t.Fatalf("open llm stream: %s", integrationSafeError(cfg, err))
	}
	t.Cleanup(func() { _ = stream.Close() })

	var (
		text         strings.Builder
		usage        *convports.TokenUsage
		finishReason convports.FinishReason
		finished     bool
	)
	for {
		chunk, recvErr := stream.Recv()
		if recvErr != nil {
			if errors.Is(recvErr, io.EOF) {
				finished = true
				break
			}
			t.Fatalf("llm stream must end with a clean EOF: %s", integrationSafeError(cfg, recvErr))
		}
		if chunk.FinishReason == convports.FinishError {
			t.Fatal("llm stream reported an error finish reason")
		}
		if chunk.FinishReason != "" {
			finishReason = chunk.FinishReason
		}
		text.WriteString(chunk.TextDelta)
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
	}
	require.True(t, finished, "llm stream must reach a clean terminal EOF")
	require.NotEqual(t, convports.FinishError, finishReason, "llm stream must not report an error finish")
	if err := stream.Close(); err != nil {
		t.Fatalf("close llm stream: %s", integrationSafeError(cfg, err))
	}
	require.NotEmpty(t, strings.TrimSpace(text.String()), "streamed reply text")
	if usage != nil {
		require.Positive(t, usage.TotalTokens, "reported token usage must be positive")
	}
}
