package app

import (
	"context"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
)

// replyMeter accumulates reply steps and usage entries for one generation.
type replyMeter struct {
	steps   []domain.ReplyStep
	entries []ports.UsageEntry
}

func (m *replyMeter) recordModelStep(ctx context.Context, result roundResult, failed bool) {
	m.steps = append(m.steps, domain.ReplyStep{
		Kind:         domain.StepModel,
		Failed:       failed,
		Duration:     result.duration,
		FirstOutput:  result.firstOutput,
		Usage:        usageFromPorts(result.usage),
		UsageKnown:   result.usageKnown,
		FinishReason: string(result.finishReason),
	})
	m.entries = append(m.entries, ports.UsageEntry{
		Kind:        domain.UsageKindLLM,
		Outcome:     modelStepOutcome(failed, ctx),
		Duration:    result.duration,
		TTFT:        result.firstOutput,
		Tokens:      result.usage,
		TokensKnown: result.usageKnown,
	})
}

func (m *replyMeter) recordToolStep(ctx context.Context, call ports.ToolCall, exec toolExec) {
	m.steps = append(m.steps, domain.ReplyStep{
		Kind:     domain.StepTool,
		Tool:     call.Name,
		Failed:   exec.failed,
		Duration: exec.duration,
	})
	m.entries = append(m.entries, ports.UsageEntry{
		Kind:     domain.UsageKindTool,
		Tool:     call.Name,
		Outcome:  toolStepOutcome(exec.failed, ctx),
		Duration: exec.duration,
	})
}

func (s *Service) buildReplyStats(
	conv *domain.Conversation,
	modelName string,
	profileID engines.ProfileID,
	window int,
	steps []domain.ReplyStep,
) *domain.ReplyStats {
	if len(steps) == 0 {
		return nil
	}
	stats, err := domain.NewReplyStats(modelName, string(profileID), window, steps)
	if err != nil {
		s.logger.Warn("conversation: invalid reply stats", "conversation", string(conv.ID()), "error", err)
		return nil
	}
	return stats
}

func usageFromPorts(usage ports.TokenUsage) domain.Usage {
	return domain.Usage{
		PromptTokens:       usage.PromptTokens,
		CompletionTokens:   usage.CompletionTokens,
		TotalTokens:        usage.PromptTokens + usage.CompletionTokens,
		CachedPromptTokens: usage.CachedPromptTokens,
		CacheWriteTokens:   usage.CacheWriteTokens,
		ReasoningTokens:    usage.ReasoningTokens,
	}
}

func modelStepOutcome(failed bool, ctx context.Context) domain.UsageOutcome {
	if !failed {
		return domain.UsageOutcomeOK
	}
	if ctx.Err() != nil {
		return domain.UsageOutcomeCancelled
	}
	return domain.UsageOutcomeFailed
}

func toolStepOutcome(failed bool, ctx context.Context) domain.UsageOutcome {
	if ctx.Err() != nil {
		return domain.UsageOutcomeCancelled
	}
	if failed {
		return domain.UsageOutcomeFailed
	}
	return domain.UsageOutcomeOK
}
