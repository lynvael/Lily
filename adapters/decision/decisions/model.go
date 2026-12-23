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
	"github.com/lynvael/Lily/internal/voice/ports"
)

const (
	defaultThreshold     = 0.5
	defaultContextWindow = 16384
	maxResponseBytes     = 64 << 10
	maxSnippetBytes      = 400
	maxSnippetRunes      = 200
	questionType         = "choice"
)

type paramsDTO struct {
	ConfidenceThreshold *float64 `json:"confidence_threshold"`
	ContextWindow       *float64 `json:"context_window"`
}

type questionDTO struct {
	Key      string   `json:"key"`
	Type     string   `json:"type"`
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

type requestDTO struct {
	Model     string          `json:"model"`
	State     json.RawMessage `json:"state"`
	Questions []questionDTO   `json:"questions"`
}

type responseDTO struct {
	Answers []answerDTO `json:"answers"`
	Refusal string      `json:"refusal"`
}

type answerDTO struct {
	Key           string             `json:"key"`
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

var _ ports.DecisionModel = (*DecisionModel)(nil)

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
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &DecisionModel{
		endpoint:      strings.TrimRight(strings.TrimSpace(cfg.Profile.Endpoint), "/"),
		model:         strings.TrimSpace(cfg.Profile.Model),
		secret:        cfg.Secret,
		threshold:     threshold,
		contextWindow: contextWindow,
		client:        client,
		logger:        logger,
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
		Questions: []questionDTO{{
			Key:      req.Question.Key,
			Type:     questionType,
			Question: req.Question.Prompt,
			Options:  req.Question.Options,
		}},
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
		return ports.DecisionResult{}, err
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
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSnippetBytes+1))
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return fmt.Errorf("decisions: decide: %w: %w", ports.ErrProviderUnavailable, ctxErr)
			}
			snippet = ""
		} else {
			snippet = safeSnippet(string(raw), m.secret)
		}
	}
	if snippet == "" {
		return fmt.Errorf("%w: decisions: status %d", ports.ErrInvalidRequest, resp.StatusCode)
	}
	return fmt.Errorf("%w: decisions: status %d: %s", ports.ErrInvalidRequest, resp.StatusCode, snippet)
}

func safeSnippet(raw, secret string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = redactSecret(trimmed, secret)
	runes := []rune(trimmed)
	if len(runes) > maxSnippetRunes {
		trimmed = string(runes[:maxSnippetRunes])
	}
	return redactSecret(trimmed, secret)
}

func redactSecret(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "[redacted]")
}

func (m *DecisionModel) parseResponse(raw []byte, question ports.DecisionQuestion) (ports.DecisionResult, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ports.DecisionResult{}, fmt.Errorf("%w: decisions: empty response", ports.ErrInvalidDecisionResponse)
	}
	var dto responseDTO
	if err := json.Unmarshal(raw, &dto); err != nil {
		return ports.DecisionResult{}, fmt.Errorf("%w: decisions: parse response: %w", ports.ErrInvalidDecisionResponse, err)
	}
	if strings.TrimSpace(dto.Refusal) != "" {
		return ports.DecisionResult{}, fmt.Errorf("%w: decisions: request refused", ports.ErrDecisionRefused)
	}
	answer, ok := findAnswer(dto.Answers, question.Key)
	if !ok {
		return ports.DecisionResult{}, fmt.Errorf(
			"%w: decisions: no answer for question %q",
			ports.ErrInvalidDecisionResponse,
			question.Key,
		)
	}
	if !containsOption(question.Options, answer.Choice) {
		return ports.DecisionResult{}, fmt.Errorf(
			"%w: decisions: choice %q is not an allowed option",
			ports.ErrInvalidDecisionResponse,
			answer.Choice,
		)
	}
	if answer.Confidence == nil || *answer.Confidence < 0 || *answer.Confidence > 1 {
		return ports.DecisionResult{}, fmt.Errorf(
			"%w: decisions: confidence must be a number in [0,1]",
			ports.ErrInvalidDecisionResponse,
		)
	}
	for key, probability := range answer.Probabilities {
		if probability < 0 || probability > 1 {
			return ports.DecisionResult{}, fmt.Errorf(
				"%w: decisions: probability %q must be in [0,1]",
				ports.ErrInvalidDecisionResponse,
				key,
			)
		}
	}
	if *answer.Confidence < m.threshold {
		return ports.DecisionResult{}, fmt.Errorf(
			"%w: decisions: confidence %.3f below threshold %.3f",
			ports.ErrDecisionLowConfidence,
			*answer.Confidence,
			m.threshold,
		)
	}
	return ports.DecisionResult{
		Key:           question.Key,
		Choice:        answer.Choice,
		Confidence:    *answer.Confidence,
		Probabilities: answer.Probabilities,
	}, nil
}

func findAnswer(answers []answerDTO, key string) (answerDTO, bool) {
	for _, answer := range answers {
		if answer.Key == key {
			return answer, true
		}
	}
	return answerDTO{}, false
}

func containsOption(options []string, choice string) bool {
	for _, option := range options {
		if option == choice {
			return true
		}
	}
	return false
}
