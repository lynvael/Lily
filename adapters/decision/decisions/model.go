package decisions

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/voice/ports"
)

const (
	defaultThreshold     = 0.5
	defaultContextWindow = 16384
	maxResponseBytes     = 64 << 10
	questionType         = "choice"
)

type paramsDTO struct {
	ConfidenceThreshold *float64 `json:"confidence_threshold"`
	ContextWindow       *float64 `json:"context_window"`
}

type questionDTO struct {
	Type         string             `json:"type"`
	Instructions string             `json:"instructions"`
	Criteria     map[string]*string `json:"criteria"`
}

type requestDTO struct {
	Model     string                 `json:"model"`
	State     json.RawMessage        `json:"state"`
	Questions map[string]questionDTO `json:"questions"`
}

type responseDTO struct {
	ID       string               `json:"id"`
	Model    string               `json:"model"`
	Provider string               `json:"provider"`
	Answers  map[string]answerDTO `json:"answers"`
	Refusal  string               `json:"refusal"`
	Usage    json.RawMessage      `json:"usage"`
}

type answerDTO struct {
	Type          string             `json:"type"`
	Choice        string             `json:"choice"`
	Confidence    *float64           `json:"confidence"`
	Probabilities map[string]float64 `json:"probabilities"`
}

// DecisionModel is a DecisionModel over POST {endpoint}/decisions.
type DecisionModel struct {
	endpoint      string
	model         string
	secret        string
	threshold     float64
	contextWindow int
	client        *http.Client
	logger        *slog.Logger
}

var (
	_ ports.DecisionModel         = (*DecisionModel)(nil)
	_ ports.ContextWindowReporter = (*DecisionModel)(nil)
)

// NewDecisionModel is the engines.Factory[ports.DecisionModel] entry point.
func NewDecisionModel(ctx context.Context, cfg engines.BuildConfig) (ports.DecisionModel, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("decisions: build: %w", err)
	}
	if err := ValidateDecisionProfile(cfg.Profile); err != nil {
		return nil, err
	}
	threshold := defaultThreshold
	contextWindow := defaultContextWindow
	if len(bytes.TrimSpace(cfg.Profile.Params)) > 0 {
		var params paramsDTO
		if err := json.Unmarshal(cfg.Profile.Params, &params); err != nil {
			return nil, fmt.Errorf("decisions: parse params: %w", err)
		}
		if params.ConfidenceThreshold != nil {
			threshold = *params.ConfidenceThreshold
		}
		if params.ContextWindow != nil {
			contextWindow = int(*params.ContextWindow)
		}
	}
	return &DecisionModel{
		endpoint:      strings.TrimRight(strings.TrimSpace(cfg.Profile.Endpoint), "/"),
		model:         strings.TrimSpace(cfg.Profile.Model),
		secret:        cfg.Secret,
		threshold:     threshold,
		contextWindow: contextWindow,
		client:        httpx.OrDefaultClient(cfg.HTTPClient),
		logger:        httpx.OrDefaultLogger(cfg.Logger),
	}, nil
}

// Decide sends the question and maps the provider response onto the port
// errors. The deadline is controlled only by ctx.
func (m *DecisionModel) Decide(ctx context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
	if err := ctx.Err(); err != nil {
		return ports.DecisionResult{}, fmt.Errorf("decisions: decide: %w: %w", ports.ErrProviderUnavailable, err)
	}
	if err := validateRequest(req); err != nil {
		return ports.DecisionResult{}, err
	}

	body, err := json.Marshal(requestDTO{
		Model: m.model,
		State: req.State,
		Questions: map[string]questionDTO{
			req.Question.Key: {
				Type:         questionType,
				Instructions: req.Question.Prompt,
				Criteria:     criteriaFor(req.Question.Options),
			},
		},
	})
	if err != nil {
		return ports.DecisionResult{}, fmt.Errorf("%w: decisions: encode request: %w", ports.ErrInvalidRequest, err)
	}

	url := m.endpoint + "/decisions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return ports.DecisionResult{}, fmt.Errorf("%w: decisions: new request: %w", ports.ErrInvalidRequest, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if m.secret != "" {
		httpReq.Header.Set("Authorization", "Bearer "+m.secret)
	}

	resp, err := m.client.Do(httpReq)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ports.DecisionResult{}, fmt.Errorf("decisions: decide: %w: %w", ports.ErrProviderUnavailable, ctxErr)
		}
		return ports.DecisionResult{}, fmt.Errorf("decisions: decide: %w: %w", ports.ErrProviderUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return ports.DecisionResult{}, m.statusError(ctx, resp)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ports.DecisionResult{}, fmt.Errorf("decisions: decide: %w: %w", ports.ErrProviderUnavailable, ctxErr)
		}
		return ports.DecisionResult{}, fmt.Errorf("decisions: read response: %w: %w", ports.ErrProviderUnavailable, err)
	}
	if len(raw) > maxResponseBytes {
		return ports.DecisionResult{}, fmt.Errorf(
			"%w: decisions: response exceeds %d bytes",
			ports.ErrInvalidDecisionResponse,
			maxResponseBytes,
		)
	}

	result, err := m.parseResponse(raw, req.Question)
	if err != nil {
		return result, err
	}
	m.logger.DebugContext(
		ctx,
		"decisions: answer",
		"key", result.Key,
		"choice", result.Choice,
		"confidence", result.Confidence,
	)
	return result, nil
}

// ContextWindowTokens returns the configured decision model context window.
func (m *DecisionModel) ContextWindowTokens() int { return m.contextWindow }

// Close is idempotent; the HTTP client holds no long-lived resources.
func (m *DecisionModel) Close() error { return nil }

func validateRequest(req ports.DecisionRequest) error {
	if strings.TrimSpace(req.Question.Key) == "" {
		return fmt.Errorf("%w: decisions: question key is required", ports.ErrInvalidRequest)
	}
	if strings.TrimSpace(req.Question.Prompt) == "" {
		return fmt.Errorf("%w: decisions: question prompt is required", ports.ErrInvalidRequest)
	}
	if len(req.Question.Options) < 2 {
		return fmt.Errorf("%w: decisions: question needs at least two options", ports.ErrInvalidRequest)
	}
	seen := make(map[string]struct{}, len(req.Question.Options))
	for _, option := range req.Question.Options {
		if strings.TrimSpace(option) == "" {
			return fmt.Errorf("%w: decisions: empty question option", ports.ErrInvalidRequest)
		}
		if _, duplicate := seen[option]; duplicate {
			return fmt.Errorf("%w: decisions: duplicate question option %q", ports.ErrInvalidRequest, option)
		}
		seen[option] = struct{}{}
	}
	state := bytes.TrimSpace(req.State)
	if len(state) == 0 || state[0] != '{' || !json.Valid(state) {
		return fmt.Errorf("%w: decisions: state must be a JSON object", ports.ErrInvalidRequest)
	}
	return nil
}

func (m *DecisionModel) statusError(ctx context.Context, resp *http.Response) error {
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: decisions: status %d", ports.ErrProviderUnauthorized, resp.StatusCode)
	case resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("%w: decisions: status %d", ports.ErrRateLimited, resp.StatusCode)
	case resp.StatusCode >= 500:
		return fmt.Errorf("%w: decisions: status %d", ports.ErrProviderUnavailable, resp.StatusCode)
	}
	snippet := ""
	if resp.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, httpx.MaxErrorSnippetBytes))
		switch {
		case err != nil:
			if ctxErr := ctx.Err(); ctxErr != nil {
				return fmt.Errorf("decisions: decide: %w: %w", ports.ErrProviderUnavailable, ctxErr)
			}
		default:
			snippet = httpx.SafeSnippet(string(raw), m.secret)
		}
	}
	if snippet == "" {
		return fmt.Errorf("%w: decisions: status %d", ports.ErrInvalidRequest, resp.StatusCode)
	}
	return fmt.Errorf("%w: decisions: status %d: %s", ports.ErrInvalidRequest, resp.StatusCode, snippet)
}

func (m *DecisionModel) parseResponse(raw []byte, question ports.DecisionQuestion) (ports.DecisionResult, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ports.DecisionResult{}, fmt.Errorf("%w: decisions: empty response", ports.ErrInvalidDecisionResponse)
	}
	var dto responseDTO
	if err := json.Unmarshal(raw, &dto); err != nil {
		return ports.DecisionResult{}, fmt.Errorf("%w: decisions: parse response: %w", ports.ErrInvalidDecisionResponse, err)
	}
	usage := parseDecisionUsage(dto.Usage)
	threshold := m.threshold
	answer, hasAnswer := dto.Answers[question.Key]
	answerSnapshot := &ports.DecisionAnswerSnapshot{
		QuestionKey: question.Key,
		Threshold:   &threshold,
		Refusal:     dto.Refusal,
		ResponseID:  dto.ID,
		Model:       dto.Model,
		Provider:    dto.Provider,
		RawResponse: bytes.Clone(raw),
	}
	if hasAnswer {
		answerSnapshot.Choice = answer.Choice
		if answer.Confidence != nil {
			confidence := *answer.Confidence
			answerSnapshot.Confidence = &confidence
		}
		if answer.Probabilities != nil {
			probabilities := make(map[string]float64, len(answer.Probabilities))
			for key, probability := range answer.Probabilities {
				probabilities[key] = probability
			}
			answerSnapshot.Probabilities = probabilities
		}
	}
	partial := ports.DecisionResult{Usage: usage, Answer: answerSnapshot}
	if strings.TrimSpace(dto.Refusal) != "" {
		return partial, fmt.Errorf("%w: decisions: request refused", ports.ErrDecisionRefused)
	}
	if !hasAnswer {
		return partial, fmt.Errorf(
			"%w: decisions: no answer for question %q",
			ports.ErrInvalidDecisionResponse,
			question.Key,
		)
	}
	if !containsOption(question.Options, answer.Choice) {
		return partial, fmt.Errorf(
			"%w: decisions: choice %q is not an allowed option",
			ports.ErrInvalidDecisionResponse,
			answer.Choice,
		)
	}
	if answer.Confidence == nil || *answer.Confidence < 0 || *answer.Confidence > 1 {
		return partial, fmt.Errorf(
			"%w: decisions: confidence must be a number in [0,1]",
			ports.ErrInvalidDecisionResponse,
		)
	}
	for key, probability := range answer.Probabilities {
		if probability < 0 || probability > 1 {
			return partial, fmt.Errorf(
				"%w: decisions: probability %q must be in [0,1]",
				ports.ErrInvalidDecisionResponse,
				key,
			)
		}
	}
	result := ports.DecisionResult{
		Key:           question.Key,
		Choice:        answer.Choice,
		Confidence:    *answer.Confidence,
		Probabilities: answer.Probabilities,
		Usage:         usage,
		Answer:        answerSnapshot,
	}
	if *answer.Confidence < m.threshold {
		return result, fmt.Errorf(
			"%w: decisions: confidence %.3f below threshold %.3f",
			ports.ErrDecisionLowConfidence,
			*answer.Confidence,
			m.threshold,
		)
	}
	return result, nil
}

type decisionUsageDTO struct {
	PromptTokens        *int `json:"prompt_tokens"`
	CompletionTokens    *int `json:"completion_tokens"`
	TotalTokens         *int `json:"total_tokens"`
	InputTokens         *int `json:"input_tokens"`
	OutputTokens        *int `json:"output_tokens"`
	PromptTokensDetails *struct {
		CachedTokens *int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails *struct {
		ReasoningTokens *int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
	CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
	PromptCacheHitTokens     *int `json:"prompt_cache_hit_tokens"`
	PromptCacheMissTokens    *int `json:"prompt_cache_miss_tokens"`
}

// parseDecisionUsage parses an optional provider usage object; a missing,
// null or malformed usage leaves tokens unknown.
func parseDecisionUsage(raw json.RawMessage) *ports.DecisionTokenUsage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '{' {
		return nil
	}
	var dto decisionUsageDTO
	if err := json.Unmarshal(trimmed, &dto); err != nil {
		return nil
	}
	if !hasDecisionUsageFields(&dto) {
		return nil
	}
	cacheRead := derefInt(dto.CacheReadInputTokens)
	cacheWrite := derefInt(dto.CacheCreationInputTokens)
	cacheHit := derefInt(dto.PromptCacheHitTokens)
	prompt := 0
	switch {
	case dto.PromptTokens != nil:
		prompt = *dto.PromptTokens
	case dto.InputTokens != nil:
		prompt = *dto.InputTokens + cacheRead + cacheWrite
	case dto.PromptCacheHitTokens != nil || dto.PromptCacheMissTokens != nil:
		prompt = cacheHit + derefInt(dto.PromptCacheMissTokens)
	}
	completion := 0
	if dto.CompletionTokens != nil {
		completion = *dto.CompletionTokens
	} else if dto.OutputTokens != nil {
		completion = *dto.OutputTokens
	}
	cached := 0
	if dto.PromptTokensDetails != nil && dto.PromptTokensDetails.CachedTokens != nil {
		cached = *dto.PromptTokensDetails.CachedTokens
	}
	if cached == 0 {
		cached = cacheRead
	}
	if cached == 0 {
		cached = cacheHit
	}
	reasoning := 0
	if dto.CompletionTokensDetails != nil && dto.CompletionTokensDetails.ReasoningTokens != nil {
		reasoning = *dto.CompletionTokensDetails.ReasoningTokens
	}
	return &ports.DecisionTokenUsage{
		PromptTokens:       maxInt(prompt, 0),
		CompletionTokens:   maxInt(completion, 0),
		TotalTokens:        maxInt(prompt, 0) + maxInt(completion, 0),
		CachedPromptTokens: maxInt(cached, 0),
		CacheWriteTokens:   maxInt(cacheWrite, 0),
		ReasoningTokens:    maxInt(reasoning, 0),
	}
}

func hasDecisionUsageFields(dto *decisionUsageDTO) bool {
	if dto.PromptTokens != nil || dto.CompletionTokens != nil || dto.TotalTokens != nil ||
		dto.InputTokens != nil || dto.OutputTokens != nil ||
		dto.CacheReadInputTokens != nil || dto.CacheCreationInputTokens != nil ||
		dto.PromptCacheHitTokens != nil || dto.PromptCacheMissTokens != nil {
		return true
	}
	if dto.PromptTokensDetails != nil && dto.PromptTokensDetails.CachedTokens != nil {
		return true
	}
	if dto.CompletionTokensDetails != nil && dto.CompletionTokensDetails.ReasoningTokens != nil {
		return true
	}
	return false
}

func derefInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// criteriaFor builds the Jev choice criteria: null descriptions are accepted
// when the option key is self-explanatory.
func criteriaFor(options []string) map[string]*string {
	criteria := make(map[string]*string, len(options))
	for _, option := range options {
		criteria[option] = nil
	}
	return criteria
}

func containsOption(options []string, choice string) bool {
	for _, option := range options {
		if option == choice {
			return true
		}
	}
	return false
}
