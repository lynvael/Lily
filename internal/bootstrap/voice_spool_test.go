package bootstrap

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	sqliteadapter "github.com/lynvael/Lily/adapters/persistence/sqlite"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

func TestPrepareVoiceEventSpoolClearsLeftovers(t *testing.T) {
	ctx := context.Background()
	db, err := sqliteadapter.Open(ctx, filepath.Join(t.TempDir(), "lily.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Migrate(ctx))

	stale := sqliteadapter.NewEventSpool(db)
	require.NoError(t, stale.Push(ctx, voiceports.EventRecord{
		Priority: true,
		Payload:  []byte(`{"v":1}`),
	}))
	require.NoError(t, stale.Push(ctx, voiceports.EventRecord{Payload: []byte(`{"v":1}`)}))

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	spool := prepareVoiceEventSpool(ctx, db, logger)
	n, err := spool.Len(ctx)
	require.NoError(t, err)
	require.Zero(t, n)

	require.NoError(t, spool.Push(ctx, voiceports.EventRecord{
		Priority: true,
		Payload:  []byte("fresh"),
	}))
	record, ok, err := spool.Pop(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, []byte("fresh"), record.Payload)
}
