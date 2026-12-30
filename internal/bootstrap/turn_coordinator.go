package bootstrap

import (
	"log/slog"

	chatui "github.com/lynvael/Lily/internal/bootstrap/internal/chatui"
	dialogueadapter "github.com/lynvael/Lily/internal/bootstrap/internal/dialogue"
	lilyadapter "github.com/lynvael/Lily/internal/bootstrap/internal/lily"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	"github.com/lynvael/Lily/internal/turns"
	"github.com/lynvael/Lily/internal/ui"
)

type replyEventHandler = dialogueadapter.Handler

var (
	_ turns.Subscriber    = (*chatui.Subscriber)(nil)
	_ turns.Subscriber    = (*dialogueadapter.Subscriber)(nil)
	_ turns.SpeechRetirer = (*dialogueadapter.Subscriber)(nil)
)

// turnCoordinator wires the standalone turn coordinator to Lily, conversation,
// the UI reply sink and the voice subscriber.
type turnCoordinator struct {
	*turns.Coordinator
	voice *dialogueadapter.Subscriber
}

func newTurnCoordinator(
	conversations *conversationapp.Service,
	lily *lilyapp.Service[conversationapp.ReplyStream],
	uiSink *ui.ReplyEventSink,
	logger *slog.Logger,
) *turnCoordinator {
	uiSubscriber := chatui.NewSubscriber(uiSink)
	voice := dialogueadapter.NewSubscriber()
	coordinator := turns.NewWithAppender(
		lilyadapter.NewTurnStarter(lily),
		conversations,
		conversations,
		logger,
		uiSubscriber,
		voice,
	)
	return &turnCoordinator{Coordinator: coordinator, voice: voice}
}

func (c *turnCoordinator) setVoice(handler replyEventHandler) {
	c.voice.SetHandler(handler)
}

// attachCoordinatorVoice connects the shared reply reader to a voice backend
// that supports reply events (text and voice turns share the same stream).
func attachCoordinatorVoice(coordinator *turnCoordinator, backend ui.VoiceBackend) bool {
	if coordinator == nil || backend == nil {
		return false
	}
	handler, ok := backend.(replyEventHandler)
	if !ok {
		return false
	}
	coordinator.setVoice(handler)
	return true
}
