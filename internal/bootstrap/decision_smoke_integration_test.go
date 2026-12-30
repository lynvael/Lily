//go:build integration

package bootstrap

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/lynvael/Lily/internal/engines"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
)

func TestDecisionSmokeIntegration(t *testing.T) {
	cfg := loadIntegrationConfig(t)
	profile := cfg.requireProfile(t, engines.EngineDecision)
	registries := newIntegrationRegistries(t)
	deps := integrationBuildDeps(t, cfg)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	model, err := registries.decision.Build(ctx, profile, deps)
	if err != nil {
		t.Fatalf(
			"build decision profile %q: %s",
			integrationRedactSecrets(cfg, string(profile.ID)),
			integrationSafeError(cfg, err),
		)
	}
	t.Cleanup(func() {
		if err := model.Close(); err != nil {
			t.Errorf("integration: close decision model: %s", integrationSafeError(cfg, err))
		}
	})

	state := json.RawMessage(`{"systemPrompt":"You are Lily, a concise voice assistant.","context":"user: hello","currentReply":"I was just telling a long story.","userPhrase":"wait a moment"}`)
	question := lilyports.DecisionQuestion{
		Key:    lilyports.DecisionKey,
		Prompt: lilydomain.DefaultDecisionSystemPrompt,
		Options: []string{
			lilyports.DecisionKeyYield,
			lilyports.DecisionKeyContinue,
			lilyports.DecisionKeyRetort,
			lilyports.DecisionKeySilence,
		},
	}
	result, err := model.Decide(ctx, lilyports.DecisionRequest{
		State:    state,
		Question: question,
	})
	if err != nil {
		t.Fatal(integrationSafeFailure(cfg, "decision smoke: decision model call failed", err))
	}
	if result.Key != question.Key {
		t.Fatalf(
			"decision key mismatch: got %q, want %q",
			integrationRedactSecrets(cfg, result.Key),
			question.Key,
		)
	}
	if !integrationChoiceAllowed(result.Choice, question.Options) {
		t.Fatalf(
			"decision choice %q is not a valid option",
			integrationRedactSecrets(cfg, result.Choice),
		)
	}

	if result.Answer != nil {
		if len(result.Answer.RawResponse) == 0 {
			t.Fatal("decision smoke: answer snapshot raw response body is empty")
		}
		if result.Answer.QuestionKey != question.Key {
			t.Fatalf(
				"answer question key mismatch: got %q, want %q",
				integrationRedactSecrets(cfg, result.Answer.QuestionKey),
				question.Key,
			)
		}
		if result.Answer.Choice != "" && result.Answer.Choice != result.Choice {
			t.Fatalf(
				"answer snapshot choice %q does not match result choice %q",
				integrationRedactSecrets(cfg, result.Answer.Choice),
				integrationRedactSecrets(cfg, result.Choice),
			)
		}
	}
	if result.Usage != nil && result.Usage.TotalTokens <= 0 {
		t.Fatal("decision smoke: reported token usage total must be positive")
	}
	if result.Threshold < 0 || result.Threshold > 1 {
		t.Fatalf("decision smoke: reported threshold %v is out of [0,1]", result.Threshold)
	}
}

func integrationChoiceAllowed(choice string, options []string) bool {
	for _, option := range options {
		if choice == option {
			return true
		}
	}
	return false
}
