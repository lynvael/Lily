package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

// errExchangeOutcomeUnknown marks a commit failure whose outcome could not be
// reconciled against the destination conversation; the generation stops
// without saving either conversation.
var errExchangeOutcomeUnknown = errors.New("conversation: exchange move outcome unknown")

var _ exchangeRequester = (*generationRun)(nil)

// requestCreateConversation is the built-in create_conversation request
// coordinated by the active generation. The first valid call moves the current
// exchange into a fresh destination conversation in one transaction; repeated
// calls return the first destination without another transfer.
func (r *generationRun) requestCreateConversation(
	ctx context.Context,
	title string,
) (createConversationResult, error) {
	if err := ctx.Err(); err != nil {
		return createConversationResult{}, err
	}
	now := r.svc.clock()
	destinationID, err := domain.NewConversationID()
	if err != nil {
		return createConversationResult{}, err
	}
	destination, err := domain.NewConversation(destinationID, normalizeConversationTitle(title), now)
	if err != nil {
		return createConversationResult{}, err
	}
	if r.moved != nil {
		return *r.moved, nil
	}

	result := createConversationResult{
		ConversationID: string(destination.ID()),
		Title:          destination.Title(),
	}
	content, err := json.Marshal(result)
	if err != nil {
		return createConversationResult{}, fmt.Errorf("encode result: %w", err)
	}
	duration := now.Sub(r.activeTool.startedAt)
	if duration < 0 {
		duration = 0
	}

	destinationLock := r.svc.lockConversation(destinationID)
	r.gen.moveMu.Lock()
	if err := ctx.Err(); err != nil {
		r.svc.releaseMoveAttempt(r.gen)
		r.svc.unlockConversation(destinationID, destinationLock)
		return createConversationResult{}, err
	}
	move, err := r.conv.PlanExchangeMove(destination, r.userMessageIDs, r.replyID, now)
	if err == nil {
		// Include the completed create_conversation card in the transfer
		// transaction so a committed creation is never recovered as an
		// unfinished tool call.
		err = move.FinishToolCall(
			r.replyID,
			r.activeTool.index,
			string(content),
			domain.ToolCallCompleted,
			false,
			duration,
			false,
			now,
		)
	}
	if err != nil {
		r.svc.releaseMoveAttempt(r.gen)
		r.svc.unlockConversation(destinationID, destinationLock)
		return createConversationResult{}, err
	}

	if commitErr := r.svc.store.MoveExchange(ctx, move); commitErr != nil {
		committed, reconcileErr := r.svc.moveCommitted(ctx, destinationID, r.replyID, move)
		if reconcileErr != nil {
			r.gen.moveMu.Unlock()
			r.svc.unlockConversation(destinationID, destinationLock)
			r.transferUncertain = fmt.Errorf(
				"%w: %w",
				errExchangeOutcomeUnknown,
				errors.Join(commitErr, reconcileErr),
			)
			return createConversationResult{}, r.transferUncertain
		}
		if !committed {
			r.svc.releaseMoveAttempt(r.gen)
			r.svc.unlockConversation(destinationID, destinationLock)
			return createConversationResult{}, fmt.Errorf("move exchange: %w", commitErr)
		}
	}

	committed := move.Destination()
	originID := r.conv.ID()
	r.svc.mu.Lock()
	if r.svc.gens[originID] == r.gen {
		delete(r.svc.gens, originID)
	}
	r.svc.gens[destinationID] = r.gen
	r.gen.owner = destinationID
	r.gen.pendingAbort = false
	r.svc.mu.Unlock()

	r.conv = committed
	r.ownerID = destinationID
	r.moved = &result
	originLock := r.lock
	r.lock = destinationLock
	r.svc.unlockConversation(originID, originLock)
	r.gen.moveMu.Unlock()

	r.svc.drainEvents(r.conv)
	r.stream.emitCritical(ReplyEvent{
		Kind:                 ReplyConversationCreated,
		ConversationID:       destinationID,
		MessageID:            r.replyID,
		UserMessageIDs:       append([]domain.MessageID(nil), r.userMessageIDs...),
		OriginConversationID: originID,
		OriginDeleted:        move.DeleteOrigin(),
		Title:                committed.Title(),
		Exchange:             committed.Messages(),
	})
	r.toolTransfer = &toolTransfer{duration: duration}
	return result, nil
}

// moveCommitted reconciles a failed commit against the destination: the move
// committed when the destination exists and holds exactly the planned
// exchange. Any other state leaves the outcome unknown.
func (s *Service) moveCommitted(
	ctx context.Context,
	destinationID domain.ConversationID,
	replyID domain.MessageID,
	move domain.ExchangeMove,
) (bool, error) {
	destination, err := s.store.Get(context.WithoutCancel(ctx), destinationID)
	if errors.Is(err, ports.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reconcile destination %s: %w", destinationID, err)
	}
	planned := move.Destination().Messages()
	stored := destination.Messages()
	if len(stored) != len(planned) {
		return false, fmt.Errorf(
			"destination %s holds %d messages, expected %d",
			destinationID,
			len(stored),
			len(planned),
		)
	}
	foundReply := false
	for i := range planned {
		if stored[i].ID() != planned[i].ID() {
			return false, fmt.Errorf(
				"destination %s message %d is %s, expected %s",
				destinationID,
				i,
				stored[i].ID(),
				planned[i].ID(),
			)
		}
		if stored[i].ID() == replyID {
			foundReply = true
		}
	}
	if !foundReply {
		return false, fmt.Errorf("destination %s does not hold reply %s", destinationID, replyID)
	}
	return true, nil
}
