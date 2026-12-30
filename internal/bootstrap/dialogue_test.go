package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/ui"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type dialogueMemMessage struct {
	seq     int64
	message convdomain.Message
}

// dialogueMemStore is an in-memory single-dialogue repository used by
// bootstrap unit tests.
type dialogueMemStore struct {
	mu         sync.Mutex
	messages   []dialogueMemMessage
	nextSeq    int64
	activeID   convdomain.MessageID
	latestStat *convdomain.ReplyStats
}

func newDialogueMemStore() *dialogueMemStore { return &dialogueMemStore{} }

func (s *dialogueMemStore) snapshot() []dialogueMemMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]dialogueMemMessage(nil), s.messages...)
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out
}

func (s *dialogueMemStore) BeginTurn(_ context.Context, turn convdomain.Turn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeID != "" {
		return convdomain.ErrGenerationInProgress
	}
	for _, m := range turn.UserMessages {
		s.nextSeq++
		s.messages = append(s.messages, dialogueMemMessage{seq: s.nextSeq, message: m})
	}
	s.nextSeq++
	s.messages = append(s.messages, dialogueMemMessage{seq: s.nextSeq, message: turn.Reply.Message()})
	s.activeID = turn.Reply.ID()
	return nil
}

func (s *dialogueMemStore) CheckpointReply(_ context.Context, reply convdomain.Reply) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeID != reply.ID() {
		return convports.ErrStaleReply
	}
	s.replaceLocked(reply.Message())
	return nil
}

func (s *dialogueMemStore) FinalizeReply(_ context.Context, reply convdomain.Reply) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeID != "" && s.activeID != reply.ID() {
		return convports.ErrStaleReply
	}
	s.replaceLocked(reply.Message())
	if stats := reply.Stats(); stats != nil {
		s.latestStat = stats
	}
	if s.activeID == reply.ID() {
		s.activeID = ""
	}
	return nil
}

func (s *dialogueMemStore) replaceLocked(msg convdomain.Message) {
	for i := range s.messages {
		if s.messages[i].message.ID() == msg.ID() {
			s.messages[i].message = msg
			return
		}
	}
}

func (s *dialogueMemStore) RecoverInterrupted(_ context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activeID = ""
	for i := range s.messages {
		m := s.messages[i].message
		if m.Status() != convdomain.MessagePending && m.Status() != convdomain.MessageStreaming {
			continue
		}
		fixed, err := convdomain.RestoreMessage(m.ID(), m.Role(), m.Text(), convdomain.MessageFailed, m.CreatedAt(), now, convdomain.RestoredArtifacts{
			Reasoning: m.Reasoning(),
			ToolCalls: m.ToolCalls(),
			Activity:  m.Activity(),
		}, nil)
		if err != nil {
			return err
		}
		s.messages[i].message = fixed
	}
	return nil
}

func (s *dialogueMemStore) ReadHistory(_ context.Context, query convports.HistoryPageQuery) (convports.HistoryPage, error) {
	msgs := s.snapshot()
	out := convports.HistoryPage{Messages: []convports.HistoryMessage{}}
	if len(msgs) == 0 {
		return out, nil
	}
	var cursor int64
	if query.Cursor != "" {
		parsed, err := strconv.ParseInt(query.Cursor, 10, 64)
		if err != nil {
			return convports.HistoryPage{}, convports.ErrInvalidCursor
		}
		cursor = parsed
	}
	limit := query.Limit
	if limit <= 0 {
		limit = convports.DefaultHistoryLimit
	}
	var start, end int
	switch {
	case query.Cursor == "":
		start = len(msgs) - limit
		if start < 0 {
			start = 0
		}
		end = len(msgs)
	case query.Direction == convports.PageNewer:
		start = len(msgs)
		for i, m := range msgs {
			if m.seq > cursor {
				start = i
				break
			}
		}
		end = min(start+limit, len(msgs))
	default:
		end = 0
		for i, m := range msgs {
			if m.seq >= cursor {
				end = i
				break
			}
		}
		start = end - limit
		if start < 0 {
			start = 0
		}
	}
	for _, m := range msgs[start:end] {
		out.Messages = append(out.Messages, convports.HistoryMessage{Seq: m.seq, Message: m.message})
	}
	if len(out.Messages) > 0 {
		if start > 0 {
			out.OlderCursor = strconv.FormatInt(out.Messages[0].Seq, 10)
		}
		if end < len(msgs) {
			out.NewerCursor = strconv.FormatInt(out.Messages[len(out.Messages)-1].Seq, 10)
		}
	}
	return out, nil
}

func (s *dialogueMemStore) ContextGroups(_ context.Context, query convports.ContextQuery) (convports.ContextPage, error) {
	msgs := s.snapshot()
	rows := make([]convports.ContextMessage, 0, len(msgs))
	for _, m := range msgs {
		if m.message.Status() != convdomain.MessageCompleted {
			continue
		}
		if m.message.Role() != convdomain.RoleUser && m.message.Role() != convdomain.RoleAssistant {
			continue
		}
		if query.BeforeSeq != 0 && m.seq >= query.BeforeSeq {
			continue
		}
		// Newest-first grouping is built below from the reversed scan.
		rows = append(rows, convports.ContextMessage{
			Role: m.message.Role(),
			Text: m.message.Text(),
		})
	}
	_ = rows
	// Build newest-first groups by scanning completed messages backwards.
	type seqMsg struct {
		seq int64
		msg convports.ContextMessage
	}
	filtered := make([]seqMsg, 0, len(msgs))
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.message.Status() != convdomain.MessageCompleted {
			continue
		}
		role := m.message.Role()
		if role != convdomain.RoleUser && role != convdomain.RoleAssistant {
			continue
		}
		if query.BeforeSeq != 0 && m.seq >= query.BeforeSeq {
			continue
		}
		cm := convports.ContextMessage{Role: role, Text: m.message.Text()}
		if query.PreserveThinking && role == convdomain.RoleAssistant {
			cm.Reasoning = m.message.Reasoning()
		}
		filtered = append(filtered, seqMsg{seq: m.seq, msg: cm})
	}
	// Newest-first scan: a group ends when a user message is followed by an
	// older assistant message (chronological assistant then user boundary).
	limit := query.Limit
	if limit <= 0 {
		limit = convports.DefaultContextGroupLimit
	}
	groups := make([]convports.ContextGroup, 0, limit)
	current := make([]seqMsg, 0)
	youngerRole := convdomain.Role("")
	flush := func() {
		if len(current) == 0 {
			return
		}
		group := convports.ContextGroup{Seq: current[len(current)-1].seq, Messages: make([]convports.ContextMessage, 0, len(current))}
		for i := len(current) - 1; i >= 0; i-- {
			group.Messages = append(group.Messages, current[i].msg)
		}
		groups = append(groups, group)
		current = current[:0]
	}
	hasMore := false
	for _, item := range filtered {
		if len(current) > 0 && item.msg.Role == convdomain.RoleAssistant && youngerRole == convdomain.RoleUser {
			flush()
			if len(groups) == limit {
				hasMore = true
				break
			}
		}
		current = append(current, item)
		youngerRole = item.msg.Role
	}
	if !hasMore && len(current) > 0 {
		if len(groups) >= limit {
			hasMore = true
		} else {
			flush()
		}
	}
	return convports.ContextPage{Groups: groups, HasMore: hasMore}, nil
}

func (s *dialogueMemStore) ReadTail(_ context.Context, limit int) ([]convports.RecentMessage, error) {
	msgs := s.snapshot()
	out := make([]convports.RecentMessage, 0)
	if limit <= 0 {
		return out, nil
	}
	start := len(msgs) - limit
	if start < 0 {
		start = 0
	}
	for _, m := range msgs[start:] {
		out = append(out, convports.RecentMessage{Role: m.message.Role(), Text: m.message.Text()})
	}
	return out, nil
}

func (s *dialogueMemStore) LatestAssistantStats(context.Context) (*convdomain.ReplyStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latestStat, nil
}

type dialogueChatStream struct {
	chunks []convports.ChatChunk
	idx    int
}

func (s *dialogueChatStream) Recv() (convports.ChatChunk, error) {
	if s.idx >= len(s.chunks) {
		return convports.ChatChunk{}, io.EOF
	}
	chunk := s.chunks[s.idx]
	s.idx++
	return chunk, nil
}

func (s *dialogueChatStream) Close() error { return nil }

type dialogueChatModel struct {
	mu           sync.Mutex
	systemPrompt string
	rounds       [][]convports.ChatChunk
}

func (m *dialogueChatModel) Stream(_ context.Context, req convports.ChatRequest) (convports.ChatStream, error) {
	m.mu.Lock()
	m.systemPrompt = req.SystemPrompt
	var chunks []convports.ChatChunk
	if len(m.rounds) > 0 {
		chunks = m.rounds[0]
		m.rounds = m.rounds[1:]
	} else {
		chunks = []convports.ChatChunk{{TextDelta: "Hello.", FinishReason: convports.FinishStop}}
	}
	m.mu.Unlock()
	return &dialogueChatStream{chunks: append([]convports.ChatChunk(nil), chunks...)}, nil
}

func (m *dialogueChatModel) Close() error { return nil }

func (m *dialogueChatModel) prompt() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.systemPrompt
}

type dialogueChatFactory struct {
	model convports.ChatModel
}

func (f *dialogueChatFactory) Build(context.Context, engines.ProfileID) (convports.ChatModel, error) {
	return f.model, nil
}

type dialogueProfiles struct{}

func (dialogueProfiles) ActiveModelProfile(context.Context) (convdomain.ModelProfile, error) {
	return convdomain.ModelProfile{
		LLMProfile:   "openai-main",
		SystemPrompt: "You are Lily.",
		Params:       convdomain.DefaultGenerationParams(),
	}, nil
}

func (dialogueProfiles) PreserveThinking(context.Context) (bool, error) { return true, nil }

func TestMapDialogueEventKind(t *testing.T) {
	tests := []struct {
		in   conversationapp.ReplyEventKind
		want voiceports.DialogueEventKind
	}{
		{in: conversationapp.ReplyStarted, want: voiceports.DialogueStarted},
		{in: conversationapp.ReplyDelta, want: voiceports.DialogueDelta},
		{in: conversationapp.ReplyReasoning, want: voiceports.DialogueReasoning},
		{in: conversationapp.ReplyToolCall, want: voiceports.DialogueToolCallEvent},
		{in: conversationapp.ReplyDone, want: voiceports.DialogueDone},
		{in: conversationapp.ReplyFailed, want: voiceports.DialogueFailed},
		{in: conversationapp.ReplyCancelled, want: voiceports.DialogueCancelled},
	}
	for _, tc := range tests {
		require.Equal(t, tc.want, mapDialogueEventKind(tc.in))
	}
}

func TestMapDialogueEventForwardsReasoningToolActivityAndSpeech(t *testing.T) {
	msgID, err := convdomain.NewMessageID()
	require.NoError(t, err)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	duration := time.Second
	event := mapDialogueEvent(conversationapp.ReplyEvent{
		Kind:      conversationapp.ReplyReasoning,
		MessageID: msgID,
		Reasoning: "think",
		ActivityEntries: []convdomain.ActivityEntry{{
			ID:        "seg_1",
			Kind:      convdomain.ActivityKindReasoning,
			Round:     1,
			Placement: convdomain.ActivityPlacementRound,
			Range:     &convdomain.ActivityRange{Source: convdomain.ActivitySourceReasoning, Start: 0, End: 5},
			Timing:    convdomain.ActivityTiming{Start: &now, End: &now, Duration: &duration},
		}},
		ActivityRounds: []convdomain.ActivityRound{{Number: 1, Boundary: convdomain.ActivityBoundaryOpen}},
		Speech:         &conversationapp.SpeechEvent{Signal: conversationapp.SpeechFirstRound, Round: 1},
	})
	require.Equal(t, voiceports.DialogueReasoning, event.Kind)
	require.Equal(t, "think", event.Reasoning)
	require.Len(t, event.ActivityEntries, 1)
	require.Equal(t, "seg_1", event.ActivityEntries[0].ID)
	require.NotNil(t, event.ActivityEntries[0].Range)
	require.Equal(t, 5, event.ActivityEntries[0].Range.End)
	require.NotNil(t, event.ActivityEntries[0].Timing)
	require.Equal(t, int64(1000), *event.ActivityEntries[0].Timing.DurationMs)
	require.Len(t, event.ActivityRounds, 1)
	require.Equal(t, 1, event.ActivityRounds[0].Number)
	require.NotNil(t, event.Speech)
	require.Equal(t, "first_round", event.Speech.Signal)

	toolEvent := mapDialogueEvent(conversationapp.ReplyEvent{
		Kind:      conversationapp.ReplyToolCall,
		MessageID: msgID,
		ToolCall: &convdomain.ToolCallRecord{
			ID:     "call_1",
			Name:   "custom",
			Status: convdomain.ToolCallRunning,
		},
	})
	require.Equal(t, voiceports.DialogueToolCallEvent, toolEvent.Kind)
	require.NotNil(t, toolEvent.ToolCall)
	require.Equal(t, "call_1", toolEvent.ToolCall.ID)

	doneEvent := mapDialogueEvent(conversationapp.ReplyEvent{
		Kind:      conversationapp.ReplyDone,
		MessageID: msgID,
		Text:      "Hi.",
		Speech: &conversationapp.SpeechEvent{
			Signal:          conversationapp.SpeechFinal,
			Round:           1,
			FinalText:       "Hi.",
			AlreadyStreamed: true,
		},
	})
	require.Equal(t, voiceports.DialogueDone, doneEvent.Kind)
	require.Equal(t, "Hi.", doneEvent.Text)
	require.NotNil(t, doneEvent.Speech)
	require.Equal(t, "Hi.", doneEvent.Speech.FinalText)
	require.True(t, doneEvent.Speech.AlreadyStreamed)
}

func TestSettingsProfileProviderPreserveThinking(t *testing.T) {
	tests := []struct {
		name      string
		preserve  bool
		storeErr  error
		want      bool
		wantError string
	}{
		{name: "enabled", preserve: true, want: true},
		{name: "disabled", preserve: false, want: false},
		{
			name:      "read error wrapped",
			storeErr:  errors.New("load failed"),
			wantError: "bootstrap: preserve thinking preference: settings: load: load failed",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			restored, err := settingsdomain.RestoreSettings(
				convdomain.ModelProfile{},
				"stt-1", "tts-1", "decision-1", "", "",
				1, "", false, true, true, true, 15, 120, tc.preserve, "", "", time.Now(),
			)
			require.NoError(t, err)
			svc := newTestSettingsService(t, &fakeSettingsStore{settings: restored, err: tc.storeErr})
			provider := &settingsProfileProvider{settings: svc}

			got, err := provider.PreserveThinking(context.Background())
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

type blockingSettingsStore struct {
	mu       sync.Mutex
	settings settingsdomain.Settings
	started  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (s *blockingSettingsStore) Load(context.Context) (settingsdomain.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings, nil
}

func (s *blockingSettingsStore) Save(ctx context.Context, settings settingsdomain.Settings) error {
	s.once.Do(func() { close(s.started) })
	select {
	case <-s.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = settings
	return nil
}

func TestSettingsProfileProviderPreserveThinkingDoesNotStallBehindSave(t *testing.T) {
	store := &blockingSettingsStore{
		settings: settingsdomain.NewSettings(time.Now()),
		started:  make(chan struct{}),
		release:  make(chan struct{}),
	}
	svc := settingsapp.New(
		store,
		&fakeProfileStore{catalog: baseBootstrapCatalog(t)},
		&fakeEngineCatalog{},
		&fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
	require.NoError(t, svc.Load(context.Background()))
	provider := &settingsProfileProvider{settings: svc}

	updateErr := make(chan error, 1)
	go func() {
		updateErr <- svc.UpdatePreserveThinking(context.Background(), false)
	}()
	select {
	case <-store.started:
	case <-time.After(time.Second):
		t.Fatal("update did not reach the store save")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	got, err := provider.PreserveThinking(ctx)
	require.NoError(t, err)
	require.True(t, got)

	close(store.release)
	require.NoError(t, <-updateErr)
	got, err = provider.PreserveThinking(context.Background())
	require.NoError(t, err)
	require.False(t, got)
}

type testVoiceHandler struct {
	mu      sync.Mutex
	events  []voiceports.DialogueEvent
	settled []string
}

func (h *testVoiceHandler) HandleReplyEvent(ev voiceports.DialogueEvent) {
	h.mu.Lock()
	h.events = append(h.events, ev)
	h.mu.Unlock()
}
func (h *testVoiceHandler) HandleReplySettled(replyID string, _ error) {
	h.mu.Lock()
	h.settled = append(h.settled, replyID)
	h.mu.Unlock()
}
func (h *testVoiceHandler) snapshot() []voiceports.DialogueEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]voiceports.DialogueEvent(nil), h.events...)
}

type testCoordinatorEnv struct {
	coord   *turnCoordinator
	svc     *conversationapp.Service
	store   *dialogueMemStore
	model   convports.ChatModel
	lily    *lilyapp.Service[conversationapp.ReplyStream]
	emitter *lilyTestEmitter
	voice   *testVoiceHandler
}

func newTestCoordinatorEnv(
	t *testing.T,
	store *dialogueMemStore,
	model convports.ChatModel,
	settingsSvc *settingsapp.Service,
) *testCoordinatorEnv {
	t.Helper()
	if store == nil {
		store = newDialogueMemStore()
	}
	if model == nil {
		model = &dialogueChatModel{}
	}
	if settingsSvc == nil {
		stored, err := settingsdomain.RestoreSettings(
			convdomain.ModelProfile{
				LLMProfile:   "openai-main",
				SystemPrompt: "You are Lily.",
				Params:       convdomain.DefaultGenerationParams(),
			},
			"", "", "", "", "", 1, "", false, true, true, true, 15, 120, true, "", "", time.Now(),
		)
		require.NoError(t, err)
		settingsSvc = newTestSettingsService(t, &fakeSettingsStore{settings: stored})
		require.NoError(t, settingsSvc.Load(context.Background()))
	}
	svc := conversationapp.NewService(
		store,
		&dialogueChatFactory{model: model},
		&settingsProfileProvider{settings: settingsSvc},
		newToolExecutor(nil),
		conversationapp.WithLogger(discardLogger()),
	)
	t.Cleanup(func() {
		require.NoError(t, svc.Shutdown(context.Background()))
	})
	lilySvc := newLilyTestService(t, svc, settingsSvc, newTestDecisionFactory())
	emitter := &lilyTestEmitter{}
	coord := newTurnCoordinator(svc, lilySvc, ui.NewReplyEventSink(emitter, nil), discardLogger())
	voice := &testVoiceHandler{}
	coord.setVoice(voice)
	return &testCoordinatorEnv{coord: coord, svc: svc, store: store, model: model, lily: lilySvc, emitter: emitter, voice: voice}
}

func TestTurnCoordinatorTextTurnThroughLilyAndDialogueHistory(t *testing.T) {
	ctx := context.Background()
	model := &dialogueChatModel{rounds: [][]convports.ChatChunk{
		{{TextDelta: "Hello.", FinishReason: convports.FinishStop}},
		{{TextDelta: "Again.", FinishReason: convports.FinishStop}},
	}}
	env := newTestCoordinatorEnv(t, nil, model, nil)

	replyID, err := env.coord.SendText(ctx, "hi")
	require.NoError(t, err)
	require.NotEmpty(t, replyID)
	env.emitter.waitFor(t, ui.EventReplyDone, 1)
	require.Equal(t, 1, env.emitter.count(ui.EventReplyStarted))
	require.Equal(t, "You are Lily.", model.prompt())

	page, err := env.svc.GetHistory(ctx, convports.HistoryPageQuery{Direction: convports.PageOlder, Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Messages, 2)
	require.Equal(t, convdomain.RoleUser, page.Messages[0].Message.Role())
	require.Equal(t, convdomain.RoleAssistant, page.Messages[1].Message.Role())
	require.Equal(t, "Hello.", page.Messages[1].Message.Text())
	require.Equal(t, replyID, page.Messages[1].Message.ID())

	events := env.voice.snapshot()
	require.NotEmpty(t, events)
	require.Equal(t, voiceports.DialogueStarted, events[0].Kind)
	require.Equal(t, string(replyID), events[0].MessageID)
	require.Len(t, events[0].UserMessageIDs, 1)
	require.Equal(t, voiceports.DialogueDone, events[len(events)-1].Kind)

	_, err = env.coord.SendText(ctx, "second")
	require.NoError(t, err)
	env.emitter.waitFor(t, ui.EventReplyDone, 2)
	page, err = env.svc.GetHistory(ctx, convports.HistoryPageQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Messages, 4)

	// Rejected send while active and stale cancel are safe no-ops.
	err = env.coord.CancelReply(ctx, convdomain.MessageID("msg_00000000-0000-0000-0000-000000000000"))
	require.NoError(t, err)
}

func TestSettingsProfileProviderPreserveThinkingSnapshotAndRestore(t *testing.T) {
	store := &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())}
	svc := newTestSettingsService(t, store)
	provider := &settingsProfileProvider{settings: svc}
	got, err := provider.PreserveThinking(context.Background())
	require.NoError(t, err)
	require.True(t, got)
	require.NoError(t, svc.UpdatePreserveThinking(context.Background(), false))
	got, err = provider.PreserveThinking(context.Background())
	require.NoError(t, err)
	require.False(t, got)
}

var _ = fmt.Sprintf

func collectConversationEvents(stream conversationapp.ReplyStream) []conversationapp.ReplyEvent {
	var events []conversationapp.ReplyEvent
	for {
		ev, err := stream.Recv()
		if err != nil {
			return events
		}
		events = append(events, ev)
	}
}
