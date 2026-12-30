package app_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	app "github.com/lynvael/Lily/internal/lily/app"
	domain "github.com/lynvael/Lily/internal/lily/domain"
	"github.com/lynvael/Lily/internal/lily/ports"
)

type stubSettings struct {
	settings ports.InterruptionSettings
	err      error
}

func (s stubSettings) InterruptionSettings(context.Context) (ports.InterruptionSettings, error) {
	return s.settings, s.err
}

type stubHistory struct{}

func (stubHistory) Messages(context.Context, int) ([]ports.DialogueMessage, error) {
	return nil, nil
}

type stubDecisionModel struct{}

func (stubDecisionModel) Decide(
	context.Context,
	ports.DecisionRequest,
) (ports.DecisionResult, error) {
	return ports.DecisionResult{
		Choice:     ports.DecisionKeyYield,
		Confidence: 1,
		Threshold:  0,
	}, nil
}

func (stubDecisionModel) Close() error { return nil }

type stubDecisionFactory struct{}

func (stubDecisionFactory) Build(context.Context, engines.ProfileID) (ports.DecisionModel, error) {
	return stubDecisionModel{}, nil
}

type testStream struct {
	id string
}

type recordingGeneration struct {
	mu          sync.Mutex
	commands    []ports.SendUserMessagesCommand
	stream      testStream
	err         error
	cancelCalls int
	canceledID  string
	cancelErr   error
}

func (g *recordingGeneration) SendUserMessages(
	_ context.Context,
	cmd ports.SendUserMessagesCommand,
) (testStream, error) {
	g.mu.Lock()
	g.commands = append(g.commands, cmd)
	g.mu.Unlock()
	return g.stream, g.err
}

func (g *recordingGeneration) CancelReply(_ context.Context, replyID string) error {
	g.mu.Lock()
	g.cancelCalls++
	g.canceledID = replyID
	g.mu.Unlock()
	return g.cancelErr
}

func (g *recordingGeneration) cancelSnapshot() (int, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cancelCalls, g.canceledID
}

func (g *recordingGeneration) commandsSnapshot() []ports.SendUserMessagesCommand {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]ports.SendUserMessagesCommand(nil), g.commands...)
}

func newPromptService(t *testing.T, generation ports.Generation[testStream]) *app.Service[testStream] {
	t.Helper()
	svc, err := app.New(
		domain.NewLily(),
		generation,
		app.WithInterruptionSettings(stubSettings{}),
		app.WithHistory(stubHistory{}),
		app.WithDecisionModels(stubDecisionFactory{}),
	)
	require.NoError(t, err)
	return svc
}

func TestNewPreservesValidationContract(t *testing.T) {
	_, err := app.New[testStream](
		domain.NewLily(),
		&recordingGeneration{},
		app.WithHistory(stubHistory{}),
		app.WithDecisionModels(stubDecisionFactory{}),
	)
	require.ErrorIs(t, err, app.ErrInvalidConfig)
}

func TestServiceDelegatesInterruption(t *testing.T) {
	svc, err := app.New(
		domain.NewLily(),
		&recordingGeneration{},
		app.WithInterruptionSettings(stubSettings{settings: ports.InterruptionSettings{
			DecisionProfileID: "decision-1",
		}}),
		app.WithHistory(stubHistory{}),
		app.WithDecisionModels(stubDecisionFactory{}),
	)
	require.NoError(t, err)
	require.Equal(t, 1200*time.Millisecond, app.DefaultDecisionTimeout)

	prep, err := svc.PrepareInterruption(context.Background())
	require.NoError(t, err)
	require.True(t, prep.Configured())

	got := svc.ResolveInterruption(context.Background(), prep, app.InterruptionInput{
		UserPhrase: "wait",
	})
	require.NoError(t, got.Err)
	require.Equal(t, domain.InterruptionYield, got.Decision)
	require.True(t, got.Attempted)
}

func TestServiceCancelReplyDelegates(t *testing.T) {
	generation := &recordingGeneration{}
	svc := newPromptService(t, generation)

	require.NoError(t, svc.CancelReply(context.Background(), "msg_1"))
	calls, id := generation.cancelSnapshot()
	require.Equal(t, 1, calls)
	require.Equal(t, "msg_1", id)

	boom := errors.New("cancel failed")
	generation.cancelErr = boom
	err := svc.CancelReply(context.Background(), "msg_2")
	require.ErrorIs(t, err, boom)
	calls, id = generation.cancelSnapshot()
	require.Equal(t, 2, calls)
	require.Equal(t, "msg_2", id)
}

func TestServiceSendMessagesBuildsPerTurnComposer(t *testing.T) {
	generation := &recordingGeneration{stream: testStream{id: "reply"}}
	svc := newPromptService(t, generation)

	got, err := svc.SendMessages(context.Background(), app.SendMessagesCommand{
		Texts:     []string{"one", "two"},
		Directive: "  Be brief.  ",
	})
	require.NoError(t, err)
	require.Equal(t, testStream{id: "reply"}, got)
	commands := generation.commandsSnapshot()
	require.Len(t, commands, 1)
	cmd := commands[0]
	require.Equal(t, []string{"one", "two"}, cmd.Texts)
	require.NotNil(t, cmd.ComposeSystemPrompt)
	require.Equal(t, "You are Lily.\n\nBe brief.", cmd.ComposeSystemPrompt("You are Lily."))
	require.Equal(t, "Be brief.", cmd.ComposeSystemPrompt("   "))
	require.Equal(t, "You are Lily.\n\nBe brief.", cmd.ComposeSystemPrompt(" \tYou are Lily. "))

	_, err = svc.SendMessages(context.Background(), app.SendMessagesCommand{
		Texts: []string{"next"},
	})
	require.NoError(t, err)
	commands = generation.commandsSnapshot()
	require.Len(t, commands, 2)
	next := commands[1]
	require.Equal(t, "You are Lily.", next.ComposeSystemPrompt("You are Lily."))
	require.Equal(t, " \tYou are Lily. ", next.ComposeSystemPrompt(" \tYou are Lily. "))
	require.Equal(t, "   ", next.ComposeSystemPrompt("   "))
}

func TestServiceConcurrentTurnPromptIsolation(t *testing.T) {
	generation := &recordingGeneration{stream: testStream{id: "reply"}}
	svc := newPromptService(t, generation)

	turns := []struct {
		text       string
		directive  string
		wantPrompt string
	}{
		{text: "a", directive: "  First.  ", wantPrompt: "You are Lily.\n\nFirst."},
		{text: "b", directive: "Second.", wantPrompt: "You are Lily.\n\nSecond."},
		{text: "c", directive: "  ", wantPrompt: "You are Lily."},
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, len(turns))
	for _, turn := range turns {
		wg.Add(1)
		go func(turn struct {
			text       string
			directive  string
			wantPrompt string
		}) {
			defer wg.Done()
			<-start
			_, err := svc.SendMessages(context.Background(), app.SendMessagesCommand{
				Texts:     []string{turn.text},
				Directive: turn.directive,
			})
			errs <- err
		}(turn)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	byText := map[string]ports.SendUserMessagesCommand{}
	for _, cmd := range generation.commandsSnapshot() {
		byText[cmd.Texts[0]] = cmd
	}
	for _, turn := range turns {
		cmd, ok := byText[turn.text]
		require.True(t, ok)
		require.Equal(t, turn.wantPrompt, cmd.ComposeSystemPrompt("You are Lily."))
	}
}

type stubInstructions struct {
	instructions []string
	err          error
	calls        int
}

func (s *stubInstructions) SystemInstructions(context.Context) ([]string, error) {
	s.calls++
	return s.instructions, s.err
}

func TestServiceBuildsSinglePromptWithInstructionsForEachTurn(t *testing.T) {
	generation := &recordingGeneration{stream: testStream{id: "reply"}}
	instructions := &stubInstructions{instructions: []string{"First.", "Second."}}
	svc, err := app.New(
		domain.NewLily(),
		generation,
		app.WithInterruptionSettings(stubSettings{}),
		app.WithHistory(stubHistory{}),
		app.WithDecisionModels(stubDecisionFactory{}),
		app.WithSystemInstructions(instructions),
	)
	require.NoError(t, err)
	_, err = svc.SendMessages(context.Background(), app.SendMessagesCommand{
		Texts:     []string{"hi"},
		Directive: "Be brief.",
	})
	require.NoError(t, err)
	require.Equal(t, 1, instructions.calls)
	cmd := generation.commandsSnapshot()[0]
	require.Equal(t, "You are Lily.\n\nFirst.\n\nSecond.\n\nBe brief.", cmd.ComposeSystemPrompt("You are Lily."))

	instructions.instructions = []string{"Next."}
	_, err = svc.SendMessages(context.Background(), app.SendMessagesCommand{Texts: []string{"again"}})
	require.NoError(t, err)
	cmd = generation.commandsSnapshot()[1]
	require.Equal(t, "You are Lily.\n\nNext.", cmd.ComposeSystemPrompt("You are Lily."))

	instructions.err = errors.New("settings down")
	_, err = svc.SendMessages(context.Background(), app.SendMessagesCommand{Texts: []string{"fail"}})
	require.ErrorContains(t, err, "settings down")
	require.Len(t, generation.commandsSnapshot(), 2)
}
