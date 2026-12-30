package events

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEmitterDropsBeforeAttachAndAfterDetach(t *testing.T) {
	emitter := New()
	require.NotPanics(t, func() { emitter.Emit("event", "data") })

	emitter.AttachApp(nil)
	require.NotPanics(t, func() { emitter.Emit("event", "data") })
}

func TestEmitterEmitsOutsideLock(t *testing.T) {
	emitter := New()
	var (
		gotName string
		gotData any
	)
	emitter.emit = func(name string, data any) {
		require.True(t, emitter.mu.TryLock(), "Emit must not hold the mutex while delivering")
		emitter.mu.Unlock()
		gotName = name
		gotData = data
	}

	emitter.Emit("reply.delta", "payload")

	require.Equal(t, "reply.delta", gotName)
	require.Equal(t, "payload", gotData)
}

func TestEmitterConcurrentEmit(t *testing.T) {
	emitter := New()
	var mu sync.Mutex
	emitted := 0
	emitter.emit = func(string, any) {
		mu.Lock()
		emitted++
		mu.Unlock()
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				emitter.Emit("event", nil)
			}
		}()
	}
	wg.Wait()
	mu.Lock()
	require.Equal(t, 800, emitted)
	mu.Unlock()
}
