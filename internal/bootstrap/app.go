// Package bootstrap is the composition root: it wires configuration,
// adapters, engine registries, application services and the Wails UI.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	lily "github.com/lynvael/Lily"
	sqliteadapter "github.com/lynvael/Lily/adapters/persistence/sqlite"
	settingsfile "github.com/lynvael/Lily/adapters/settings/file"
	chatui "github.com/lynvael/Lily/internal/bootstrap/internal/chatui"
	conversationprefs "github.com/lynvael/Lily/internal/bootstrap/internal/conversationprefs"
	dialogueadapter "github.com/lynvael/Lily/internal/bootstrap/internal/dialogue"
	enginecatalog "github.com/lynvael/Lily/internal/bootstrap/internal/enginecatalog"
	enginefactory "github.com/lynvael/Lily/internal/bootstrap/internal/enginefactory"
	enginesecrets "github.com/lynvael/Lily/internal/bootstrap/internal/enginesecrets"
	lilyadapter "github.com/lynvael/Lily/internal/bootstrap/internal/lily"
	mcptools "github.com/lynvael/Lily/internal/bootstrap/internal/mcptools"
	mcpui "github.com/lynvael/Lily/internal/bootstrap/internal/mcpui"
	settingssecrets "github.com/lynvael/Lily/internal/bootstrap/internal/settingssecrets"
	toolsexecutor "github.com/lynvael/Lily/internal/bootstrap/internal/toolsexecutor"
	usageadapter "github.com/lynvael/Lily/internal/bootstrap/internal/usage"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/desktop/events"
	"github.com/lynvael/Lily/internal/desktop/journal"
	"github.com/lynvael/Lily/internal/engines"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	"github.com/lynvael/Lily/internal/mcp"
	"github.com/lynvael/Lily/internal/platform/config"
	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/platform/logging"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	"github.com/lynvael/Lily/internal/toolpool"
	"github.com/lynvael/Lily/internal/toolprefs"
	"github.com/lynvael/Lily/internal/ui"
	usageapp "github.com/lynvael/Lily/internal/usage/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
	"github.com/lynvael/Lily/internal/voiceprefs"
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
	catalog := enginecatalog.New(llmRegistry, sttRegistry, ttsRegistry, decisionRegistry)
	buildDeps := engines.BuildDeps{
		HTTPClient: httpx.NewClient(),
		Logger:     logger,
		Secrets:    enginesecrets.New(secretStore),
	}

	configDir, err := config.DefaultConfigDir()
	if err != nil {
		return fmt.Errorf("bootstrap: config dir: %w", err)
	}
	settingsSvc := settingsapp.New(
		settingsfile.New(filepath.Join(configDir, "settings.json")),
		settingsfile.NewProfileStore(filepath.Join(configDir, "profiles.json")),
		catalog,
		settingssecrets.New(secretStore),
		settingsapp.WithLogger(logger),
	)
	if err := settingsSvc.Load(ctx); err != nil {
		return fmt.Errorf("bootstrap: load settings: %w", err)
	}
	usageRecorder := usageadapter.New(usageSvc, settingsSvc, logger)

	chatFactory := enginefactory.New[convports.ChatModel](
		llmRegistry, settingsSvc, engines.EngineLLM, buildDeps,
	)
	transcriberFactory := enginefactory.New[voiceports.Transcriber](
		sttRegistry, settingsSvc, engines.EngineSTT, buildDeps,
	)
	synthesizerFactory := enginefactory.New[voiceports.Synthesizer](
		ttsRegistry, settingsSvc, engines.EngineTTS, buildDeps,
	)
	decisionFactory := enginefactory.New[lilyports.DecisionModel](
		decisionRegistry, settingsSvc, engines.EngineDecision, buildDeps,
	)

	nativeWorkspace := filepath.Join(configDir, "workspace")
	if err := os.MkdirAll(nativeWorkspace, 0o700); err != nil {
		logger.Warn("bootstrap: create native workspace; file tools disabled", "error", err)
		nativeWorkspace = ""
	}
	baseTools := newBaseToolRegistry(nativeWorkspace)
	reservedTools := make([]string, 0)
	for _, definition := range baseTools.Definitions() {
		reservedTools = append(reservedTools, definition.Name)
	}
	mcpManager := mcp.New(settingsSvc, logger, reservedTools...)
	if err := mcpManager.Start(ctx); err != nil {
		logger.Warn("bootstrap: start MCP", "error", err)
	}
	mcpMgr = mcpManager

	toolCoordinator := toolprefs.New(settingsSvc, mcpManager, logger)
	toolRegistry := toolpool.New(
		baseTools,
		newToolAccessProvider(settingsSvc),
		mcptools.NewSource[conversationapp.ReplyEvent](mcpManager),
	)

	profileProvider := conversationprefs.New(settingsSvc)
	chatSvc = conversationapp.NewService(
		convRepo,
		chatFactory,
		profileProvider,
		toolsexecutor.NewExecutor(toolRegistry),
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

	emitter := events.New()
	replySink := ui.NewReplyEventSink(emitter, usageSvc)
	coordinator := newTurnCoordinator(chatSvc, lilySvc, replySink, logger)
	voiceBackend, newCloser := newVoiceBackend(ctx, voiceDependencies{
		logger:        logger,
		transcribers:  transcriberFactory,
		synthesizers:  synthesizerFactory,
		settings:      settingsSvc,
		conversations: dialogueadapter.New(coordinator),
		interruptions: lilyadapter.NewInterruption(lilySvc),
		emitter:       emitter,
		spool:         voiceSpool,
		usage:         usageRecorder,
	})
	attachCoordinatorVoice(coordinator, voiceBackend)
	closeVoice = newCloser

	chatService := ui.NewChatService(chatui.NewBackend(coordinator, chatSvc), emitter, ui.WithMessageCosts(usageSvc))
	voicePreferences := voiceprefs.New(settingsSvc, optionalVoiceReconciler(voiceBackend), logger)
	settingsService := ui.NewSettingsService(
		ui.WithVoicePreferenceWriter(settingsSvc, voicePreferences),
		ui.WithArbiterDefaultPrompt(lilydomain.DefaultDecisionSystemPrompt),
		ui.WithArbiterRetortDefaultPrompt(lilydomain.DefaultRetortPrompt),
	)
	profilesService := ui.NewProfilesService(settingsSvc)
	instructionsService := ui.NewInstructionsService(settingsSvc)
	toolsService := ui.NewToolsService(toolCoordinator)
	mcpService := ui.NewMCPService(mcpui.New(mcpManager))
	voiceService := ui.NewVoiceService(voiceBackend)
	usageService := ui.NewUsageService(usageSvc, ui.WithHistoryReader(chatSvc))

	var journalReader *logging.Reader
	if logPathErr == nil {
		journalReader = logging.NewReader(logPath)
	}
	journalBackend := journal.New(journalReader, level, cfg.LogLevelSource)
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
			application.NewService(toolsService),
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
	emitter.AttachApp(wailsApp)
	journalBackend.AttachApp(wailsApp)

	mainWindow := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Lily",
		Width:  1200,
		Height: 800,
	})
	journalBackend.AttachMainWindow(mainWindow)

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
	application.RegisterEvent[ui.VoiceDraft](ui.EventVoiceDraft)
}
