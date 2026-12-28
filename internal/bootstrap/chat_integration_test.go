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
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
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

	conversation, err := chatSvc.CreateConversation(context.Background(), "Integration chat")
	if err != nil {
		t.Fatalf("create integration conversation: %s", integrationSafeError(cfg, err))
	}
	conversationID := conversation.ID()
	userText := "Say hello in one short sentence."
	stream, err := lilySvc.SendMessages(context.Background(), lilyapp.SendMessagesCommand{
		ConversationID: string(conversationID),
		Texts:          []string{userText},
	})
	if err != nil {
		t.Fatalf("send integration message: %s", integrationSafeError(cfg, err))
	}
	t.Cleanup(func() { _ = stream.Close() })

	events := collectIntegrationReply(t, cfg, stream, func(cancelCtx context.Context) error {
		return chatSvc.CancelGeneration(cancelCtx, conversationID)
	})
	replyText, replyID := requireCompletedReplyEvents(t, cfg, events)
	if strings.TrimSpace(replyText) == "" {
		t.Fatal("chat: assistant reply text is empty")
	}

	stored, err := convRepo.Get(context.Background(), conversationID)
	if err != nil {
		t.Fatalf("load persisted conversation: %s", integrationSafeError(cfg, err))
	}
	userMessage := requireMessageByRole(t, *stored, convdomain.RoleUser)
	if userMessage.Text() != userText {
		t.Fatal("chat: persisted user message text does not match the sent text")
	}
	assistantMessage := requireMessageByRole(t, *stored, convdomain.RoleAssistant)
	require.Equal(t, convdomain.MessageCompleted, assistantMessage.Status())
	if strings.TrimSpace(assistantMessage.Text()) == "" {
		t.Fatal("chat: persisted assistant reply is empty")
	}
	require.Equal(t, string(replyID), string(assistantMessage.ID()))

	records := waitForIntegrationUsage(t, usage.repo, string(conversationID), 10*time.Second,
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
	require.Equal(t, string(conversationID), llmRecord.ConversationID)
	requireIntegrationValueEqual(t, cfg, llmRecord.ProfileID, string(llmProfile.ID), "llm record profile id")
	requireIntegrationValueEqual(t, cfg, llmRecord.Model, llmProfile.Model, "llm record model")
	if llmRecord.TokensKnown && llmRecord.Tokens.TotalTokens <= 0 {
		t.Fatal("chat: reported llm token usage total must be positive")
	}
}
