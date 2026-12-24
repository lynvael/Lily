package domain

import (
	"fmt"
	"time"
)

// UsageKind classifies a metered call recorded for a reply step.
type UsageKind string

const (
	UsageKindLLM  UsageKind = "llm"
	UsageKindTool UsageKind = "tool"
)

// UsageOutcome is the result of a metered call.
type UsageOutcome string

const (
	UsageOutcomeOK        UsageOutcome = "ok"
	UsageOutcomeFailed    UsageOutcome = "failed"
	UsageOutcomeCancelled UsageOutcome = "cancelled"
)

// Usage is provider-reported token accounting for one or more model steps.
type Usage struct {
	PromptTokens       int
	CompletionTokens   int
	TotalTokens        int
	CachedPromptTokens int // subset of prompt; 0 = not reported
	CacheWriteTokens   int // 0 = not reported
	ReasoningTokens    int // subset of completion; 0 = not reported
}

// ReplyStepKind classifies one recorded step of an assistant reply.
type ReplyStepKind string

const (
	StepModel ReplyStepKind = "model"
	StepTool  ReplyStepKind = "tool"
)

// ReplyStep is one measured model or tool step in execution order.
type ReplyStep struct {
	Kind         ReplyStepKind
	Tool         string // set for StepTool
	Failed       bool
	Duration     time.Duration
	FirstOutput  time.Duration // StepModel: time to first output; 0 = not measured
	Usage        Usage
	UsageKnown   bool
	FinishReason string
}

// ReplyStats is the per-reply measurement snapshot. Missing usage is expressed
// by UsageKnown=false / a missing step, never by estimated tokens.
type ReplyStats struct {
	Model   string // display model name snapshot
	Profile string // LLM profile id snapshot
	Window  int    // context window captured at request time; 0 = unknown
	Steps   []ReplyStep
}

// ToolCallSummary aggregates tool steps by tool name.
type ToolCallSummary struct {
	Name   string
	Count  int
	Failed int
	Total  time.Duration
}

// NewReplyStats validates and copies the steps into a reply stats snapshot.
func NewReplyStats(model, profile string, window int, steps []ReplyStep) (*ReplyStats, error) {
	stats := &ReplyStats{
		Model:   model,
		Profile: profile,
		Window:  window,
		Steps:   cloneReplySteps(steps),
	}
	if err := stats.Validate(); err != nil {
		return nil, err
	}
	return stats, nil
}

// ValidateReplyStats validates optional stats; nil is allowed (unknown).
func ValidateReplyStats(stats *ReplyStats) error {
	if stats == nil {
		return nil
	}
	return stats.Validate()
}

// Validate checks the stats invariants.
func (s *ReplyStats) Validate() error {
	if s == nil {
		return fmt.Errorf("%w: nil stats", ErrInvalidReplyStats)
	}
	if s.Window < 0 {
		return fmt.Errorf("%w: context window %d must be >= 0", ErrInvalidReplyStats, s.Window)
	}
	if len(s.Steps) == 0 {
		return fmt.Errorf("%w: at least one step is required", ErrInvalidReplyStats)
	}
	for i, step := range s.Steps {
		if err := step.Validate(); err != nil {
			return fmt.Errorf("step %d: %w", i, err)
		}
	}
	return nil
}

// Validate checks one reply step.
func (s ReplyStep) Validate() error {
	switch s.Kind {
	case StepModel:
		if s.Duration <= 0 {
			return fmt.Errorf("%w: model step duration must be > 0", ErrInvalidReplyStats)
		}
	case StepTool:
		if s.Tool == "" {
			return fmt.Errorf("%w: tool step requires a tool name", ErrInvalidReplyStats)
		}
		if s.Duration < 0 {
			return fmt.Errorf("%w: tool step duration must be >= 0", ErrInvalidReplyStats)
		}
	default:
		return fmt.Errorf("%w: unknown step kind %q", ErrInvalidReplyStats, s.Kind)
	}
	if s.Duration < 0 {
		return fmt.Errorf("%w: duration must be >= 0", ErrInvalidReplyStats)
	}
	if s.FirstOutput < 0 || s.FirstOutput > s.Duration {
		return fmt.Errorf(
			"%w: time to first output %s must be within [0, duration %s]",
			ErrInvalidReplyStats,
			s.FirstOutput,
			s.Duration,
		)
	}
	if err := s.Usage.Validate(); err != nil {
		return err
	}
	return nil
}

// Validate checks token counts are non-negative.
func (u Usage) Validate() error {
	if u.PromptTokens < 0 || u.CompletionTokens < 0 || u.TotalTokens < 0 ||
		u.CachedPromptTokens < 0 || u.CacheWriteTokens < 0 || u.ReasoningTokens < 0 {
		return fmt.Errorf("%w: token counts must be >= 0", ErrInvalidReplyStats)
	}
	return nil
}

// Totals sums reported token usage over model steps. The bool is true when
// at least one model step reported usage.
func (s *ReplyStats) Totals() (Usage, bool) {
	if s == nil {
		return Usage{}, false
	}
	var total Usage
	known := false
	for _, step := range s.Steps {
		if step.Kind != StepModel || !step.UsageKnown {
			continue
		}
		known = true
		total.PromptTokens += step.Usage.PromptTokens
		total.CompletionTokens += step.Usage.CompletionTokens
		total.CachedPromptTokens += step.Usage.CachedPromptTokens
		total.CacheWriteTokens += step.Usage.CacheWriteTokens
		total.ReasoningTokens += step.Usage.ReasoningTokens
	}
	total.TotalTokens = total.PromptTokens + total.CompletionTokens
	return total, known
}

// ModelTime sums wall durations of model steps.
func (s *ReplyStats) ModelTime() time.Duration {
	if s == nil {
		return 0
	}
	var total time.Duration
	for _, step := range s.Steps {
		if step.Kind == StepModel {
			total += step.Duration
		}
	}
	return total
}

// ToolTime sums wall durations of tool steps.
func (s *ReplyStats) ToolTime() time.Duration {
	if s == nil {
		return 0
	}
	var total time.Duration
	for _, step := range s.Steps {
		if step.Kind == StepTool {
			total += step.Duration
		}
	}
	return total
}

// DecodeTime sums the decode window (duration minus time to first output) of
// model steps that produced output tokens.
func (s *ReplyStats) DecodeTime() time.Duration {
	if s == nil {
		return 0
	}
	var total time.Duration
	for _, step := range s.Steps {
		if step.Kind != StepModel || !step.UsageKnown || step.Usage.CompletionTokens <= 0 {
			continue
		}
		decode := step.Duration - step.FirstOutput
		if decode < 0 {
			decode = 0
		}
		total += decode
	}
	return total
}

// DecodeTokensPerSec returns weighted output tokens per decode second.
func (s *ReplyStats) DecodeTokensPerSec() (float64, bool) {
	if s == nil {
		return 0, false
	}
	var tokens int
	var decode time.Duration
	for _, step := range s.Steps {
		if step.Kind != StepModel || !step.UsageKnown || step.Usage.CompletionTokens <= 0 {
			continue
		}
		window := step.Duration - step.FirstOutput
		if window <= 0 {
			continue
		}
		tokens += step.Usage.CompletionTokens
		decode += window
	}
	if tokens <= 0 || decode <= 0 {
		return 0, false
	}
	return float64(tokens) / decode.Seconds(), true
}

// TTFT returns the first model step's time to first output.
func (s *ReplyStats) TTFT() (time.Duration, bool) {
	if s == nil {
		return 0, false
	}
	for _, step := range s.Steps {
		if step.Kind != StepModel {
			continue
		}
		if step.FirstOutput <= 0 {
			return 0, false
		}
		return step.FirstOutput, true
	}
	return 0, false
}

// ToolCalls aggregates tool steps by tool name in first-seen order.
func (s *ReplyStats) ToolCalls() []ToolCallSummary {
	if s == nil {
		return []ToolCallSummary{}
	}
	out := make([]ToolCallSummary, 0)
	index := make(map[string]int)
	for _, step := range s.Steps {
		if step.Kind != StepTool {
			continue
		}
		i, ok := index[step.Tool]
		if !ok {
			i = len(out)
			index[step.Tool] = i
			out = append(out, ToolCallSummary{Name: step.Tool})
		}
		out[i].Count++
		if step.Failed {
			out[i].Failed++
		}
		out[i].Total += step.Duration
	}
	return out
}

// LastStepTokens returns the last model step's prompt and completion tokens.
func (s *ReplyStats) LastStepTokens() (prompt, completion int, ok bool) {
	if s == nil {
		return 0, 0, false
	}
	for i := len(s.Steps) - 1; i >= 0; i-- {
		step := s.Steps[i]
		if step.Kind != StepModel {
			continue
		}
		if !step.UsageKnown {
			return 0, 0, false
		}
		return step.Usage.PromptTokens, step.Usage.CompletionTokens, true
	}
	return 0, 0, false
}

func cloneReplyStats(stats *ReplyStats) *ReplyStats {
	if stats == nil {
		return nil
	}
	cloned := *stats
	cloned.Steps = cloneReplySteps(stats.Steps)
	return &cloned
}

func cloneReplySteps(steps []ReplyStep) []ReplyStep {
	if len(steps) == 0 {
		return nil
	}
	out := make([]ReplyStep, len(steps))
	copy(out, steps)
	return out
}
