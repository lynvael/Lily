package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func TestActivityNotCountedInHistoryBudget(t *testing.T) {
	content := strings.Repeat("answer ", 20)
	reasoning := strings.Repeat("think ", 10)
	newArtifacts := func(withActivity bool) domain.RestoredArtifacts {
		artifacts := domain.RestoredArtifacts{
			Reasoning: reasoning,
			ToolCalls: []domain.ToolCallRecord{{
				ID:        "call_1",
				Name:      "custom",
				Arguments: `{"x":1}`,
				Result:    `{"ok":true}`,
				Status:    domain.ToolCallCompleted,
				Duration:  time.Second,
			}},
		}
		if withActivity {
			artifacts.Activity = &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{
					{
						ID:        "seg_1",
						Kind:      domain.ActivityKindReasoning,
						Round:     1,
						Placement: domain.ActivityPlacementRound,
						Range: &domain.ActivityRange{
							Source: domain.ActivitySourceReasoning,
							Start:  0,
							End:    len(reasoning),
						},
					},
					{
						ID:        "seg_2",
						Kind:      domain.ActivityKindFinal,
						Round:     1,
						Placement: domain.ActivityPlacementRound,
						Range: &domain.ActivityRange{
							Source: domain.ActivitySourceText,
							Start:  0,
							End:    len(content),
						},
					},
					{
						ID:        "call_1",
						Kind:      domain.ActivityKindAction,
						Round:     1,
						Placement: domain.ActivityPlacementToolBoundary,
					},
				},
				Rounds: []domain.ActivityRound{{
					Number:   1,
					Boundary: domain.ActivityBoundaryCompleted,
				}},
			}
		}
		return artifacts
	}

	seedRepo := func(withActivity bool) *memRepo {
		repo := newMemRepo()
		seedCompletedTurn(t, repo, []string{"old question"}, content, newArtifacts(withActivity), nil)
		return repo
	}
	withRepo := seedRepo(true)
	legacyRepo := seedRepo(false)
	require.NotNil(t, withRepo.snapshotMessages()[1].message.Activity())
	require.Nil(t, legacyRepo.snapshotMessages()[1].message.Activity())

	for _, preserve := range []bool{true, false} {
		query := ports.ContextQuery{PreserveThinking: preserve, Limit: ports.DefaultContextGroupLimit}
		withPage, err := withRepo.ContextGroups(context.Background(), query)
		require.NoError(t, err)
		legacyPage, err := legacyRepo.ContextGroups(context.Background(), query)
		require.NoError(t, err)
		require.Equal(t, legacyPage, withPage)

		withBase := withRepo.snapshotMessages()
		legacyBase := legacyRepo.snapshotMessages()
		reset := func(repo *memRepo, base []memMessage) {
			repo.mu.Lock()
			repo.messages = append([]memMessage(nil), base...)
			repo.activeID = ""
			repo.mu.Unlock()
		}
		for window := 1; window <= 600; window++ {
			reset(withRepo, withBase)
			reset(legacyRepo, legacyBase)
			prefs := &fakeReplyPreferences{preserve: preserve}
			run := func(repo *memRepo) ([]app.ReplyEventKind, string, *ports.ChatRequest) {
				model := &fakeChatModel{
					window: window,
					streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
						return &scriptedStream{chunks: []ports.ChatChunk{{
							TextDelta: "ok", FinishReason: ports.FinishStop,
						}}}, nil
					},
				}
				svc := app.NewService(
					repo,
					&fakeModelFactory{model: model},
					&profileProvider{profile: testProfile()},
					newTestToolExecutor(nil),
					app.WithClock(steppingClock(time.Millisecond)),
					app.WithReplyPreferences(prefs),
					app.WithLogger(discardLogger()),
				)
				stream, sendErr := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "new"})
				if sendErr != nil {
					return nil, sendErr.Error(), nil
				}
				events := collect(stream)
				terminal := events[len(events)-1]
				errText := ""
				if terminal.Err != nil {
					errText = terminal.Err.Error()
				}
				reqs := model.requestLog()
				var req *ports.ChatRequest
				if len(reqs) > 0 {
					cp := reqs[0]
					req = &cp
				}
				return kinds(events), errText, req
			}
			withKinds, withErr, withReq := run(withRepo)
			legacyKinds, legacyErr, legacyReq := run(legacyRepo)
			require.Equal(t, legacyKinds, withKinds, "window=%d preserve=%v", window, preserve)
			require.Equal(t, legacyErr, withErr, "window=%d preserve=%v", window, preserve)
			require.Equal(t, legacyReq, withReq, "window=%d preserve=%v", window, preserve)
		}
	}
}
