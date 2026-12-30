// Package turns coordinates application turns: admission order, a single
// reply-stream reader, voice origin, subscriber fan-out and settlement.
package turns

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

// Starter starts a turn through the provider's send entry.
type Starter interface {
	StartTurn(
		ctx context.Context,
		texts []string,
		directive string,
	) (conversationapp.ReplyStream, error)
}

// Canceller requests cancellation of the active reply by its stable ID.
type Canceller interface {
	CancelReply(ctx context.Context, replyID convdomain.MessageID) error
}

// UserMessageAppender appends completed user messages without a reply.
type UserMessageAppender interface {
	AppendUserMessages(ctx context.Context, texts []string) ([]convdomain.MessageID, error)
}

// EventSubscriber receives every reply event with its turn origin and
// admission sequence.
type EventSubscriber interface {
	HandleReplyEvent(ev conversationapp.ReplyEvent, fromVoice bool, sequence uint64)
}

// SettlementSubscriber receives the stream outcome after a turn ends.
type SettlementSubscriber interface {
	HandleReplySettled(replyID string, err error)
}

// SpeechRetirer retires residual speech for a previous reply before the next
// turn proceeds.
type SpeechRetirer interface {
	RetireReplySpeech(ctx context.Context, replyID string)
}

// Subscriber receives both turn events and settlement.
type Subscriber interface {
	EventSubscriber
	SettlementSubscriber
}

// Coordinator is the single reply-stream reader: it starts turns through the
// starter, dispatches events to subscribers, owns cancellation and serializes
// admission and settlement.
type Coordinator struct {
	starter     Starter
	canceller   Canceller
	appender    UserMessageAppender
	logger      *slog.Logger
	subscribers []Subscriber

	// admitMu serializes accepted turns and user-message appends and keeps
	// voice/turn admission ordered with presentation and settlement of the
	// previous turn.
	admitMu      sync.Mutex
	sequence     uint64
	lastReplyID  string
	lastPumpDone chan struct{}
}

// New creates the turn coordinator over the starter, canceller and subscribers.
func New(
	starter Starter,
	canceller Canceller,
	logger *slog.Logger,
	subscribers ...Subscriber,
) *Coordinator {
	return NewWithAppender(starter, canceller, nil, logger, subscribers...)
}

// NewWithAppender creates the turn coordinator with a user-message appender.
func NewWithAppender(
	starter Starter,
	canceller Canceller,
	appender UserMessageAppender,
	logger *slog.Logger,
	subscribers ...Subscriber,
) *Coordinator {
	if logger == nil {
		logger = slog.Default()
	}
	active := make([]Subscriber, 0, len(subscribers))
	for _, subscriber := range subscribers {
		if subscriber != nil {
			active = append(active, subscriber)
		}
	}
	return &Coordinator{
		starter:     starter,
		canceller:   canceller,
		appender:    appender,
		logger:      logger,
		subscribers: active,
	}
}

func (c *Coordinator) SendText(ctx context.Context, text string) (convdomain.MessageID, error) {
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

func (c *Coordinator) SendVoice(ctx context.Context, texts []string, directive string) (string, error) {
	return c.startTurn(ctx, texts, directive, true)
}

func (c *Coordinator) startTurn(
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
	stream, err := c.starter.StartTurn(ctx, texts, directive)
	if err != nil {
		return "", err
	}
	if previousID != "" {
		for _, subscriber := range c.subscribers {
			if retirer, ok := subscriber.(SpeechRetirer); ok {
				retirer.RetireReplySpeech(context.Background(), previousID)
			}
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

func (c *Coordinator) dispatch(ev conversationapp.ReplyEvent, fromVoice bool, sequence uint64) {
	for _, subscriber := range c.subscribers {
		subscriber.HandleReplyEvent(ev, fromVoice, sequence)
	}
}

func (c *Coordinator) pump(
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
		for _, subscriber := range c.subscribers {
			subscriber.HandleReplySettled(replyID, settlementErr)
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

// AppendUserMessages appends completed user messages atomically after the
// previous reply stream is drained. It takes part in turn admission without
// starting a reply or emitting reply events.
func (c *Coordinator) AppendUserMessages(
	ctx context.Context,
	texts []string,
) ([]convdomain.MessageID, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if c.appender == nil {
		return nil, errors.New("turns: no user message appender")
	}
	c.admitMu.Lock()
	defer c.admitMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if previous := c.lastPumpDone; previous != nil {
		select {
		case <-previous:
			c.lastPumpDone = nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.appender.AppendUserMessages(ctx, texts)
}

func (c *Coordinator) CancelReply(ctx context.Context, replyID convdomain.MessageID) error {
	return c.canceller.CancelReply(ctx, replyID)
}

func isTerminalReplyEvent(kind conversationapp.ReplyEventKind) bool {
	switch kind {
	case conversationapp.ReplyDone, conversationapp.ReplyFailed, conversationapp.ReplyCancelled:
		return true
	default:
		return false
	}
}
