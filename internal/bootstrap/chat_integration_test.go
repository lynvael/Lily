//go:build integration

package bootstrap

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/ui"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

func TestChatIntegration(t *testing.T) {
	cfg := loadIntegrationConfig(t)
	llmProfile := cfg.requireProfile(t, engines.EngineLLM)
	registries := newIntegrationRegistries(t)
	deps := integrationBuildDeps(t, cfg)
	settingsSvc := newIntegrationSettings(t, cfg, registries, integrationSelection{LLM: llmProfile.ID})
	db := openIntegrationDB(t)
	usage := newIntegrationUsage(t, cfg, db, settingsSvc)
	chatSvc, lilySvc, convRepo := newIntegrationConversation(t, cfg, registries, settingsSvc, deps, db, usage.adapter)

	emitter := &integrationEmitter{}
	coordinator := newTurnCoordinator(chatSvc, lilySvc, ui.NewReplyEventSink(emitter, nil), integrationLogger(t, cfg))
	userText := "Say hello in one short sentence."
	replyID, err := coordinator.SendText(context.Background(), userText)
	if err != nil {
		t.Fatalf("send integration message: %s", integrationSafeError(cfg, err))
	}
	t.Cleanup(func() { _ = coordinator.CancelReply(context.Background(), replyID) })

	emitter.waitFor(t, ui.EventReplyStarted, func(data any) bool {
		payload, ok := data.(ui.ReplyStartedPayload)
		return ok && payload.MessageID == string(replyID)
	}, 5*time.Second)
	var terminal ui.ReplyDonePayload
	got := emitter.waitFor(t, ui.EventReplyDone, nil, integrationReplyTimeout)
	terminal, ok := got.(ui.ReplyDonePayload)
	if !ok {
		t.Fatal("reply done payload has unexpected type")
	}
	if strings.TrimSpace(terminal.Text) == "" {
		t.Fatal("chat: assistant reply text is empty")
	}

	messages := integrationHistoryMessages(t, convRepo)
	userMessage := requireMessageByRole(t, messages, convdomain.RoleUser)
	if userMessage.Text() != userText {
		t.Fatal("chat: persisted user message text does not match the sent text")
	}
	assistantMessage := requireMessageByRole(t, messages, convdomain.RoleAssistant)
	require.Equal(t, convdomain.MessageCompleted, assistantMessage.Status())
	if strings.TrimSpace(assistantMessage.Text()) == "" {
		t.Fatal("chat: persisted assistant reply is empty")
	}
	require.Equal(t, string(replyID), string(assistantMessage.ID()))

	records := waitForIntegrationUsage(t, usage.repo, 10*time.Second,
		func(records []usagedomain.Record) bool {
			for _, record := range records {
				if record.Kind == usagedomain.KindLLM && record.MessageID == string(assistantMessage.ID()) {
					return true
				}
			}
			return false
		})
	var llmRecord *usagedomain.Record
	for i := range records {
		if records[i].Kind == usagedomain.KindLLM && records[i].MessageID == string(assistantMessage.ID()) {
			llmRecord = &records[i]
			break
		}
	}
	require.NotNil(t, llmRecord, "llm usage record attributed to the assistant message")
	require.Equal(t, usagedomain.OutcomeOK, llmRecord.Outcome)
	requireIntegrationValueEqual(t, cfg, llmRecord.ProfileID, string(llmProfile.ID), "llm record profile id")
	requireIntegrationValueEqual(t, cfg, llmRecord.Model, llmProfile.Model, "llm record model")
	if llmRecord.TokensKnown && llmRecord.Tokens.TotalTokens <= 0 {
		t.Fatal("chat: reported llm token usage total must be positive")
	}
}
