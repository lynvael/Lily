package app

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

func TestConversationLockRefCount(t *testing.T) {
	svc := &Service{locks: map[domain.ConversationID]*conversationLock{}}
	id := domain.ConversationID("conv_1")
	first := svc.lockConversation(id)

	secondReady := make(chan struct{})
	secondDone := make(chan struct{})
	go func() {
		defer close(secondDone)
		second := svc.lockConversation(id)
		close(secondReady)
		svc.unlockConversation(id, second)
	}()

	require.Eventually(t, func() bool {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		entry := svc.locks[id]
		return entry != nil && entry.refs == 2
	}, time.Second, time.Millisecond)

	select {
	case <-secondReady:
		t.Fatal("second lock acquired while first lock held")
	default:
	}

	svc.unlockConversation(id, first)
	select {
	case <-secondReady:
	case <-time.After(time.Second):
		t.Fatal("second lock was not acquired after release")
	}
	select {
	case <-secondDone:
	case <-time.After(time.Second):
		t.Fatal("second lock was not released")
	}

	svc.mu.Lock()
	require.Empty(t, svc.locks)
	svc.mu.Unlock()
}

func TestConversationLocksDoNotAccumulate(t *testing.T) {
	svc := &Service{locks: map[domain.ConversationID]*conversationLock{}}
	const (
		workers       = 16
		idsPerWorker  = 64
		sharedIDCount = 8
	)
	var wg sync.WaitGroup
	for worker := range workers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range idsPerWorker {
				var id domain.ConversationID
				if i%2 == 0 {
					id = domain.ConversationID(fmt.Sprintf("shared_%d", i%sharedIDCount))
				} else {
					id = domain.ConversationID(fmt.Sprintf("conv_%d_%d", worker, i))
				}
				lock := svc.lockConversation(id)
				svc.unlockConversation(id, lock)
			}
		}(worker)
	}
	wg.Wait()

	svc.mu.Lock()
	require.Empty(t, svc.locks)
	svc.mu.Unlock()
}
