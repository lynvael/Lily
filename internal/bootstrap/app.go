// Package bootstrap is the composition root: it wires configuration,
// adapters, engine registries, application services and the Wails UI.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	lily "github.com/lynvael/Lily"
	"github.com/lynvael/Lily/adapters/llm/openai"
	sqliteadapter "github.com/lynvael/Lily/adapters/persistence/sqlite"
	settingsfile "github.com/lynvael/Lily/adapters/settings/file"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/config"
	"github.com/lynvael/Lily/internal/platform/logging"
	"github.com/lynvael/Lily/internal/platform/secrets"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	"github.com/lynvael/Lily/internal/ui"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

const shutdownTimeout = 5 * time.Second

// Run builds the application graph, starts the Wails desktop app and blocks
// until shutdown.
func Run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("bootstrap: config: %w", err)
	}
	logger := logging.New(cfg.LogLevel)
	slog.SetDefault(logger)

	resolver, err := secrets.New(config.EnvFilePath())
	if err != nil {
		return fmt.Errorf("bootstrap: secrets: %w", err)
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

	if err := db.Migrate(ctx); err != nil {
		return fmt.Errorf("bootstrap: migrate database: %w", err)
	}

	convRepo := sqliteadapter.NewConversationRepository(db)
	voiceSpool := prepareVoiceEventSpool(ctx, db, logger)

	llmRegistry, err := newLLMRegistry()
	if err != nil {
		return err
	}
	buildDeps := engines.BuildDeps{
		HTTPClient: &http.Client{},
		Logger:     logger,
		Secrets:    resolver,
	}
	chatFactory := &registryChatFactory{
		registry: llmRegistry,
		profiles: cfg.LLM,
		deps:     buildDeps,
	}

	configDir, err := config.DefaultConfigDir()
	if err != nil {
		return fmt.Errorf("bootstrap: config dir: %w", err)
	}
	settingsSvc := settingsapp.New(
		settingsfile.New(filepath.Join(configDir, "settings.json")),
		settingsapp.WithLogger(logger),
		settingsapp.WithProfileLookup(profileLookup(cfg)),
	)

	chatSvc = conversationapp.NewService(
		convRepo,
		chatFactory,
		&settingsProfileProvider{settings: settingsSvc},
		conversationapp.WithLogger(logger),
	)
	if err := chatSvc.RecoverInterruptedGenerations(ctx); err != nil {
		return fmt.Errorf("bootstrap: recover interrupted replies: %w", err)
	}

	emitter := &appEmitter{}
	voiceBackend, newCloser := newVoiceBackend(ctx, voiceDependencies{
		cfg:           cfg,
		logger:        logger,
		buildDeps:     buildDeps,
		chatModels:    chatFactory,
		settings:      settingsSvc,
		conversations: &dialogueAdapter{service: chatSvc},
		emitter:       emitter,
		spool:         voiceSpool,
	})
	closeVoice = newCloser

	chatService := ui.NewChatService(chatSvc, emitter)
	settingsService := ui.NewSettingsService(
		settingsSvc,
		llmProfileSource(cfg),
		ui.WithSTTProfileSource(audioProfileSource(cfg, engines.EngineSTT)),
		ui.WithTTSProfileSource(audioProfileSource(cfg, engines.EngineTTS)),
	)
	voiceService := ui.NewVoiceService(voiceBackend)

	registerEvents()

	wailsApp := application.New(application.Options{
		Name:        "Lily",
		Description: "AI chat assistant",
		Services: []application.Service{
			application.NewService(chatService),
			application.NewService(settingsService),
			application.NewService(voiceService),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(lily.Assets),
		},
		Logger: logger,
		OnShutdown: func() {
			_ = shutdown()
		},
	})
	emitter.setApp(wailsApp)

	wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Lily",
		Width:  1200,
		Height: 800,
	})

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

func newLLMRegistry() (*engines.Registry[convports.ChatModel], error) {
	registry := engines.NewRegistry[convports.ChatModel](engines.EngineLLM)
	if err := registry.Register(openai.LLMDescriptor(), openai.NewChatModel); err != nil {
		return nil, fmt.Errorf("bootstrap: register openai llm: %w", err)
	}
	return registry, nil
}

func registerEvents() {
	application.RegisterEvent[ui.ReplyDeltaPayload](ui.EventReplyDelta)
	application.RegisterEvent[ui.ReplyDonePayload](ui.EventReplyDone)
	application.RegisterEvent[ui.ReplyFailedPayload](ui.EventReplyFailed)
	application.RegisterEvent[ui.ReplyCancelledPayload](ui.EventReplyCancelled)
	application.RegisterEvent[ui.ConversationCreatedPayload](ui.EventConversationCreated)
	application.RegisterEvent[ui.VoiceStatePayload](ui.EventVoiceState)
	application.RegisterEvent[ui.VoiceTranscriptPayload](ui.EventVoiceTranscript)
	application.RegisterEvent[ui.VoiceInterruptionPayload](ui.EventVoiceInterruption)
}

// registryChatFactory builds chat models from the engine registry by profile ID.
type registryChatFactory struct {
	registry *engines.Registry[convports.ChatModel]
	profiles []engines.Profile
	deps     engines.BuildDeps
}

func (f *registryChatFactory) Build(ctx context.Context, profileID engines.ProfileID) (convports.ChatModel, error) {
	for _, profile := range f.profiles {
		if profile.ID == profileID {
			return f.registry.Build(ctx, profile, f.deps)
		}
	}
	return nil, fmt.Errorf("bootstrap: unknown llm profile %q", profileID)
}

// settingsProfileProvider adapts settings/app to conversation/ports.ProfileProvider.
type settingsProfileProvider struct {
	settings *settingsapp.Service
}

func (p *settingsProfileProvider) ActiveModelProfile(ctx context.Context) (convdomain.ModelProfile, error) {
	settings, err := p.settings.Get(ctx)
	if err != nil {
		return convdomain.ModelProfile{}, fmt.Errorf("bootstrap: active model profile: %w", err)
	}
	return settings.DefaultModel(), nil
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

func profileLookup(cfg *config.Config) settingsapp.ProfileLookup {
	return func(_ context.Context, kind engines.EngineType, id engines.ProfileID) error {
		for _, profile := range profilesFor(cfg, kind) {
			if profile.ID == id {
				return nil
			}
		}
		return fmt.Errorf("profile %q not found in config", id)
	}
}

func llmProfileSource(cfg *config.Config) ui.LLMProfileSource {
	return func(_ context.Context) ([]engines.Profile, error) {
		return cfg.LLM, nil
	}
}

func audioProfileSource(cfg *config.Config, kind engines.EngineType) ui.AudioProfileSource {
	return func(_ context.Context) ([]engines.Profile, error) {
		return profilesFor(cfg, kind), nil
	}
}

func profilesFor(cfg *config.Config, kind engines.EngineType) []engines.Profile {
	switch kind {
	case engines.EngineLLM:
		return cfg.LLM
	case engines.EngineSTT:
		return cfg.STT
	case engines.EngineTTS:
		return cfg.TTS
	default:
		return nil
	}
}
