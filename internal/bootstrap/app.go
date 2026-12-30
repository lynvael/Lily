// Package bootstrap is the composition root: it wires configuration,
// adapters, engine registries, application services and the Wails UI.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	lily "github.com/lynvael/Lily"
	sqliteadapter "github.com/lynvael/Lily/adapters/persistence/sqlite"
	settingsfile "github.com/lynvael/Lily/adapters/settings/file"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	"github.com/lynvael/Lily/internal/mcp"
	"github.com/lynvael/Lily/internal/platform/config"
	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/platform/logging"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	"github.com/lynvael/Lily/internal/tools"
	"github.com/lynvael/Lily/internal/ui"
	usageapp "github.com/lynvael/Lily/internal/usage/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

const shutdownTimeout = 5 * time.Second

// Run builds the application graph, starts the Wails desktop app and blocks
// until shutdown. Canceling ctx requests a graceful application quit.
func Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("bootstrap: config: %w", err)
	}
	stderrLogger, level := logging.New(cfg.LogLevel)
	logger := stderrLogger
	var logCloser io.Closer
	logPath, logPathErr := config.LogFilePath()
	if logPathErr != nil {
		stderrLogger.Warn("bootstrap: resolve log file path", "error", logPathErr)
	} else if fileLogger, fileLevel, closer, err := logging.NewWithFile(cfg.LogLevel, logPath); err != nil {
		stderrLogger.Warn("bootstrap: open log file, using stderr only", "path", logPath, "error", err)
	} else {
		logger = fileLogger
		level = fileLevel
		logCloser = closer
	}
	slog.SetDefault(logger)
	if logCloser != nil {
		defer func() {
			if err := logCloser.Close(); err != nil {
				stderrLogger.Warn("bootstrap: close log file", "error", err)
			}
			slog.SetDefault(stderrLogger)
		}()
	}

	secretStore, err := newSecretStore()
	if err != nil {
		return err
	}

	db, err := sqliteadapter.Open(ctx, cfg.DBPath)
	if err != nil {
		return fmt.Errorf("bootstrap: open database: %w", err)
	}

	var (
		shutdownOnce sync.Once
		shutdownErr  error
		closeVoice   voiceCloser = noopVoiceCloser
		chatSvc      *conversationapp.Service
		mcpMgr       *mcp.Manager
	)
	shutdown := func() error {
		shutdownOnce.Do(func() {
			var errs []error
			voiceCtx, cancelVoice := context.WithTimeout(context.Background(), shutdownTimeout)
			if err := closeVoice(voiceCtx); err != nil {
				errs = append(errs, fmt.Errorf("bootstrap: close voice: %w", err))
			}
			cancelVoice()
			if chatSvc != nil {
				convCtx, cancelConv := context.WithTimeout(context.Background(), shutdownTimeout)
				if err := chatSvc.Shutdown(convCtx); err != nil {
					errs = append(errs, fmt.Errorf("bootstrap: shutdown conversations: %w", err))
				}
				cancelConv()
			}
			if mcpMgr != nil {
				mcpCtx, cancelMCP := context.WithTimeout(context.Background(), shutdownTimeout)
				if err := mcpMgr.Close(mcpCtx); err != nil {
					errs = append(errs, fmt.Errorf("bootstrap: close MCP: %w", err))
				}
				cancelMCP()
			}
			if err := db.Close(); err != nil {
				errs = append(errs, fmt.Errorf("bootstrap: close database: %w", err))
			}
			shutdownErr = errors.Join(errs...)
			if shutdownErr != nil {
				logger.Warn("bootstrap: shutdown", "error", shutdownErr)
			}
		})
		return shutdownErr
	}
	defer func() { _ = shutdown() }()

	if ctx.Err() != nil {
		return nil
	}
	if err := db.Migrate(ctx); err != nil {
		return fmt.Errorf("bootstrap: migrate database: %w", err)
	}

	convRepo := sqliteadapter.NewDialogueRepository(db)
	usageRepo := sqliteadapter.NewUsageRepository(db)
	usageSvc := usageapp.NewService(usageRepo)
	voiceSpool := prepareVoiceEventSpool(ctx, db, logger)

	llmRegistry, err := newLLMRegistry()
	if err != nil {
		return err
	}
	sttRegistry, err := newSTTRegistry()
	if err != nil {
		return err
	}
	ttsRegistry, err := newTTSRegistry()
	if err != nil {
		return err
	}
	decisionRegistry, err := newDecisionRegistry()
	if err != nil {
		return err
	}
	catalog := &engineCatalog{
		llm:      llmRegistry,
		stt:      sttRegistry,
		tts:      ttsRegistry,
		decision: decisionRegistry,
	}
	buildDeps := engines.BuildDeps{
		HTTPClient: httpx.NewClient(),
		Logger:     logger,
		Secrets:    &engineSecretResolver{store: secretStore},
	}

	configDir, err := config.DefaultConfigDir()
	if err != nil {
		return fmt.Errorf("bootstrap: config dir: %w", err)
	}
	settingsSvc := settingsapp.New(
		settingsfile.New(filepath.Join(configDir, "settings.json")),
		settingsfile.NewProfileStore(filepath.Join(configDir, "profiles.json")),
		catalog,
		&secretStoreAdapter{store: secretStore},
		settingsapp.WithLogger(logger),
	)
	if err := settingsSvc.Load(ctx); err != nil {
		return fmt.Errorf("bootstrap: load settings: %w", err)
	}
	usageRecorder := newUsageAdapter(usageSvc, settingsSvc, logger)

	chatFactory := &registryFactory[convports.ChatModel]{
		registry: llmRegistry,
		lookup:   settingsSvc,
		kind:     engines.EngineLLM,
		deps:     buildDeps,
	}
	transcriberFactory := &registryFactory[voiceports.Transcriber]{
		registry: sttRegistry,
		lookup:   settingsSvc,
		kind:     engines.EngineSTT,
		deps:     buildDeps,
	}
	synthesizerFactory := &registryFactory[voiceports.Synthesizer]{
		registry: ttsRegistry,
		lookup:   settingsSvc,
		kind:     engines.EngineTTS,
		deps:     buildDeps,
	}
	decisionFactory := &registryFactory[lilyports.DecisionModel]{
		registry: decisionRegistry,
		lookup:   settingsSvc,
		kind:     engines.EngineDecision,
		deps:     buildDeps,
	}

	baseTools := tools.NewRegistry[conversationapp.ReplyEvent]()
	reservedTools := make([]string, 0)
	for _, definition := range baseTools.Definitions() {
		reservedTools = append(reservedTools, definition.Name)
	}
	mcpManager := mcp.New(settingsSvc, logger, reservedTools...)
	if err := mcpManager.Start(ctx); err != nil {
		logger.Warn("bootstrap: start MCP", "error", err)
	}
	mcpMgr = mcpManager

	profileProvider := &settingsProfileProvider{settings: settingsSvc}
	chatSvc = conversationapp.NewService(
		convRepo,
		chatFactory,
		profileProvider,
		newToolExecutor(newCombinedToolRegistry(baseTools, mcpManager)),
		conversationapp.WithLogger(logger),
		conversationapp.WithUsageRecorder(usageRecorder),
		conversationapp.WithReplyPreferences(profileProvider),
	)
	if err := chatSvc.RecoverInterrupted(ctx); err != nil {
		return fmt.Errorf("bootstrap: recover interrupted replies: %w", err)
	}
	lilySvc, err := newLilyService(chatSvc, settingsSvc, decisionFactory, logger)
	if err != nil {
		return fmt.Errorf("bootstrap: lily: %w", err)
	}

	emitter := &appEmitter{}
	replySink := ui.NewReplyEventSink(emitter, usageSvc)
	coordinator := newTurnCoordinator(chatSvc, lilySvc, replySink, logger)
	voiceBackend, newCloser := newVoiceBackend(ctx, voiceDependencies{
		logger:        logger,
		transcribers:  transcriberFactory,
		synthesizers:  synthesizerFactory,
		settings:      settingsSvc,
		conversations: newDialogueAdapter(coordinator),
		interruptions: newLilyInterruption(lilySvc),
		emitter:       emitter,
		spool:         voiceSpool,
		usage:         usageRecorder,
	})
	attachCoordinatorVoice(coordinator, voiceBackend)
	closeVoice = newCloser

	chatService := ui.NewChatService(newChatBackend(coordinator), emitter, ui.WithMessageCosts(usageSvc))
	settingsService := ui.NewSettingsService(
		wrapSettingsWithVoiceReconcile(settingsSvc, voiceBackend, logger),
		ui.WithArbiterDefaultPrompt(lilydomain.DefaultDecisionSystemPrompt),
		ui.WithArbiterRetortDefaultPrompt(lilydomain.DefaultRetortPrompt),
	)
	profilesService := ui.NewProfilesService(settingsSvc)
	instructionsService := ui.NewInstructionsService(settingsSvc)
	mcpService := ui.NewMCPService(newMCPUIAdapter(mcpManager))
	voiceService := ui.NewVoiceService(voiceBackend)
	usageService := ui.NewUsageService(usageSvc, ui.WithHistoryReader(coordinator))

	var journalReader *logging.Reader
	if logPathErr == nil {
		journalReader = logging.NewReader(logPath)
	}
	journalHost := &wailsJournalHost{}
	journalOrchestrator := newJournalWindowOrchestrator(journalHost, journalHost, journalHost.Quit)
	journalBackend := newJournalAdapter(journalReader, level, cfg.LogLevelSource, journalOrchestrator)
	journalService := ui.NewJournalService(journalBackend)

	registerEvents()

	if ctx.Err() != nil {
		logger.Info("bootstrap: shutdown requested before application start")
		return nil
	}
	// main owns OS signals from startup; the watcher forwards context
	// cancellation to Wails once its platform app exists.
	watcher := &shutdownWatcher{ctx: ctx}
	wailsApp := application.New(application.Options{
		Name:        "Lily",
		Description: "AI chat assistant",
		Services: []application.Service{
			application.NewService(chatService),
			application.NewService(settingsService),
			application.NewService(profilesService),
			application.NewService(instructionsService),
			application.NewService(mcpService),
			application.NewService(voiceService),
			application.NewService(usageService),
			application.NewService(journalService),
			application.NewService(watcher),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(lily.Assets),
		},
		// Wails logs binding-call arguments/results (the Journal poll's rows
		// would be logged and returned again) and per-request noise; stay silent.
		Logger:                      slog.New(slog.DiscardHandler),
		DisableDefaultSignalHandler: true,
		OnShutdown: func() {
			_ = shutdown()
		},
	})
	watcher.app = wailsApp
	emitter.setApp(wailsApp)
	journalHost.setApp(wailsApp)

	mainWindow := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Lily",
		Width:  1200,
		Height: 800,
	})
	journalOrchestrator.AttachMainWindow(&wailsMainWindow{window: mainWindow})

	logger.Info("lily starting", "db", cfg.DBPath)
	return wailsApp.Run()
}

// prepareVoiceEventSpool creates the persistent voice event spool and clears
// records left by a previous process so stale events are never replayed.
func prepareVoiceEventSpool(
	ctx context.Context,
	db *sqliteadapter.DB,
	logger *slog.Logger,
) voiceports.EventSpool {
	spool := sqliteadapter.NewEventSpool(db)
	clearCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := spool.Clear(clearCtx); err != nil && logger != nil {
		logger.Warn("bootstrap: clear voice event spool", "error", err)
	}
	return spool
}

func registerEvents() {
	application.RegisterEvent[ui.ReplyStartedPayload](ui.EventReplyStarted)
	application.RegisterEvent[ui.ReplyDeltaPayload](ui.EventReplyDelta)
	application.RegisterEvent[ui.ReplyReasoningPayload](ui.EventReplyReasoning)
	application.RegisterEvent[ui.ReplyToolCallPayload](ui.EventReplyTool)
	application.RegisterEvent[ui.ReplyActivityPayload](ui.EventReplyActivity)
	application.RegisterEvent[ui.ReplyDonePayload](ui.EventReplyDone)
	application.RegisterEvent[ui.ReplyFailedPayload](ui.EventReplyFailed)
	application.RegisterEvent[ui.ReplyCancelledPayload](ui.EventReplyCancelled)
	application.RegisterEvent[ui.VoiceStatePayload](ui.EventVoiceState)
	application.RegisterEvent[ui.VoiceTranscriptPayload](ui.EventVoiceTranscript)
	application.RegisterEvent[ui.VoiceInterruptionPayload](ui.EventVoiceInterruption)
	application.RegisterEvent[ui.VoiceMicLevelPayload](ui.EventVoiceMicLevel)
}

// settingsProfileProvider adapts settings/app to conversation/ports.ProfileProvider
// and conversation/ports.ReplyPreferences.
type settingsProfileProvider struct {
	settings *settingsapp.Service
}

var (
	_ convports.ProfileProvider  = (*settingsProfileProvider)(nil)
	_ convports.ReplyPreferences = (*settingsProfileProvider)(nil)
)

func (p *settingsProfileProvider) ActiveModelProfile(ctx context.Context) (convdomain.ModelProfile, error) {
	settings, err := p.settings.Get(ctx)
	if err != nil {
		return convdomain.ModelProfile{}, fmt.Errorf("bootstrap: active model profile: %w", err)
	}
	return settings.DefaultModel(), nil
}

const preserveThinkingTimeout = 2 * time.Second

func (p *settingsProfileProvider) PreserveThinking(ctx context.Context) (bool, error) {
	if preserve, ok := p.settings.PreserveThinkingSnapshot(); ok {
		return preserve, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, preserveThinkingTimeout)
		defer cancel()
	}
	// The snapshot covers every loaded service; this fallback only runs before
	// the first load and stays bounded by the context deadline.
	type result struct {
		preserve bool
		err      error
	}
	done := make(chan result, 1)
	go func() {
		settings, err := p.settings.Get(ctx)
		if err != nil {
			done <- result{err: fmt.Errorf("bootstrap: preserve thinking preference: %w", err)}
			return
		}
		done <- result{preserve: settings.PreserveThinking()}
	}()
	select {
	case res := <-done:
		return res.preserve, res.err
	case <-ctx.Done():
		return false, fmt.Errorf("bootstrap: preserve thinking preference: %w", ctx.Err())
	}
}

// voicePreferenceReconciler is the narrow voice-backend capability invoked
// after a committed voice capability setting changes. Unavailable backends do
// not implement it.
type voicePreferenceReconciler interface {
	ApplyVoicePreferences(ctx context.Context) error
}

// voiceReconcilingSettings runs the voice reconciliation after a successful
// capability write; the settings writer lock is already released by then.
type voiceReconcilingSettings struct {
	ui.SettingsBackend
	voice  any
	logger *slog.Logger
}

func wrapSettingsWithVoiceReconcile(
	settings ui.SettingsBackend,
	voice any,
	logger *slog.Logger,
) ui.SettingsBackend {
	if logger == nil {
		logger = slog.Default()
	}
	return &voiceReconcilingSettings{
		SettingsBackend: settings,
		voice:           voice,
		logger:          logger,
	}
}

func (w *voiceReconcilingSettings) UpdateMicrophoneEnabled(ctx context.Context, enabled bool) error {
	if err := w.SettingsBackend.UpdateMicrophoneEnabled(ctx, enabled); err != nil {
		return err
	}
	w.reconcileVoicePreferences(ctx, "microphoneEnabled")
	return nil
}

func (w *voiceReconcilingSettings) UpdateLilyVoiceEnabled(ctx context.Context, enabled bool) error {
	if err := w.SettingsBackend.UpdateLilyVoiceEnabled(ctx, enabled); err != nil {
		return err
	}
	w.reconcileVoicePreferences(ctx, "lilyVoiceEnabled")
	return nil
}

func (w *voiceReconcilingSettings) reconcileVoicePreferences(ctx context.Context, field string) {
	reconciler, ok := w.voice.(voicePreferenceReconciler)
	if !ok {
		return
	}
	if err := reconciler.ApplyVoicePreferences(ctx); err != nil {
		if w.logger != nil {
			w.logger.Warn("bootstrap: reconcile voice preferences", "field", field, "error", err)
		}
	}
}

// appEmitter forwards UI events to the Wails application once it exists.
type appEmitter struct {
	mu  sync.Mutex
	app *application.App
}

func (e *appEmitter) setApp(app *application.App) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.app = app
}

func (e *appEmitter) Emit(name string, data any) {
	e.mu.Lock()
	app := e.app
	e.mu.Unlock()
	if app != nil {
		app.Event.Emit(name, data)
	}
}
