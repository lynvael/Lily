package ports

import (
	"context"
	"encoding/json"

	"github.com/lynvael/Lily/internal/engines"
)

const (
	DecisionKey         = "interruption_decision"
	DecisionKeyYield    = "yield"
	DecisionKeyContinue = "continue"
	DecisionKeyRetort   = "retort"
	DecisionKeySilence  = "silence"
)

// InterruptionSettings is the settings snapshot for one barge-in attempt.
type InterruptionSettings struct {
	DecisionProfileID    engines.ProfileID
	DecisionInstructions string
	MainSystemPrompt     string
	RetortPrompt         string
}

// InterruptionSettingsProvider snapshots interruption settings at speech onset.
type InterruptionSettingsProvider interface {
	InterruptionSettings(ctx context.Context) (InterruptionSettings, error)
}

// DialogueMessage is one raw dialogue message read by Lily.
type DialogueMessage struct {
	Role string
	Text string
}

// History reads the last limit raw messages for interruption context using a
// SQL tail query.
type History interface {
	Messages(ctx context.Context, limit int) ([]DialogueMessage, error)
}

// DecisionQuestion is one choice question sent to a decision model.
type DecisionQuestion struct {
	Key     string
	Prompt  string
	Options []string
}

// DecisionRequest carries the model state object and one question.
type DecisionRequest struct {
	State    json.RawMessage
	Question DecisionQuestion
}

// DecisionTokenUsage reports token accounting of one decision model call.
type DecisionTokenUsage struct {
	PromptTokens       int
	CompletionTokens   int
	TotalTokens        int
	CachedPromptTokens int
	CacheWriteTokens   int
	ReasoningTokens    int
}

// DecisionAnswerSnapshot is the parsed provider answer of one decision call.
type DecisionAnswerSnapshot struct {
	QuestionKey   string
	Choice        string
	Confidence    *float64
	Threshold     *float64
	Probabilities map[string]float64
	Refusal       string
	ResponseID    string
	Model         string
	Provider      string
	RawResponse   json.RawMessage
}

// DecisionResult is the model answer for the question. Threshold is returned
// for Lily's confidence comparison; Answer stays non-nil whenever a body was
// read and parsed, including partial or invalid answers.
type DecisionResult struct {
	Key           string
	Choice        string
	Confidence    float64
	Threshold     float64
	Probabilities map[string]float64
	Usage         *DecisionTokenUsage
	Answer        *DecisionAnswerSnapshot
}

// DecisionModel answers one decision question per call. Implementations must
// be safe for concurrent calls after construction.
type DecisionModel interface {
	Decide(ctx context.Context, req DecisionRequest) (DecisionResult, error)
	Close() error
}

// ContextWindowReporter is an optional DecisionModel extension that reports
// the model's input context window in tokens.
type ContextWindowReporter interface {
	ContextWindowTokens() int
}

// DecisionModelFactory builds a decision model for a decision profile. The
// caller owns the instance and closes it after the call completes.
type DecisionModelFactory interface {
	Build(ctx context.Context, profileID engines.ProfileID) (DecisionModel, error)
}
