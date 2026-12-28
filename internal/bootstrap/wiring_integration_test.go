//go:build integration

package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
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

type integrationRedactingHandler struct {
	inner   slog.Handler
	secrets []string
}

var _ slog.Handler = integrationRedactingHandler{}

func (h integrationRedactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h integrationRedactingHandler) Handle(ctx context.Context, record slog.Record) error {
	sanitized := slog.NewRecord(
		record.Time,
		record.Level,
		redactIntegrationSecrets(record.Message, h.secrets),
		record.PC,
	)
	record.Attrs(func(attr slog.Attr) bool {
		sanitized.AddAttrs(redactIntegrationAttr(attr, h.secrets))
		return true
	})
	return h.inner.Handle(ctx, sanitized)
}

func (h integrationRedactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	sanitized := make([]slog.Attr, len(attrs))
	for i, attr := range attrs {
		sanitized[i] = redactIntegrationAttr(attr, h.secrets)
	}
	return integrationRedactingHandler{inner: h.inner.WithAttrs(sanitized), secrets: h.secrets}
}

func (h integrationRedactingHandler) WithGroup(name string) slog.Handler {
	return integrationRedactingHandler{
		inner:   h.inner.WithGroup(redactIntegrationSecrets(name, h.secrets)),
		secrets: h.secrets,
	}
}

func redactIntegrationAttr(attr slog.Attr, secrets []string) slog.Attr {
	attr.Key = redactIntegrationSecrets(attr.Key, secrets)
	attr.Value = redactIntegrationValue(attr.Value, secrets)
	return attr
}

func redactIntegrationValue(value slog.Value, secrets []string) slog.Value {
	resolved := value.Resolve()
	switch resolved.Kind() {
	case slog.KindString:
		return slog.StringValue(redactIntegrationSecrets(resolved.String(), secrets))
	case slog.KindGroup:
		group := resolved.Group()
		sanitized := make([]slog.Attr, len(group))
		for i, attr := range group {
			sanitized[i] = redactIntegrationAttr(attr, secrets)
		}
		return slog.GroupValue(sanitized...)
	default:
		any := resolved.Any()
		if err, ok := any.(error); ok {
			return slog.StringValue(
				redactIntegrationSecrets(integrationFailureCategory(err), secrets),
			)
		}
		if raw, ok := any.([]byte); ok {
			return slog.StringValue(redactIntegrationSecrets(string(raw), secrets))
		}
		rendered := fmt.Sprint(any)
		return slog.StringValue(redactIntegrationSecrets(rendered, secrets))
	}
}

func newIntegrationLogger(w io.Writer, secrets []string) *slog.Logger {
	inner := slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug})
	return slog.New(integrationRedactingHandler{inner: inner, secrets: secrets})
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

func integrationFailureCategory(err error) string {
	switch {
	case err == nil:
		return "no error"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, convports.ErrProviderUnauthorized) ||
		errors.Is(err, voiceports.ErrProviderUnauthorized):
		return "unauthorized"
	case errors.Is(err, convports.ErrRateLimited) ||
		errors.Is(err, voiceports.ErrRateLimited):
		return "rate limited"
	case errors.Is(err, convports.ErrContextLengthExceeded) ||
		errors.Is(err, voiceports.ErrContextLengthExceeded):
		return "context length exceeded"
	case errors.Is(err, convports.ErrUnsupportedCapability) ||
		errors.Is(err, voiceports.ErrUnsupportedCapability):
		return "unsupported capability"
	case errors.Is(err, lilyports.ErrDecisionRefused):
		return "decision refused"
	case errors.Is(err, lilyports.ErrDecisionLowConfidence):
		return "decision low confidence"
	case errors.Is(err, lilyports.ErrInvalidDecisionResponse):
		return "invalid decision response"
	case errors.Is(err, convports.ErrInvalidRequest) ||
		errors.Is(err, voiceports.ErrInvalidRequest) ||
		errors.Is(err, lilyports.ErrInvalidRequest):
		return "invalid request"
	case errors.Is(err, convports.ErrProviderUnavailable) ||
		errors.Is(err, voiceports.ErrProviderUnavailable) ||
		errors.Is(err, lilyports.ErrProviderUnavailable):
		return "provider unavailable"
	case errors.Is(err, lilyports.ErrProviderUnauthorized):
		return "unauthorized"
	case errors.Is(err, lilyports.ErrRateLimited):
		return "rate limited"
	default:
		return "unknown error"
	}
}

func integrationSafeFailure(cfg *integrationConfig, prefix string, err error) string {
	message := fmt.Sprintf("%s: %s", prefix, integrationFailureCategory(err))
	return integrationRedactSecrets(cfg, message)
}

func integrationProfileSubtestName(index int) string {
	return fmt.Sprintf("profile-%d", index+1)
}

func requireIntegrationValueEqual(
	t *testing.T,
	cfg *integrationConfig,
	got, want, label string,
) {
	t.Helper()
	if got == want {
		return
	}
	t.Fatalf(
		"%s mismatch: got %q, want %q",
		label,
		integrationRedactSecrets(cfg, got),
		integrationRedactSecrets(cfg, want),
	)
}

func requireIntegrationNoError(
	t *testing.T,
	cfg *integrationConfig,
	err error,
	message string,
) {
	t.Helper()
	if err == nil {
		return
	}
	t.Fatalf("%s: %s", message, integrationSafeError(cfg, err))
}

type integrationRegistries struct {
	llm      *engines.Registry[convports.ChatModel]
	stt      *engines.Registry[voiceports.Transcriber]
	tts      *engines.Registry[voiceports.Synthesizer]
	decision *engines.Registry[lilyports.DecisionModel]
	catalog  *engineCatalog
}

func buildIntegrationRegistries() (*integrationRegistries, error) {
	llmRegistry, err := newLLMRegistry()
	if err != nil {
		return nil, err
	}
	sttRegistry, err := newSTTRegistry()
	if err != nil {
		return nil, err
	}
	ttsRegistry, err := newTTSRegistry()
	if err != nil {
		return nil, err
	}
	decisionRegistry, err := newDecisionRegistry()
	if err != nil {
		return nil, err
	}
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
	}, nil
}

func newIntegrationRegistries(t *testing.T) *integrationRegistries {
	t.Helper()
	registries, err := buildIntegrationRegistries()
	require.NoError(t, err)
	return registries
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
	requireIntegrationNoError(t, cfg, err, "encode integration profiles")
	requireIntegrationNoError(
		t,
		cfg,
		os.WriteFile(profilesPath, profilesData, 0o600),
		"write integration profiles",
	)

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
			true,
			true,
			15,
			120,
			true,
			"",
			"",
			now,
		)
		requireIntegrationNoError(t, cfg, restoreErr, "restore integration settings")
		settings = restored
	}
	settingsPath := filepath.Join(dir, "settings.json")
	requireIntegrationNoError(
		t,
		cfg,
		settingsfile.New(settingsPath).Save(context.Background(), settings),
		"write integration settings",
	)

	svc := settingsapp.New(
		settingsfile.New(settingsPath),
		settingsfile.NewProfileStore(profilesPath),
		registries.catalog,
		nil,
		settingsapp.WithLogger(integrationLogger(t, cfg)),
	)
	requireIntegrationNoError(t, cfg, svc.Load(context.Background()), "load integration settings")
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
	repo    *sqliteadapter.UsageRepository
	adapter *usageAdapter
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
	return &integrationUsage{repo: repo, adapter: adapter}
}

func newIntegrationConversation(
	t *testing.T,
	cfg *integrationConfig,
	registries *integrationRegistries,
	settingsSvc *settingsapp.Service,
	deps engines.BuildDeps,
	db *sqliteadapter.DB,
	usageRecorder convports.UsageRecorder,
	lilyOpts ...lilyapp.Option,
) (
	*conversationapp.Service,
	*lilyapp.Service[conversationapp.ReplyStream],
	*sqliteadapter.ConversationRepository,
) {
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
	decisionFactory := &registryFactory[lilyports.DecisionModel]{
		registry: registries.decision,
		lookup:   settingsSvc,
		kind:     engines.EngineDecision,
		deps:     deps,
	}
	svc := conversationapp.NewService(
		repo,
		chatFactory,
		provider,
		newToolExecutor(nil),
		conversationapp.WithLogger(logger),
		conversationapp.WithUsageRecorder(usageRecorder),
		conversationapp.WithReplyPreferences(provider),
	)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), integrationCleanupWindow)
		defer cancel()
		if err := svc.Shutdown(ctx); err != nil {
			t.Errorf(
				"integration: shutdown conversation service: %s",
				integrationSafeError(cfg, err),
			)
		}
	})
	lilySvc, err := newLilyService(svc, settingsSvc, decisionFactory, logger, lilyOpts...)
	if err != nil {
		t.Fatalf("integration: build lily service: %s", integrationSafeError(cfg, err))
	}
	return svc, lilySvc, repo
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
			t.Fatal(integrationSafeFailure(cfg, "reply stream Recv failed", result.err))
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
			t.Fatal(integrationSafeFailure(cfg, "reply failed", ev.Err))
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
	if text == "" {
		t.Fatal("reply stream: completed assistant reply text is empty")
	}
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
