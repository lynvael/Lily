package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	"github.com/lynvael/Lily/internal/ui"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// replyEventHandler is implemented by the voice service so the shared reply
// reader can speak text and STT turns through one path.
type replyEventHandler interface {
	HandleReplyEvent(voiceports.DialogueEvent)
	HandleReplySettled(replyID string, err error)
}

// turnCoordinator is the single reply-stream reader: it starts turns through
// Lily, emits reply.started after the turn is committed, forwards every event
// once to the UI sink and the voice handler, and owns cancellation.
type turnCoordinator struct {
	conversations *conversationapp.Service
	lily          *lilyapp.Service[conversationapp.ReplyStream]
	uiSink        *ui.ReplyEventSink
	logger        *slog.Logger
	voice         replyEventHandler

	// admitMu serializes accepted turns and keeps voice/turn admission
	// ordered with presentation and settlement of the previous turn.
	admitMu      sync.Mutex
	sequence     uint64
	lastReplyID  string
	lastPumpDone chan struct{}
}

func newTurnCoordinator(
	conversations *conversationapp.Service,
	lily *lilyapp.Service[conversationapp.ReplyStream],
	uiSink *ui.ReplyEventSink,
	logger *slog.Logger,
) *turnCoordinator {
	if logger == nil {
		logger = slog.Default()
	}
	return &turnCoordinator{
		conversations: conversations,
		lily:          lily,
		uiSink:        uiSink,
		logger:        logger,
	}
}

func (c *turnCoordinator) setVoice(voice replyEventHandler) {
	c.voice = voice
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

func (c *turnCoordinator) SendText(ctx context.Context, text string) (convdomain.MessageID, error) {
	replyID, err := c.startTurn(ctx, []string{text}, "", false)
	if err != nil {
		return "", err
	}
	id, err := convdomain.ParseMessageID(replyID)
	if err != nil {
		return "", fmt.Errorf("bootstrap: send text: %w", err)
	}
	return id, nil
}

func (c *turnCoordinator) SendVoice(ctx context.Context, texts []string, directive string) (string, error) {
	return c.startTurn(ctx, texts, directive, true)
}

func (c *turnCoordinator) startTurn(
	ctx context.Context,
	texts []string,
	directive string,
	fromVoice bool,
) (string, error) {
	c.admitMu.Lock()
	defer c.admitMu.Unlock()
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	previousID := c.lastReplyID
	stream, err := c.lily.SendMessages(ctx, lilyapp.SendMessagesCommand{
		Texts:     texts,
		Directive: directive,
	})
	if err != nil {
		return "", err
	}
	if previousID != "" && c.voice != nil {
		if retire, ok := c.voice.(interface {
			RetireReplySpeech(context.Context, string)
		}); ok {
			retire.RetireReplySpeech(context.Background(), previousID)
		}
	}
	if previous := c.lastPumpDone; previous != nil {
		<-previous
		c.lastPumpDone = nil
	}
	c.lastReplyID = ""
	first, err := recvReplyEvent(stream)
	if err != nil {
		_ = stream.Close()
		return "", err
	}
	if first.Kind == conversationapp.ReplyFailed {
		_ = stream.Close()
		if first.Err != nil {
			return "", first.Err
		}
		return "", errors.New("reply failed")
	}
	if first.Kind == conversationapp.ReplyCancelled {
		_ = stream.Close()
		return "", errors.New("reply cancelled")
	}
	replyID := string(first.MessageID)
	if replyID == "" {
		_ = stream.Close()
		return "", errors.New("bootstrap: reply started without message id")
	}
	c.sequence++
	sequence := c.sequence
	done := make(chan struct{})
	c.lastPumpDone = done
	c.lastReplyID = replyID
	c.dispatch(first, fromVoice, sequence)
	go c.pump(replyID, stream, fromVoice, sequence, done)
	return replyID, nil
}

func recvReplyEvent(stream conversationapp.ReplyStream) (ev conversationapp.ReplyEvent, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			ev = conversationapp.ReplyEvent{}
			err = fmt.Errorf("bootstrap: reply stream panic: %v", recovered)
		}
	}()
	return stream.Recv()
}

func (c *turnCoordinator) dispatch(ev conversationapp.ReplyEvent, fromVoice bool, sequence uint64) {
	if c.uiSink != nil {
		c.uiSink.EmitReplyEvent(ev)
	}
	if c.voice != nil {
		c.voice.HandleReplyEvent(mapDialogueEventWithOrigin(ev, fromVoice, sequence))
	}
}

func (c *turnCoordinator) pump(
	replyID string,
	stream conversationapp.ReplyStream,
	fromVoice bool,
	sequence uint64,
	done chan<- struct{},
) {
	terminalSeen := false
	settlementErr := error(nil)
	defer func() {
		if recovered := recover(); recovered != nil {
			panicErr := fmt.Errorf("bootstrap: reply stream panic: %v", recovered)
			c.logger.Error("bootstrap: reply stream panic", "message", replyID, "panic", recovered)
			settlementErr = panicErr
			if !terminalSeen {
				c.dispatch(conversationapp.ReplyEvent{
					Kind:      conversationapp.ReplyFailed,
					MessageID: convdomain.MessageID(replyID),
					Err:       panicErr,
				}, fromVoice, sequence)
			}
		}
		_ = stream.Close()
		if c.voice != nil {
			c.voice.HandleReplySettled(replyID, settlementErr)
		}
		close(done)
	}()
	for {
		ev, err := recvReplyEvent(stream)
		if err != nil {
			settlementErr = err
			if !terminalSeen {
				failure := err
				if errors.Is(err, io.EOF) {
					failure = io.ErrUnexpectedEOF
				}
				c.logger.Warn("bootstrap: reply stream error", "message", replyID, "error", failure)
				c.dispatch(conversationapp.ReplyEvent{
					Kind:      conversationapp.ReplyFailed,
					MessageID: convdomain.MessageID(replyID),
					Err:       failure,
				}, fromVoice, sequence)
			}
			return
		}
		if isTerminalReplyEvent(ev.Kind) {
			terminalSeen = true
		}
		c.dispatch(ev, fromVoice, sequence)
	}
}

func (c *turnCoordinator) CancelReply(ctx context.Context, replyID convdomain.MessageID) error {
	return c.conversations.CancelReply(ctx, replyID)
}

func (c *turnCoordinator) GetHistory(
	ctx context.Context,
	query convports.HistoryPageQuery,
) (convports.HistoryPage, error) {
	return c.conversations.GetHistory(ctx, query)
}

func (c *turnCoordinator) LatestAssistantStats(ctx context.Context) (*convdomain.ReplyStats, error) {
	return c.conversations.LatestAssistantStats(ctx)
}

func isTerminalReplyEvent(kind conversationapp.ReplyEventKind) bool {
	switch kind {
	case conversationapp.ReplyDone, conversationapp.ReplyFailed, conversationapp.ReplyCancelled:
		return true
	default:
		return false
	}
}
