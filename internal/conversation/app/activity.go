package app

import (
	"github.com/lynvael/Lily/internal/conversation/domain"
)

// attachActivityUpdates appends the conversation's pending activity changes to
// event, merging repeated upserts in the same event to their latest form; each
// change carries only changed entries/rounds, never payload copies or full
// history.
func attachActivityUpdates(conv *domain.Conversation, event *ReplyEvent) {
	if conv == nil || event == nil {
		return
	}
	updates := conv.PullActivityUpdates()
	if len(updates) == 0 {
		return
	}
	entryPos := make(map[string]int)
	roundPos := make(map[int]int)
	for _, update := range updates {
		for _, entry := range update.Entries {
			if index, exists := entryPos[entry.ID]; exists {
				event.ActivityEntries[index] = entry
				continue
			}
			entryPos[entry.ID] = len(event.ActivityEntries)
			event.ActivityEntries = append(event.ActivityEntries, entry)
		}
		for _, round := range update.Rounds {
			if index, exists := roundPos[round.Number]; exists {
				event.ActivityRounds[index] = round
				continue
			}
			roundPos[round.Number] = len(event.ActivityRounds)
			event.ActivityRounds = append(event.ActivityRounds, round)
		}
	}
}
