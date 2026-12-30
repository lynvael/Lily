package app_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
)

func TestSendMessageBeginsTurnStreamsAndFinalizesWithStats(t *testing.T) {
	repo := newMemRepo()
	model := &fakeChatModel{rounds: [][]ports.ChatChunk{{
		{TextDelta: "hel"},
		{TextDelta: "lo", FinishReason: ports.FinishStop},
	}}}
	usage := &recordingUsage{}
	svc := testService(repo, model, &profileProvider{profile: testProfile()}, &fakeToolExecutor{},
		app.WithUsageRecorder(usage), app.WithClock(steppingClock(time.Millisecond)))

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)

	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyDelta, app.ReplyDone}, kinds(events))
	require.NotEmpty(t, events[0].MessageID)
	require.Len(t, events[0].UserMessageIDs, 1)
	require.NotNil(t, events[0].Speech)
	require.Equal(t, app.SpeechFirstRound, events[0].Speech.Signal)
	done := events[len(events)-1]
	require.Equal(t, "hello", done.Text)
	require.NotNil(t, done.Stats)
	require.False(t, done.CreatedAt.IsZero())
	require.NotNil(t, done.Speech)
	require.Equal(t, app.SpeechFinal, done.Speech.Signal)
	require.Equal(t, "hello", done.Speech.FinalText)
	require.True(t, done.Speech.AlreadyStreamed)

	require.Equal(t, 1, repo.beginCalls)
	require.Equal(t, 2, repo.cpCalls)
	require.Equal(t, 1, repo.finCalls)
	require.Empty(t, repo.active())
	require.True(t, model.isClosed())
	require.Len(t, usage.ids, 1)
	require.NotEmpty(t, usage.entries)

	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 2)
	require.Equal(t, domain.RoleUser, msgs[0].message.Role())
	require.Equal(t, domain.RoleAssistant, msgs[1].message.Role())
	require.Equal(t, domain.MessageCompleted, msgs[1].message.Status())
	require.Equal(t, "hello", msgs[1].message.Text())
	require.NotNil(t, msgs[1].message.Stats())
}

func TestReplyStartedCarriesUserMessageIDs(t *testing.T) {
	tests := []struct {
		name  string
		texts []string
	}{
		{name: "single message", texts: []string{"hi"}},
		{name: "batch keeps order", texts: []string{"first", "second", "third"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model := &fakeChatModel{rounds: [][]ports.ChatChunk{{
				{TextDelta: "ok"},
				{FinishReason: ports.FinishStop},
			}}}
			svc, repo, _ := setup(t, model)
			var (
				stream app.ReplyStream
				err    error
			)
			if len(tc.texts) == 1 {
				stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{Text: tc.texts[0]})
			} else {
				stream, err = svc.SendUserMessages(context.Background(), app.SendUserMessagesCommand{Texts: tc.texts})
			}
			require.NoError(t, err)
			events := collect(stream)
			require.NotEmpty(t, events)
			require.Equal(t, app.ReplyStarted, events[0].Kind)

			messages := repo.snapshotMessages()
			require.Len(t, messages, len(tc.texts)+1)
			wantIDs := make([]domain.MessageID, 0, len(tc.texts))
			for i := range tc.texts {
				wantIDs = append(wantIDs, messages[i].message.ID())
			}
			require.Equal(t, wantIDs, events[0].UserMessageIDs)
			require.Equal(t, messages[len(tc.texts)].message.ID(), events[0].MessageID)
			for _, ev := range events[1:] {
				require.Empty(t, ev.UserMessageIDs, "only ReplyStarted carries user message ids")
			}
		})
	}
}

func TestSendMessageValidationAndModelBuildWriteNothing(t *testing.T) {
	tests := []struct {
		name       string
		cmd        app.SendMessageCommand
		profile    *profileProvider
		factoryErr error
		wantErr    error
		wantText   string
	}{
		{
			name:    "empty text",
			cmd:     app.SendMessageCommand{Text: "   "},
			profile: &profileProvider{profile: testProfile()},
			wantErr: domain.ErrEmptyMessage,
		},
		{
			name:     "no model profile",
			cmd:      app.SendMessageCommand{Text: "hi"},
			profile:  &profileProvider{},
			wantText: "no model profile configured",
		},
		{
			name:       "model build error",
			cmd:        app.SendMessageCommand{Text: "hi"},
			profile:    &profileProvider{profile: testProfile()},
			factoryErr: errFake,
			wantErr:    errFake,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemRepo()
			factory := &fakeModelFactory{model: &fakeChatModel{}, err: tc.factoryErr}
			svc := app.NewService(repo, factory, tc.profile, &fakeToolExecutor{},
				app.WithLogger(slog.New(slog.DiscardHandler)))
			_, err := svc.SendMessage(context.Background(), tc.cmd)
			require.Error(t, err)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			}
			if tc.wantText != "" {
				require.ErrorContains(t, err, tc.wantText)
			}
			require.Zero(t, repo.beginCalls)
			require.Empty(t, repo.snapshotMessages())
		})
	}
}

func TestSendMessageBeginTurnFailureLeavesNothing(t *testing.T) {
	repo := newMemRepo()
	repo.beginErr = errFake
	model := &fakeChatModel{}
	svc := testService(repo, model, &profileProvider{profile: testProfile()}, &fakeToolExecutor{})
	_, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.ErrorIs(t, err, errFake)
	require.Equal(t, 1, repo.beginCalls)
	require.Empty(t, repo.snapshotMessages())
	require.True(t, model.isClosed())
}

func TestSendMessageStreamFailureEvents(t *testing.T) {
	tests := []struct {
		name   string
		stream ports.ChatStream
		err    error
	}{
		{
			name:   "stream read failure",
			stream: &scriptedStream{err: errors.New("provider exploded")},
		},
		{
			name:   "stream open failure",
			stream: nil,
			err:    errors.New("dial failed"),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
				if tc.stream == nil {
					return nil, tc.err
				}
				return tc.stream, nil
			}}
			svc, repo, _ := setup(t, model)
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)
			events := collect(stream)
			require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyFailed}, kinds(events))
			if tc.err != nil {
				require.ErrorIs(t, events[1].Err, tc.err)
			} else {
				require.ErrorContains(t, events[1].Err, "provider exploded")
			}
			msgs := repo.snapshotMessages()
			require.Len(t, msgs, 2)
			require.Equal(t, domain.MessageFailed, msgs[1].message.Status())
			require.Equal(t, 1, model.closeCount())
		})
	}
}

func TestSendMessageCompleteSaveFailureAllowsNextSend(t *testing.T) {
	saveErr := errors.New("transient terminal save failure")
	recorder := &recordingUsage{}
	model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
		return &scriptedStream{chunks: []ports.ChatChunk{
			{TextDelta: "ok"},
			{FinishReason: ports.FinishStop},
		}}, nil
	}}
	svc, repo, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
	var failed atomic.Bool
	repo.setFinalizeHook(func(reply domain.Reply) error {
		if reply.Status() == domain.MessageCompleted && failed.CompareAndSwap(false, true) {
			return saveErr
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[len(events)-1].Err, saveErr)
	require.Len(t, recorder.snapshot(), 1)

	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 2)
	require.Equal(t, domain.MessageFailed, msgs[1].message.Status())
	require.Equal(t, "ok", msgs[1].message.Text())
	require.Empty(t, repo.active())

	stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "again"})
	require.NoError(t, err)
	events = collect(stream)
	require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)

	msgs = repo.snapshotMessages()
	require.Len(t, msgs, 4)
	require.Equal(t, domain.MessageFailed, msgs[1].message.Status())
	require.Equal(t, domain.MessageCompleted, msgs[3].message.Status())
}

func TestSendMessageFailureSaveFailureReconcilesPersistedFailure(t *testing.T) {
	boom := errors.New("provider exploded")
	saveErr := errors.New("transient terminal save failure")
	recorder := &recordingUsage{}
	model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "partial"}}, err: boom}, nil
	}}
	svc, repo, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
	var failed atomic.Bool
	repo.setFinalizeHook(func(reply domain.Reply) error {
		if reply.Status() == domain.MessageFailed && failed.CompareAndSwap(false, true) {
			return saveErr
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[len(events)-1].Err, boom)
	require.Len(t, recorder.snapshot(), 1)

	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 2)
	require.Equal(t, domain.MessageFailed, msgs[1].message.Status())
	require.Equal(t, "partial", msgs[1].message.Text())
}

func TestSendMessageCancelSaveFailureReconcilesCancellation(t *testing.T) {
	saveErr := errors.New("transient terminal save failure")
	recorder := &recordingUsage{}
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return newBlockingStream(ctx), nil
	}}
	svc, repo, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
	var failed atomic.Bool
	repo.setFinalizeHook(func(reply domain.Reply) error {
		if reply.Status() == domain.MessageCancelled && failed.CompareAndSwap(false, true) {
			return saveErr
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)
	require.NoError(t, stream.Close())

	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyCancelled}, kinds(events))
	require.Len(t, recorder.snapshot(), 1)
	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 2)
	require.Equal(t, domain.MessageCancelled, msgs[1].message.Status())
}

func TestSendMessageCancelSaveFailureReportsFailure(t *testing.T) {
	saveErr := errors.New("persistent terminal save failure")
	recorder := &recordingUsage{}
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return newBlockingStream(ctx), nil
	}}
	svc, repo, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
	repo.setFinalizeHook(func(reply domain.Reply) error {
		if reply.Status() == domain.MessageCancelled {
			return saveErr
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)
	require.NoError(t, stream.Close())

	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[0].Err, saveErr)
	require.Len(t, recorder.snapshot(), 1)
	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 2)
	require.Equal(t, domain.MessagePending, msgs[1].message.Status())
}

func TestSendMessageCancelAfterRoundBeforeCompletionClaim(t *testing.T) {
	tests := []struct {
		name   string
		cancel func(svc *app.Service, replyID domain.MessageID, stream app.ReplyStream) error
	}{
		{
			name: "stream close",
			cancel: func(_ *app.Service, _ domain.MessageID, stream app.ReplyStream) error {
				return stream.Close()
			},
		},
		{
			name: "cancel reply",
			cancel: func(svc *app.Service, replyID domain.MessageID, _ app.ReplyStream) error {
				return svc.CancelReply(context.Background(), replyID)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
				return &scriptedStream{chunks: []ports.ChatChunk{
					{TextDelta: "done"},
					{FinishReason: ports.FinishStop},
				}}, nil
			}}
			svc, repo, _ := setup(t, model)
			claimReached := make(chan struct{})
			release := make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			t.Cleanup(unblock)
			app.SetBeforeTerminalClaimHookForTest(svc, func() {
				close(claimReached)
				<-release
			})

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)
			started, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyStarted, started.Kind)
			select {
			case <-claimReached:
			case <-time.After(5 * time.Second):
				t.Fatal("generation did not reach the terminal claim")
			}
			require.NoError(t, tc.cancel(svc, started.MessageID, stream))
			unblock()

			rest := collect(stream)
			require.Equal(t,
				[]app.ReplyEventKind{app.ReplyDelta, app.ReplyCancelled},
				kinds(rest),
			)
			msgs := repo.snapshotMessages()
			require.Len(t, msgs, 2)
			require.Equal(t, domain.MessageCancelled, msgs[1].message.Status())
			require.Equal(t, "done", msgs[1].message.Text())
		})
	}
}

func TestCancelReplyViaCloseAndExpectedID(t *testing.T) {
	t.Run("stream close cancels and closes model", func(t *testing.T) {
		model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
			return newBlockingStream(ctx), nil
		}}
		svc, repo, _ := setup(t, model)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
		require.NoError(t, err)
		started, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, app.ReplyStarted, started.Kind)
		require.NoError(t, stream.Close())
		ev, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, app.ReplyCancelled, ev.Kind)
		_, err = stream.Recv()
		require.ErrorIs(t, err, io.EOF)
		msgs := repo.snapshotMessages()
		require.Equal(t, domain.MessageCancelled, msgs[1].message.Status())
		require.Equal(t, 1, model.closeCount())
	})

	t.Run("matching reply id cancels", func(t *testing.T) {
		model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
			return newBlockingStream(ctx), nil
		}}
		svc, repo, _ := setup(t, model)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
		require.NoError(t, err)
		started, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, app.ReplyStarted, started.Kind)
		require.NoError(t, svc.CancelReply(context.Background(), started.MessageID))
		ev, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, app.ReplyCancelled, ev.Kind)
		require.Empty(t, repo.active())
		// already-terminal ID is a safe no-op
		require.NoError(t, svc.CancelReply(context.Background(), started.MessageID))
	})

	t.Run("invalid and unknown reply ids are safe no-ops", func(t *testing.T) {
		model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
			return newBlockingStream(ctx), nil
		}}
		svc, repo, _ := setup(t, model)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
		require.NoError(t, err)
		started, err := stream.Recv()
		require.NoError(t, err)
		other, err := domain.NewMessageID()
		require.NoError(t, err)
		require.NoError(t, svc.CancelReply(context.Background(), other))
		time.Sleep(20 * time.Millisecond)
		require.Equal(t, started.MessageID, repo.active())
		require.Error(t, svc.CancelReply(context.Background(), domain.MessageID("bad")))
		require.NoError(t, stream.Close())
		require.NotEmpty(t, collect(stream))
		waitRepoActiveEmpty(t, repo)
	})
}

func TestSendMessageSingleActiveNoQueue(t *testing.T) {
	repo := newMemRepo()
	release := make(chan struct{})
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &blockingStream{ctx: ctx, release: release}, nil
	}}
	svc := app.NewService(repo, &fakeModelFactory{model: model}, &profileProvider{profile: testProfile()},
		&fakeToolExecutor{}, app.WithLogger(slog.New(slog.DiscardHandler)))

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "first"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)
	require.NotEmpty(t, repo.active())

	_, err = svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "second"})
	require.ErrorIs(t, err, domain.ErrGenerationInProgress)
	require.Equal(t, 1, repo.beginCalls)

	// stale cancel does not cancel active generation
	other, err := domain.NewMessageID()
	require.NoError(t, err)
	require.NoError(t, svc.CancelReply(context.Background(), other))
	close(release)

	rest := collect(stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyDelta, app.ReplyDone}, kinds(rest))
	require.Equal(t, "done", rest[len(rest)-1].Text)
	// terminal cancel is a safe no-op
	require.NoError(t, svc.CancelReply(context.Background(), started.MessageID))
}

func TestConcurrentSendsAcceptSingleActiveReply(t *testing.T) {
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &blockingStream{ctx: ctx, release: make(chan struct{})}, nil
	}}
	svc, repo, _ := setup(t, model)
	const callers = 6
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		accepted []app.ReplyStream
		rejected int
		errs     = make(chan error, callers)
	)
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "msg"})
			if err != nil {
				mu.Lock()
				rejected++
				mu.Unlock()
				errs <- err
				return
			}
			mu.Lock()
			accepted = append(accepted, stream)
			mu.Unlock()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.ErrorIs(t, err, domain.ErrGenerationInProgress)
	}
	mu.Lock()
	gotAccepted := len(accepted)
	mu.Unlock()
	require.Equal(t, 1, gotAccepted)
	require.Equal(t, callers-1, rejected)
	require.GreaterOrEqual(t, repo.beginCalls, 1)
	require.Len(t, repo.snapshotMessages(), 2)
	for _, stream := range accepted {
		require.NoError(t, stream.Close())
		_ = collect(stream)
	}
	waitRepoActiveEmpty(t, repo)
	require.Equal(t, domain.MessageCancelled, repo.snapshotMessages()[1].message.Status())
}

func TestSendMessageDirectiveAndPerTurnPromptComposer(t *testing.T) {
	t.Run("directive applies only to the requested turn", func(t *testing.T) {
		tests := []struct {
			name         string
			systemPrompt string
			directive    string
			wantPrompt   string
		}{
			{name: "no directive", systemPrompt: "You are Lily.", wantPrompt: "You are Lily."},
			{name: "directive appended", systemPrompt: "You are Lily.", directive: "Be brief.", wantPrompt: "You are Lily.\n\nBe brief."},
			{name: "empty base uses directive", systemPrompt: "   ", directive: "Be brief.", wantPrompt: "Be brief."},
			{name: "whitespace directive ignored", systemPrompt: "You are Lily.", directive: "   ", wantPrompt: "You are Lily."},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				model, requests := newRequestsRecorder(
					[]ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}},
					[]ports.ChatChunk{{TextDelta: "again", FinishReason: ports.FinishStop}},
				)
				profiles := &profileProvider{profile: testProfile()}
				profiles.profile.SystemPrompt = tc.systemPrompt
				svc := app.NewService(repoForService(), &fakeModelFactory{model: model}, profiles,
					&fakeToolExecutor{}, app.WithClock(fixedTestTime))
				stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
					Text:                "hi",
					ComposeSystemPrompt: testComposeSystemPrompt(tc.directive),
				})
				require.NoError(t, err)
				_ = collect(stream)
				page, err := svc.GetHistory(context.Background(), ports.HistoryPageQuery{})
				require.NoError(t, err)
				for _, hm := range page.Messages {
					require.NotContains(t, hm.Message.Text(), "Be brief.")
				}
				stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "again"})
				require.NoError(t, err)
				_ = collect(stream)
				require.Len(t, *requests, 2)
				require.Equal(t, tc.wantPrompt, (*requests)[0].SystemPrompt)
				require.Equal(t, tc.systemPrompt, (*requests)[1].SystemPrompt)
			})
		}
	})

	t.Run("composer receives base prompt each turn", func(t *testing.T) {
		var bases []string
		model, requests := newRequestsRecorder(
			[]ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}},
			[]ports.ChatChunk{{TextDelta: "again", FinishReason: ports.FinishStop}},
		)
		profiles := &profileProvider{profile: testProfile()}
		profiles.profile.SystemPrompt = "Base."
		svc := app.NewService(repoForService(), &fakeModelFactory{model: model}, profiles,
			&fakeToolExecutor{}, app.WithClock(fixedTestTime))
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			Text: "hi",
			ComposeSystemPrompt: func(basePrompt string) string {
				bases = append(bases, basePrompt)
				return "policy:" + basePrompt + "|Be brief."
			},
		})
		require.NoError(t, err)
		_ = collect(stream)
		stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "again"})
		require.NoError(t, err)
		_ = collect(stream)
		require.Equal(t, []string{"Base."}, bases)
		require.Len(t, *requests, 2)
		require.Equal(t, "policy:Base.|Be brief.", (*requests)[0].SystemPrompt)
		require.Equal(t, "Base.", (*requests)[1].SystemPrompt)
	})
}

func repoForService() *memRepo { return newMemRepo() }

func TestSendMessageComposePromptValidationOrder(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		profile  domain.ModelProfile
		buildErr error
		beginErr error
	}{
		{name: "empty text", text: "   ", profile: testProfile()},
		{name: "no model profile", text: "hi", profile: domain.ModelProfile{}},
		{name: "build failure", text: "hi", profile: testProfile(), buildErr: errors.New("bad config")},
		{name: "begin failure", text: "hi", profile: testProfile(), beginErr: errors.New("disk full")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemRepo()
			repo.beginErr = tc.beginErr
			model := &fakeChatModel{}
			factory := &fakeModelFactory{model: model, err: tc.buildErr}
			svc := app.NewService(repo, factory, &profileProvider{profile: tc.profile},
				&fakeToolExecutor{}, app.WithClock(fixedTestTime))
			composed := false
			_, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				Text: tc.text,
				ComposeSystemPrompt: func(basePrompt string) string {
					composed = true
					return basePrompt
				},
			})
			require.Error(t, err)
			require.False(t, composed)
		})
	}
}

func TestShutdownWaitsForActiveGeneration(t *testing.T) {
	release := make(chan struct{})
	stream := &releaseStream{release: release}
	model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
		return stream, nil
	}}
	svc, repo, _ := setup(t, model)
	replyStream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	started, err := replyStream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)

	shutdownDone := make(chan error, 1)
	go func() { shutdownDone <- svc.Shutdown(context.Background()) }()
	select {
	case err := <-shutdownDone:
		t.Fatalf("Shutdown returned while generation was active: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	_, err = svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "late"})
	require.ErrorIs(t, err, app.ErrStopped)
	require.Equal(t, 1, repo.beginCalls)

	close(release)
	select {
	case err := <-shutdownDone:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown did not return after generation settled")
	}
	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 2)
	require.Equal(t, domain.MessageCancelled, msgs[1].message.Status())

	_, err = svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "late"})
	require.ErrorIs(t, err, app.ErrStopped)
	_, err = svc.GetHistory(context.Background(), ports.HistoryPageQuery{})
	require.ErrorIs(t, err, app.ErrStopped)
	_, err = svc.LatestAssistantStats(context.Background())
	require.ErrorIs(t, err, app.ErrStopped)
	_, err = svc.RecentMessages(context.Background(), 1)
	require.ErrorIs(t, err, app.ErrStopped)
	err = svc.RecoverInterrupted(context.Background())
	require.ErrorIs(t, err, app.ErrStopped)
	require.Equal(t, 1, repo.beginCalls)
}

func TestShutdownRespectsContext(t *testing.T) {
	release := make(chan struct{})
	recvStarted := make(chan struct{})
	stream := &releaseStream{release: release, started: recvStarted}
	model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
		return stream, nil
	}}
	svc, repo, _ := setup(t, model)
	replyStream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	started, err := replyStream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)
	<-recvStarted

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err = svc.Shutdown(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	close(release)
	waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer waitCancel()
	require.NoError(t, svc.Shutdown(waitCtx))
	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 2)
	require.Equal(t, domain.MessageCancelled, msgs[1].message.Status())
}

func TestShutdownIdempotent(t *testing.T) {
	svc, repo, _ := setup(t, &fakeChatModel{})
	const callers = 8
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- svc.Shutdown(context.Background())
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.NoError(t, svc.Shutdown(context.Background()))
	_, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "late"})
	require.ErrorIs(t, err, app.ErrStopped)
	require.Zero(t, repo.beginCalls)
}

func TestSendUserMessagesBatch(t *testing.T) {
	var (
		mu       sync.Mutex
		requests []ports.ChatRequest
		calls    int
	)
	model := &fakeChatModel{streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
		mu.Lock()
		requests = append(requests, req)
		calls++
		call := calls
		mu.Unlock()
		if call == 1 {
			return &scriptedStream{chunks: []ports.ChatChunk{
				{TextDelta: "Batch "},
				{TextDelta: "reply"},
				{FinishReason: ports.FinishStop},
			}}, nil
		}
		return &scriptedStream{chunks: []ports.ChatChunk{
			{TextDelta: "Next reply"},
			{FinishReason: ports.FinishStop},
		}}, nil
	}}
	svc, repo, factory := setup(t, model)
	ctx := context.Background()

	stream, err := svc.SendUserMessages(ctx, app.SendUserMessagesCommand{
		Texts:               []string{"first", "second", " third "},
		ComposeSystemPrompt: testComposeSystemPrompt("Be brief."),
	})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted, app.ReplyDelta, app.ReplyDelta, app.ReplyDone,
	}, kinds(events))
	require.Equal(t, "Batch reply", events[3].Text)
	require.Equal(t, engines.ProfileID("llm-1"), factory.lastID)

	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 4)
	require.Equal(t, domain.RoleUser, msgs[0].message.Role())
	require.Equal(t, "first", msgs[0].message.Text())
	require.Equal(t, domain.RoleUser, msgs[1].message.Role())
	require.Equal(t, "second", msgs[1].message.Text())
	require.Equal(t, domain.RoleUser, msgs[2].message.Role())
	require.Equal(t, "third", msgs[2].message.Text())
	require.Equal(t, domain.RoleAssistant, msgs[3].message.Role())
	require.Equal(t, "Batch reply", msgs[3].message.Text())
	require.Equal(t, domain.MessageCompleted, msgs[3].message.Status())

	mu.Lock()
	require.Len(t, requests, 1)
	firstReq := requests[0]
	mu.Unlock()
	require.Equal(t, "You are Lily.\n\nBe brief.", firstReq.SystemPrompt)
	require.Len(t, firstReq.Messages, 3)
	require.Equal(t, "first", firstReq.Messages[0].Content)
	require.Equal(t, "second", firstReq.Messages[1].Content)
	require.Equal(t, "third", firstReq.Messages[2].Content)

	stream, err = svc.SendUserMessages(ctx, app.SendUserMessagesCommand{Texts: []string{"next"}})
	require.NoError(t, err)
	events = collect(stream)
	require.Equal(t, "Next reply", events[len(events)-1].Text)

	mu.Lock()
	require.Len(t, requests, 2)
	secondReq := requests[1]
	mu.Unlock()
	require.Equal(t, "You are Lily.", secondReq.SystemPrompt)
	history := make([]string, 0, len(secondReq.Messages))
	for _, message := range secondReq.Messages {
		history = append(history, string(message.Role)+":"+message.Content)
	}
	require.Equal(t, []string{
		"user:first",
		"user:second",
		"user:third",
		"assistant:Batch reply",
		"user:next",
	}, history)
	require.NotContains(t, secondReq.SystemPrompt, "Be brief.")
}

func TestSendUserMessagesValidationIsAtomic(t *testing.T) {
	tests := []struct {
		name  string
		texts []string
	}{
		{name: "no texts", texts: nil},
		{name: "empty texts", texts: []string{}},
		{name: "single empty", texts: []string{""}},
		{name: "blank in middle", texts: []string{"ok", "   ", "later"}},
		{name: "blank at end", texts: []string{"ok", "\t\n"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var streamCalls atomic.Int32
			model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
				streamCalls.Add(1)
				return &scriptedStream{}, nil
			}}
			svc, repo, factory := setup(t, model)
			before := repo.snapshotMessages()
			_, err := svc.SendUserMessages(context.Background(), app.SendUserMessagesCommand{
				Texts:               tc.texts,
				ComposeSystemPrompt: testComposeSystemPrompt("directive"),
			})
			require.ErrorIs(t, err, domain.ErrEmptyMessage)
			require.Zero(t, streamCalls.Load())
			require.Zero(t, factory.build)
			require.Equal(t, before, repo.snapshotMessages())
			require.Zero(t, repo.beginCalls)
		})
	}
}

func TestSendUserMessagesRejectsWhileActiveAndAcceptsAfterSettle(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		if calls.Add(1) == 1 {
			return &blockingChatStream{ctx: ctx, started: started, release: release}, nil
		}
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "Second reply", FinishReason: ports.FinishStop}}}, nil
	}}
	svc, repo, _ := setup(t, model)
	ctx := context.Background()
	first, err := svc.SendUserMessages(ctx, app.SendUserMessagesCommand{Texts: []string{"first", "second"}})
	require.NoError(t, err)
	<-started
	_, err = svc.SendUserMessages(ctx, app.SendUserMessagesCommand{Texts: []string{"next"}})
	require.ErrorIs(t, err, domain.ErrGenerationInProgress)
	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 3)

	close(release)
	events := collect(first)
	require.Equal(t, "First batch reply", events[len(events)-1].Text)
	stream, err := svc.SendUserMessages(ctx, app.SendUserMessagesCommand{Texts: []string{"next"}})
	require.NoError(t, err)
	second := collect(stream)
	require.Equal(t, "Second reply", second[len(second)-1].Text)
	stored := repo.snapshotMessages()
	require.Len(t, stored, 5)
	require.Equal(t, []string{"first", "second", "First batch reply", "next", "Second reply"}, []string{
		stored[0].message.Text(),
		stored[1].message.Text(),
		stored[2].message.Text(),
		stored[3].message.Text(),
		stored[4].message.Text(),
	})
}

func TestSendMessageToolDefinitionsUsesOnlyRegistryTools(t *testing.T) {
	custom := &fakeTool{definition: ports.ToolDefinition{
		Name:        "custom_tool",
		Description: "Custom tool",
		Parameters:  []byte(`{"type":"object"}`),
	}}
	var gotRequest ports.ChatRequest
	model := &fakeChatModel{streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
		gotRequest = req
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}}}, nil
	}}
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(custom))
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	_ = collect(stream)
	names := make([]string, 0, len(gotRequest.Tools))
	for _, def := range gotRequest.Tools {
		names = append(names, def.Name)
	}
	require.Equal(t, []string{"custom_tool"}, names)
}

func TestSendMessageRequestHistory(t *testing.T) {
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}},
		[]ports.ChatChunk{{TextDelta: "second", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setup(t, model)
	sendCompleted(t, svc, "first")
	sendCompleted(t, svc, "second")
	require.Len(t, *requests, 2)
	require.Equal(t, "You are Lily.", (*requests)[0].SystemPrompt)
	require.Equal(t, []ports.ChatMessage{
		{Role: domain.RoleUser, Content: "first"},
		{Role: domain.RoleAssistant, Content: "ok"},
		{Role: domain.RoleUser, Content: "second"},
	}, (*requests)[1].Messages)
}

func TestSendMessageHistoryReplayWithoutActivityOrStats(t *testing.T) {
	for _, preserve := range []bool{true, false} {
		name := "preserve thinking off"
		if preserve {
			name = "preserve thinking on"
		}
		t.Run(name, func(t *testing.T) {
			buildRequest := func(t *testing.T, withActivity bool) ports.ChatRequest {
				t.Helper()
				model, requests := newRequestsRecorder([]ports.ChatChunk{
					{TextDelta: "next answer", FinishReason: ports.FinishStop},
				})
				prefs := &fakeReplyPreferences{preserve: preserve}
				svc, repo, _ := setupWithOptions(t,
					model,
					app.WithReplyPreferences(prefs),
					app.WithClock(steppingClock(time.Millisecond)),
				)
				artifacts := domain.RestoredArtifacts{
					Reasoning: "old reasoning",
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
									End:    len("old reasoning"),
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
									End:    len("old answer"),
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
				seedCompletedTurn(t, repo, []string{"old question"}, "old answer", artifacts, nil)
				stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "next"})
				require.NoError(t, err)
				_ = collect(stream)
				require.Len(t, *requests, 1)
				return (*requests)[0]
			}

			withActivity := buildRequest(t, true)
			legacy := buildRequest(t, false)
			require.Equal(t, legacy, withActivity)
			require.Len(t, legacy.Messages, 3)
			require.Equal(t, "old answer", legacy.Messages[1].Content)
			if preserve {
				require.Equal(t, "old reasoning", legacy.Messages[1].ReasoningContent)
			} else {
				require.Empty(t, legacy.Messages[1].ReasoningContent)
			}
		})
	}
}

type cancelDuringBuildFactory struct {
	cancel context.CancelFunc
	model  *fakeChatModel
	builds int
}

func (f *cancelDuringBuildFactory) Build(context.Context, engines.ProfileID) (ports.ChatModel, error) {
	f.builds++
	f.cancel()
	return f.model, nil
}

func TestSendUserMessagesCanceledContextWritesNothing(t *testing.T) {
	repo := newMemRepo()
	model := &fakeChatModel{}
	ctx, cancel := context.WithCancel(context.Background())
	factory := &cancelDuringBuildFactory{cancel: cancel, model: model}
	svc := app.NewService(repo, factory, &profileProvider{profile: testProfile()}, &fakeToolExecutor{},
		app.WithLogger(slog.New(slog.DiscardHandler)))

	stream, err := svc.SendUserMessages(ctx, app.SendUserMessagesCommand{Texts: []string{"stale"}})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, stream)
	require.Equal(t, 1, factory.builds)
	require.True(t, model.isClosed(), "model built before cancellation must be closed")
	require.Zero(t, repo.beginCalls)
	require.Zero(t, repo.cpCalls)
	require.Zero(t, repo.finCalls)
	require.Empty(t, repo.active())
	require.Empty(t, repo.snapshotMessages())
}
