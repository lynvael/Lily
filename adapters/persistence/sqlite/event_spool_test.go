package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func newTestEventSpool(t *testing.T) *EventSpool {
	t.Helper()
	return NewEventSpool(newTestDB(t))
}

func TestEventSpoolFIFOAndLen(t *testing.T) {
	ctx := context.Background()
	spool := newTestEventSpool(t)

	_, ok, err := spool.Pop(ctx)
	require.NoError(t, err)
	require.False(t, ok)
	n, err := spool.Len(ctx)
	require.NoError(t, err)
	require.Zero(t, n)

	records := []ports.EventRecord{
		{Priority: true, Payload: []byte("a")},
		{Priority: false, Payload: []byte("b")},
		{Priority: true, Payload: []byte("c")},
	}
	for _, rec := range records {
		require.NoError(t, spool.Push(ctx, rec))
	}
	n, err = spool.Len(ctx)
	require.NoError(t, err)
	require.Equal(t, len(records), n)

	for i, want := range records {
		got, ok, err := spool.Pop(ctx)
		require.NoError(t, err)
		require.True(t, ok, "record %d", i)
		require.Equal(t, want, got)
	}
	got, ok, err := spool.Pop(ctx)
	require.NoError(t, err)
	require.False(t, ok)
	require.Zero(t, got)
	n, err = spool.Len(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
}

func TestEventSpoolEvictOldestNonPriority(t *testing.T) {
	record := func(name string, priority bool) ports.EventRecord {
		return ports.EventRecord{Priority: priority, Payload: []byte(name)}
	}
	tests := []struct {
		name      string
		initial   []ports.EventRecord
		wantEvict string
		wantOK    bool
	}{
		{
			name: "empty spool",
		},
		{
			name:    "all priority",
			initial: []ports.EventRecord{record("p1", true), record("p2", true)},
		},
		{
			name:      "oldest non-priority removed",
			initial:   []ports.EventRecord{record("p1", true), record("n1", false), record("p2", true), record("n2", false)},
			wantEvict: "n1",
			wantOK:    true,
		},
		{
			name:      "only non-priority",
			initial:   []ports.EventRecord{record("n1", false), record("n2", false)},
			wantEvict: "n1",
			wantOK:    true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			spool := newTestEventSpool(t)
			for _, rec := range tc.initial {
				require.NoError(t, spool.Push(ctx, rec))
			}

			ok, err := spool.EvictOldestNonPriority(ctx)
			require.NoError(t, err)
			require.Equal(t, tc.wantOK, ok)

			remaining := make([]string, 0)
			for {
				got, ok, err := spool.Pop(ctx)
				require.NoError(t, err)
				if !ok {
					break
				}
				remaining = append(remaining, string(got.Payload))
			}
			for _, rec := range tc.initial {
				if tc.wantOK && string(rec.Payload) == tc.wantEvict {
					continue
				}
				require.Contains(t, remaining, string(rec.Payload))
			}
			wantRemaining := len(tc.initial)
			if tc.wantOK {
				wantRemaining--
			}
			require.Len(t, remaining, wantRemaining)
		})
	}
}

func TestEventSpoolClear(t *testing.T) {
	ctx := context.Background()
	spool := newTestEventSpool(t)
	for i := range 4 {
		require.NoError(t, spool.Push(ctx, ports.EventRecord{Payload: []byte(fmt.Sprintf("e%d", i))}))
	}
	require.NoError(t, spool.Clear(ctx))
	n, err := spool.Len(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	_, ok, err := spool.Pop(ctx)
	require.NoError(t, err)
	require.False(t, ok)
}

func TestEventSpoolPersistsAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily-dialogue.db")

	db, err := Open(ctx, path)
	require.NoError(t, err)
	require.NoError(t, db.Migrate(ctx))
	spool := NewEventSpool(db)
	require.NoError(t, spool.Push(ctx, ports.EventRecord{Priority: true, Payload: []byte("first")}))
	require.NoError(t, spool.Push(ctx, ports.EventRecord{Payload: []byte("second")}))
	require.NoError(t, db.Close())

	db, err = Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Migrate(ctx))
	spool = NewEventSpool(db)

	n, err := spool.Len(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	got, ok, err := spool.Pop(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, ports.EventRecord{Priority: true, Payload: []byte("first")}, got)
	got, ok, err = spool.Pop(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, ports.EventRecord{Payload: []byte("second")}, got)
}

func TestEventSpoolConcurrentAccess(t *testing.T) {
	ctx := context.Background()
	spool := newTestEventSpool(t)

	const (
		producers   = 4
		perProducer = 25
		total       = producers * perProducer
	)
	var pushed atomic.Int64
	var wg sync.WaitGroup
	errCh := make(chan error, producers*2)
	for p := range producers {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for i := range perProducer {
				payload := []byte(fmt.Sprintf("p%d-%d", p, i))
				if err := spool.Push(ctx, ports.EventRecord{Priority: i%2 == 0, Payload: payload}); err != nil {
					errCh <- err
					return
				}
				pushed.Add(1)
			}
		}(p)
	}

	seen := make([]string, 0, total)
	var seenMu sync.Mutex
	consumers := 4
	var consumerWG sync.WaitGroup
	for range consumers {
		consumerWG.Add(1)
		go func() {
			defer consumerWG.Done()
			for {
				rec, ok, err := spool.Pop(ctx)
				if err != nil {
					errCh <- err
					return
				}
				if ok {
					seenMu.Lock()
					seen = append(seen, string(rec.Payload))
					seenMu.Unlock()
					continue
				}
				if pushed.Load() == total {
					return
				}
				runtime.Gosched()
			}
		}()
	}
	wg.Wait()
	consumerWG.Wait()
	close(errCh)
	for err := range errCh {
		require.NoError(t, err)
	}
	require.Len(t, seen, total)
	unique := make(map[string]struct{}, total)
	for _, payload := range seen {
		unique[payload] = struct{}{}
	}
	require.Len(t, unique, total)
	n, err := spool.Len(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
}

func TestEventSpoolSchemaConstraints(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	_, err := db.sql.ExecContext(ctx,
		`INSERT INTO voice_event_spool (priority, payload) VALUES (2, X'01')`,
	)
	require.Error(t, err)
	_, err = db.sql.ExecContext(ctx,
		`INSERT INTO voice_event_spool (priority, payload) VALUES (0, NULL)`,
	)
	require.Error(t, err)
}
