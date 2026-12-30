package sqlite

import (
	"context"
	"fmt"
	"testing"
	"time"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

// BenchmarkCheckpointReply measures the active-reply checkpoint path with a
// fixed streaming reply payload and a pre-seeded history. Setup (seeding,
// BeginTurn and reply construction) is excluded from the timer. Short history
// has two completed messages; long history has 2000 completed messages plus the
// active turn.
func BenchmarkCheckpointReply(b *testing.B) {
	cases := []struct {
		name    string
		history int
	}{
		{name: "short", history: 2},
		{name: "long", history: 2000},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			ctx := context.Background()
			db := newBenchDB(b)
			repo := NewDialogueRepository(db)
			seedCheckpointBenchHistory(b, db, tc.history)

			userID := msgID(tc.history + 1)
			replyID := msgID(tc.history + 2)
			turn, err := convdomain.NewTurn([]convdomain.MessageID{userID}, replyID, []string{"fixed question"}, benchBaseTime)
			if err != nil {
				b.Fatal(err)
			}
			if err := repo.BeginTurn(ctx, *turn); err != nil {
				b.Fatal(err)
			}
			reply := turn.Reply
			t0 := benchBaseTime.Add(time.Hour)
			if err := reply.StartStreaming(t0); err != nil {
				b.Fatal(err)
			}
			if err := reply.StartRound(t0.Add(10 * time.Millisecond)); err != nil {
				b.Fatal(err)
			}
			if _, err := reply.AppendReasoning("fixed reasoning", t0.Add(20*time.Millisecond)); err != nil {
				b.Fatal(err)
			}
			if err := reply.AppendDelta("fixed answer", t0.Add(30*time.Millisecond)); err != nil {
				b.Fatal(err)
			}
			toolIndex, err := reply.StartToolCallWithMetadata(
				convdomain.ToolCallRecord{
					ID:        "call_fixed",
					Name:      "lookup",
					Arguments: `{"q":"fixed"}`,
				},
				&convdomain.ActivityMetadata{Kind: "lookup", Label: "Lookup", Icon: "search", Group: "tools"},
				t0.Add(40*time.Millisecond),
			)
			if err != nil {
				b.Fatal(err)
			}
			if err := reply.FinishToolCall(
				toolIndex,
				"fixed result",
				convdomain.ToolCallCompleted,
				false,
				5*time.Millisecond,
				false,
				t0.Add(50*time.Millisecond),
			); err != nil {
				b.Fatal(err)
			}
			if err := reply.EndRound(convdomain.ActivityBoundaryToolCalls, t0.Add(60*time.Millisecond)); err != nil {
				b.Fatal(err)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := repo.CheckpointReply(ctx, reply); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
		})
	}
}

func seedCheckpointBenchHistory(b *testing.B, db *DB, count int) {
	b.Helper()
	ctx := context.Background()
	tx, err := db.sql.BeginTxx(ctx, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	base := benchBaseTime.UnixMilli()
	for i := 1; i <= count; i++ {
		role := "user"
		if i%2 == 0 {
			role = "assistant"
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO messages (id, role, content, status, created_at, updated_at)
			 VALUES (?, ?, ?, 'completed', ?, ?)`,
			string(msgID(i)), role, fmt.Sprintf("history %d", i), base+int64(i), base+int64(i),
		); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
}
