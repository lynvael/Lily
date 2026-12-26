//go:build integration

package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sqliteadapter "github.com/lynvael/Lily/adapters/persistence/sqlite"
	settingsfile "github.com/lynvael/Lily/adapters/settings/file"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/httpx"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	usageapp "github.com/lynvael/Lily/internal/usage/app"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

const (
	integrationReplyTimeout    = 120 * time.Second
	integrationProviderTimeout = 120 * time.Second
	integrationCleanupWindow   = 5 * time.Second
)

type integrationTestLogSink struct {
	t *testing.T
}

func (s integrationTestLogSink) Write(p []byte) (int, error) {
	if text := strings.TrimSpace(string(p)); text != "" {
		s.t.Log(text)
	}
	return len(p), nil
}

type integrationRedactingWriter struct {
	w       io.Writer
	secrets []string
}

func (w integrationRedactingWriter) Write(p []byte) (int, error) {
	redacted := redactIntegrationSecrets(string(p), w.secrets)
	if _, err := io.WriteString(w.w, redacted); err != nil {
		return 0, err
	}
	return len(p), nil
}

func newIntegrationLogger(w io.Writer, secrets []string) *slog.Logger {
	return slog.New(slog.NewTextHandler(
		integrationRedactingWriter{w: w, secrets: secrets},
		&slog.HandlerOptions{Level: slog.LevelDebug},
	))
}

func integrationLogger(t *testing.T, cfg *integrationConfig) *slog.Logger {
	t.Helper()
	return newIntegrationLogger(integrationTestLogSink{t: t}, integrationSecretValues(cfg))
}

func integrationSafeError(cfg *integrationConfig, err error) string {
	if err == nil {
		return ""
	}
	return integrationRedactSecrets(cfg, err.Error())
}

type integrationRegistries struct {
	llm      *engines.Registry[convports.ChatModel]
	stt      *engines.Registry[voiceports.Transcriber]
	tts      *engines.Registry[voiceports.Synthesizer]
	decision *engines.Registry[voiceports.DecisionModel]
	catalog  *engineCatalog
}

func newIntegrationRegistries(t *testing.T) *integrationRegistries {
	t.Helper()
	llmRegistry, err := newLLMRegistry()
	require.NoError(t, err)
	sttRegistry, err := newSTTRegistry()
	require.NoError(t, err)
	ttsRegistry, err := newTTSRegistry()
	require.NoError(t, err)
	decisionRegistry, err := newDecisionRegistry()
	require.NoError(t, err)
	return &integrationRegistries{
		llm:      llmRegistry,
		stt:      sttRegistry,
		tts:      ttsRegistry,
		decision: decisionRegistry,
		catalog: &engineCatalog{
			llm:      llmRegistry,
			stt:      sttRegistry,
			tts:      ttsRegistry,
			decision: decisionRegistry,
		},
	}
}

func integrationBuildDeps(t *testing.T, cfg *integrationConfig) engines.BuildDeps {
	t.Helper()
	return engines.BuildDeps{
		HTTPClient: httpx.ClientWithTimeout(httpx.NewClient(), integrationProviderTimeout),
		Logger:     integrationLogger(t, cfg),
		Secrets:    &integrationSecretResolver{values: cfg.Secrets},
	}
}

type integrationDeadlineTranscriberFactory struct {
	inner   voiceports.TranscriberFactory
	timeout time.Duration
}

func (f *integrationDeadlineTranscriberFactory) Build(
	ctx context.Context,
	profileID engines.ProfileID,
) (voiceports.Transcriber, error) {
	inner, err := f.inner.Build(ctx, profileID)
	if err != nil {
		return nil, err
	}
	return &integrationDeadlineTranscriber{inner: inner, timeout: f.timeout}, nil
}

type integrationDeadlineTranscriber struct {
	inner   voiceports.Transcriber
	timeout time.Duration
}

func (t *integrationDeadlineTranscriber) Transcribe(
	ctx context.Context,
	req voiceports.TranscribeRequest,
) (voiceports.Transcript, error) {
	callCtx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	return t.inner.Transcribe(callCtx, req)
}

func (t *integrationDeadlineTranscriber) Close() error { return t.inner.Close() }

type integrationDeadlineSynthesizerFactory struct {
	inner   voiceports.SynthesizerFactory
	timeout time.Duration
}

func (f *integrationDeadlineSynthesizerFactory) Build(
	ctx context.Context,
	profileID engines.ProfileID,
) (voiceports.Synthesizer, error) {
	inner, err := f.inner.Build(ctx, profileID)
	if err != nil {
		return nil, err
	}
	if streaming, ok := inner.(voiceports.StreamingSynthesizer); ok {
		return &integrationDeadlineStreamingSynthesizer{inner: streaming, timeout: f.timeout}, nil
	}
	return &integrationDeadlineSynthesizer{inner: inner, timeout: f.timeout}, nil
}

type integrationDeadlineSynthesizer struct {
	inner   voiceports.Synthesizer
	timeout time.Duration
}

func (s *integrationDeadlineSynthesizer) Synthesize(
	ctx context.Context,
	req voiceports.SynthesizeRequest,
) (voiceports.AudioClip, error) {
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return s.inner.Synthesize(callCtx, req)
}

func (s *integrationDeadlineSynthesizer) Close() error { return s.inner.Close() }

type integrationDeadlineStreamingSynthesizer struct {
	inner   voiceports.StreamingSynthesizer
	timeout time.Duration
}

func (s *integrationDeadlineStreamingSynthesizer) Synthesize(
	ctx context.Context,
	req voiceports.SynthesizeRequest,
) (voiceports.AudioClip, error) {
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return s.inner.Synthesize(callCtx, req)
}

func (s *integrationDeadlineStreamingSynthesizer) SynthesizeStream(
	ctx context.Context,
	req voiceports.SynthesizeRequest,
) (voiceports.AudioClipStream, error) {
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	stream, err := s.inner.SynthesizeStream(callCtx, req)
	if err != nil {
		cancel()
		return nil, err
	}
	if stream == nil {
		cancel()
		return nil, nil
	}
	return &integrationDeadlineClipStream{inner: stream, cancel: cancel}, nil
}

func (s *integrationDeadlineStreamingSynthesizer) Close() error { return s.inner.Close() }

type integrationDeadlineClipStream struct {
	inner  voiceports.AudioClipStream
	cancel context.CancelFunc
}

func (s *integrationDeadlineClipStream) Recv() (voiceports.AudioChunk, error) {
	chunk, err := s.inner.Recv()
	if err != nil {
		s.cancel()
	}
	return chunk, err
}

func (s *integrationDeadlineClipStream) Close() error {
	err := s.inner.Close()
	s.cancel()
	return err
}

type integrationSelection struct {
	LLM          engines.ProfileID
	STT          engines.ProfileID
	TTS          engines.ProfileID
	Arbiter      engines.ProfileID
	BargeIn      bool
	SystemPrompt string
}

func newIntegrationSettings(
	t *testing.T,
	cfg *integrationConfig,
	registries *integrationRegistries,
	selection integrationSelection,
) *settingsapp.Service {
	t.Helper()
	dir := t.TempDir()
	profilesPath := filepath.Join(dir, "profiles.json")
	profilesDTO := struct {
		Version  int               `json:"version"`
		Profiles []engines.Profile `json:"profiles"`
	}{
		Version:  1,
		Profiles: cfg.catalogProfiles,
	}
	profilesData, err := json.MarshalIndent(profilesDTO, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(profilesPath, profilesData, 0o600))

	now := time.Now()
	var settings settingsdomain.Settings
	if selection.LLM == "" && selection.STT == "" && selection.TTS == "" && selection.Arbiter == "" {
		settings = settingsdomain.NewSettings(now)
	} else {
		systemPrompt := strings.TrimSpace(selection.SystemPrompt)
		if systemPrompt == "" {
			systemPrompt = "You are Lily, a concise voice assistant."
		}
		restored, restoreErr := settingsdomain.RestoreSettings(
			convdomain.ModelProfile{
				LLMProfile:   selection.LLM,
				SystemPrompt: systemPrompt,
				Params:       convdomain.DefaultGenerationParams(),
			},
			selection.STT,
			selection.TTS,
			selection.Arbiter,
			"",
			"",
			1,
			"",
			selection.BargeIn,
			true,
			15,
			120,
			true,
			"",
			"",
			now,
		)
		require.NoError(t, restoreErr)
		settings = restored
	}
	settingsPath := filepath.Join(dir, "settings.json")
	require.NoError(t, settingsfile.New(settingsPath).Save(context.Background(), settings))

	svc := settingsapp.New(
		settingsfile.New(settingsPath),
		settingsfile.NewProfileStore(profilesPath),
		registries.catalog,
		nil,
		settingsapp.WithLogger(integrationLogger(t, cfg)),
	)
	require.NoError(t, svc.Load(context.Background()))
	return svc
}

func openIntegrationDB(t *testing.T) *sqliteadapter.DB {
	t.Helper()
	db, err := sqliteadapter.Open(context.Background(), filepath.Join(t.TempDir(), "lily.db"))
	require.NoError(t, err)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("integration: close database: %v", err)
		}
	})
	require.NoError(t, db.Migrate(context.Background()))
	return db
}

func seedIntegrationConversation(
	t *testing.T,
	db *sqliteadapter.DB,
	title string,
) convdomain.ConversationID {
	t.Helper()
	id, err := convdomain.NewConversationID()
	require.NoError(t, err)
	conv, err := convdomain.NewConversation(id, title, time.Now())
	require.NoError(t, err)
	repo := sqliteadapter.NewConversationRepository(db)
	require.NoError(t, repo.Save(context.Background(), conv))
	return id
}

type integrationUsage struct {
	repo     *sqliteadapter.UsageRepository
	service  *usageapp.Service
	recorder *integrationSanitizingUsageRecorder
}

func newIntegrationUsage(
	t *testing.T,
	cfg *integrationConfig,
	db *sqliteadapter.DB,
	settingsSvc *settingsapp.Service,
) *integrationUsage {
	t.Helper()
	repo := sqliteadapter.NewUsageRepository(db)
	service := usageapp.NewService(repo)
	adapter := newUsageAdapter(service, settingsSvc, integrationLogger(t, cfg))
	recorder := &integrationSanitizingUsageRecorder{cfg: cfg, inner: adapter}
	return &integrationUsage{repo: repo, service: service, recorder: recorder}
}

// integrationSanitizingUsageRecorder redacts configured secret values from
// provider-controlled metadata before the real usage adapter persists it.
type integrationSanitizingUsageRecorder struct {
	cfg   *integrationConfig
	inner *usageAdapter
}

var (
	_ convports.UsageRecorder  = (*integrationSanitizingUsageRecorder)(nil)
	_ voiceports.UsageRecorder = (*integrationSanitizingUsageRecorder)(nil)
)

func (r *integrationSanitizingUsageRecorder) RecordUsage(
	ctx context.Context,
	conversationID convdomain.ConversationID,
	messageID convdomain.MessageID,
	entries []convports.UsageEntry,
) error {
	if r == nil || r.inner == nil {
		return nil
	}
	if len(entries) > 0 {
		secrets := integrationSecretValues(r.cfg)
		sanitized := make([]convports.UsageEntry, len(entries))
		copy(sanitized, entries)
		for i := range sanitized {
			sanitized[i].Tool = redactIntegrationSecrets(sanitized[i].Tool, secrets)
		}
		entries = sanitized
	}
	return r.inner.RecordUsage(ctx, conversationID, messageID, entries)
}

func (r *integrationSanitizingUsageRecorder) RecordSpeechUsage(
	ctx context.Context,
	entry voiceports.SpeechUsageEntry,
) error {
	if r == nil || r.inner == nil {
		return nil
	}
	return r.inner.RecordSpeechUsage(ctx, entry)
}

func (r *integrationSanitizingUsageRecorder) RecordDecisionUsage(
	ctx context.Context,
	entry voiceports.DecisionUsageEntry,
) error {
	if r == nil || r.inner == nil {
		return nil
	}
	entry.Detail = sanitizeIntegrationDecisionDetail(r.cfg, entry.Detail)
	return r.inner.RecordDecisionUsage(ctx, entry)
}

func sanitizeIntegrationDecisionDetail(
	cfg *integrationConfig,
	detail *voiceports.DecisionDetail,
) *voiceports.DecisionDetail {
	if detail == nil {
		return nil
	}
	secrets := integrationSecretValues(cfg)
	out := &voiceports.DecisionDetail{
		QuestionKey: redactIntegrationSecrets(detail.QuestionKey, secrets),
		ModelChoice: redactIntegrationSecrets(detail.ModelChoice, secrets),
		Refusal:     redactIntegrationSecrets(detail.Refusal, secrets),
		ResponseID:  redactIntegrationSecrets(detail.ResponseID, secrets),
		Model:       redactIntegrationSecrets(detail.Model, secrets),
		Provider:    redactIntegrationSecrets(detail.Provider, secrets),
		Effective:   redactIntegrationSecrets(detail.Effective, secrets),
		Fallback:    redactIntegrationSecrets(detail.Fallback, secrets),
		Response:    redactIntegrationJSON(detail.Response, secrets),
	}
	if detail.Confidence != nil {
		confidence := *detail.Confidence
		out.Confidence = &confidence
	}
	if detail.Threshold != nil {
		threshold := *detail.Threshold
		out.Threshold = &threshold
	}
	if detail.Probabilities != nil {
		probabilities := make(map[string]float64, len(detail.Probabilities))
		for key, probability := range detail.Probabilities {
			probabilities[redactIntegrationSecrets(key, secrets)] = probability
		}
		out.Probabilities = probabilities
	}
	return out
}

func newIntegrationConversation(
	t *testing.T,
	cfg *integrationConfig,
	registries *integrationRegistries,
	settingsSvc *settingsapp.Service,
	deps engines.BuildDeps,
	db *sqliteadapter.DB,
	usageRecorder convports.UsageRecorder,
) (*conversationapp.Service, *sqliteadapter.ConversationRepository) {
	t.Helper()
	logger := integrationLogger(t, cfg)
	repo := sqliteadapter.NewConversationRepository(db)
	provider := &settingsProfileProvider{settings: settingsSvc}
	chatFactory := &registryFactory[convports.ChatModel]{
		registry: registries.llm,
		lookup:   settingsSvc,
		kind:     engines.EngineLLM,
		deps:     deps,
	}
	svc := conversationapp.NewService(
		repo,
		chatFactory,
		provider,
		conversationapp.WithLogger(logger),
		conversationapp.WithUsageRecorder(usageRecorder),
		conversationapp.WithReplyPreferences(provider),
	)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), integrationCleanupWindow)
		defer cancel()
		if err := svc.Shutdown(ctx); err != nil {
			t.Errorf("integration: shutdown conversation service: %v", err)
		}
	})
	return svc, repo
}

type integrationReplyResult struct {
	events []conversationapp.ReplyEvent
	err    error
}

func collectIntegrationReply(
	t *testing.T,
	cfg *integrationConfig,
	stream conversationapp.ReplyStream,
	cancelGeneration func(context.Context) error,
) []conversationapp.ReplyEvent {
	t.Helper()
	resultCh := make(chan integrationReplyResult, 1)
	go func() {
		var events []conversationapp.ReplyEvent
		for {
			ev, err := stream.Recv()
			if err != nil {
				resultCh <- integrationReplyResult{events: events, err: err}
				return
			}
			events = append(events, ev)
		}
	}()
	timer := time.NewTimer(integrationReplyTimeout)
	defer timer.Stop()
	select {
	case result := <-resultCh:
		if errors.Is(result.err, io.EOF) {
			result.err = nil
		}
		if result.err != nil {
			t.Fatalf("reply stream Recv: %s", integrationSafeError(cfg, result.err))
		}
		return result.events
	case <-timer.C:
		if cancelGeneration != nil {
			ctx, cancel := context.WithTimeout(context.Background(), integrationCleanupWindow)
			_ = cancelGeneration(ctx)
			cancel()
		}
		_ = stream.Close()
		t.Fatalf("reply stream timed out after %s", integrationReplyTimeout)
		return nil
	}
}

func requireCompletedReplyEvents(
	t *testing.T,
	cfg *integrationConfig,
	events []conversationapp.ReplyEvent,
) (text string, messageID convdomain.MessageID) {
	t.Helper()
	var (
		sawStarted bool
		delta      strings.Builder
		done       *conversationapp.ReplyEvent
	)
	for i := range events {
		ev := events[i]
		switch ev.Kind {
		case conversationapp.ReplyStarted:
			sawStarted = true
			if ev.MessageID != "" {
				messageID = ev.MessageID
			}
		case conversationapp.ReplyDelta:
			delta.WriteString(ev.Delta)
			if ev.MessageID != "" {
				messageID = ev.MessageID
			}
		case conversationapp.ReplyDone:
			done = &events[i]
			if ev.MessageID != "" {
				messageID = ev.MessageID
			}
		case conversationapp.ReplyFailed:
			t.Fatalf("reply failed: %s", integrationSafeError(cfg, ev.Err))
		case conversationapp.ReplyCancelled:
			t.Fatalf("reply cancelled unexpectedly")
		}
	}
	require.True(t, sawStarted, "reply started event")
	require.NotNil(t, done, "reply done event")
	text = strings.TrimSpace(done.Text)
	if text == "" {
		text = strings.TrimSpace(delta.String())
	}
	require.NotEmpty(t, text, "reply text")
	require.NotEmpty(t, messageID, "reply message id")
	return text, messageID
}

func waitForIntegrationUsage(
	t *testing.T,
	repo *sqliteadapter.UsageRepository,
	conversationID string,
	timeout time.Duration,
	ready func(records []usagedomain.Record) bool,
) []usagedomain.Record {
	t.Helper()
	var records []usagedomain.Record
	require.Eventually(t, func() bool {
		got, err := repo.ListByConversation(context.Background(), conversationID)
		if err != nil {
			return false
		}
		records = got
		return ready(got)
	}, timeout, 20*time.Millisecond, "usage ledger records for conversation %s", conversationID)
	return records
}

func requireMessageByRole(
	t *testing.T,
	conv convdomain.Conversation,
	role convdomain.Role,
) convdomain.Message {
	t.Helper()
	for _, msg := range conv.Messages() {
		if msg.Role() == role {
			return msg
		}
	}
	require.FailNowf(t, "missing message", "conversation has no %s message", role)
	return convdomain.Message{}
}
