package sqlite

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

func readAllHistory(t *testing.T, repo *DialogueRepository) []convports.HistoryMessage {
	t.Helper()
	return readAllHistoryFrom(t, repo, convports.PageOlder)
}

func readAllHistoryFrom(t *testing.T, repo *DialogueRepository, direction convports.PageDirection) []convports.HistoryMessage {
	t.Helper()
	ctx := context.Background()
	var pages [][]convports.HistoryMessage
	cursor := ""
	for {
		page, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{
			Cursor:    cursor,
			Direction: direction,
			Limit:     convports.MaxHistoryLimit,
		})
		require.NoError(t, err)
		if len(page.Messages) == 0 {
			break
		}
		pages = append(pages, page.Messages)
		if direction == convports.PageNewer {
			if page.NewerCursor == "" {
				break
			}
			cursor = page.NewerCursor
			continue
		}
		if page.OlderCursor == "" {
			break
		}
		cursor = page.OlderCursor
	}
	all := make([]convports.HistoryMessage, 0)
	if direction == convports.PageNewer {
		for _, page := range pages {
			all = append(all, page...)
		}
		return all
	}
	for _, page := range slices.Backward(pages) {
		all = append(all, page...)
	}
	return all
}

func seedCompletedMessages(t *testing.T, db *DB, n int) {
	t.Helper()
	tx, err := db.sql.BeginTxx(context.Background(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	base := testBaseTime.UnixMilli()
	for i := 1; i <= n; i++ {
		role := "user"
		if i%2 == 0 {
			role = "assistant"
		}
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO messages (id, role, content, status, created_at, updated_at)
			 VALUES (?, ?, ?, 'completed', ?, ?)`,
			string(msgID(i)), role, fmt.Sprintf("message %d", i), base+int64(i), base+int64(i),
		)
		require.NoError(t, err)
	}
	require.NoError(t, tx.Commit())
}

func TestReadHistoryEmpty(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := NewDialogueRepository(newTestDB(t))
	page, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{})
	require.NoError(t, err)
	require.NotNil(t, page.Messages)
	require.Empty(t, page.Messages)
	require.Empty(t, page.OlderCursor)
	require.Empty(t, page.NewerCursor)
}

func TestReadHistoryPagingBoundaries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	seedCompletedMessages(t, db, 5)

	newest, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []int64{4, 5}, historySeqs(newest.Messages))
	require.NotEmpty(t, newest.OlderCursor)
	require.Empty(t, newest.NewerCursor)

	older, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{
		Cursor: newest.OlderCursor, Direction: convports.PageOlder, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{2, 3}, historySeqs(older.Messages))
	require.NotEmpty(t, older.OlderCursor)
	require.NotEmpty(t, older.NewerCursor)

	oldest, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{
		Cursor: older.OlderCursor, Direction: convports.PageOlder, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{1}, historySeqs(oldest.Messages))
	require.Empty(t, oldest.OlderCursor)
	require.NotEmpty(t, oldest.NewerCursor)

	newerPage, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{
		Cursor: oldest.NewerCursor, Direction: convports.PageNewer, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{2, 3}, historySeqs(newerPage.Messages))
	require.NotEmpty(t, newerPage.OlderCursor)
	require.NotEmpty(t, newerPage.NewerCursor)

	newestAgain, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{
		Cursor: newerPage.NewerCursor, Direction: convports.PageNewer, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{4, 5}, historySeqs(newestAgain.Messages))
	require.NotEmpty(t, newestAgain.OlderCursor)
	require.Empty(t, newestAgain.NewerCursor)

	// Exact multiple boundary: no OlderCursor on the oldest page.
	db2 := newTestDB(t)
	repo2 := NewDialogueRepository(db2)
	seedCompletedMessages(t, db2, 4)
	page, err := repo2.ReadHistory(ctx, convports.HistoryPageQuery{Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []int64{3, 4}, historySeqs(page.Messages))
	require.NotEmpty(t, page.OlderCursor)
	page, err = repo2.ReadHistory(ctx, convports.HistoryPageQuery{
		Cursor: page.OlderCursor, Direction: convports.PageOlder, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{1, 2}, historySeqs(page.Messages))
	require.Empty(t, page.OlderCursor)
	require.NotEmpty(t, page.NewerCursor)

	// Page spanning all rows has no cursors.
	db3 := newTestDB(t)
	repo3 := NewDialogueRepository(db3)
	seedCompletedMessages(t, db3, 2)
	page, err = repo3.ReadHistory(ctx, convports.HistoryPageQuery{Limit: 10})
	require.NoError(t, err)
	require.Equal(t, []int64{1, 2}, historySeqs(page.Messages))
	require.Empty(t, page.OlderCursor)
	require.Empty(t, page.NewerCursor)

	// Past the oldest/newest edge returns an empty page with no cursors.
	emptyOlder, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{
		Cursor: encodeSeqCursor(1), Direction: convports.PageOlder, Limit: 2,
	})
	require.NoError(t, err)
	require.Empty(t, emptyOlder.Messages)
	require.Empty(t, emptyOlder.OlderCursor)
	require.Empty(t, emptyOlder.NewerCursor)
}

func TestReadHistoryDefaultAndMaxLimit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	seedCompletedMessages(t, db, convports.MaxHistoryLimit+5)

	defaultPage, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{})
	require.NoError(t, err)
	require.Len(t, defaultPage.Messages, convports.DefaultHistoryLimit)
	require.Equal(t, int64(convports.MaxHistoryLimit+5), defaultPage.Messages[len(defaultPage.Messages)-1].Seq)

	maxPage, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{Limit: 10_000})
	require.NoError(t, err)
	require.Len(t, maxPage.Messages, convports.MaxHistoryLimit)
	require.NotEmpty(t, maxPage.OlderCursor)

	small, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{Limit: 1})
	require.NoError(t, err)
	require.Len(t, small.Messages, 1)
	require.Equal(t, int64(convports.MaxHistoryLimit+5), small.Messages[0].Seq)
}

func TestReadHistoryInvalidCursorAndDirection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	seedCompletedMessages(t, db, 3)

	validPage, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{Limit: 1})
	require.NoError(t, err)
	validCursor := validPage.OlderCursor
	require.NotEmpty(t, validCursor)

	invalid := []string{
		"not-a-cursor",
		"AAAA",
		validCursor[:len(validCursor)-1],
		validCursor + "x",
		encodeRawHistoryCursor(`{"v":1,"seq":0}`),
		encodeRawHistoryCursor(`{"v":1,"seq":-1}`),
		encodeRawHistoryCursor(`{"v":2,"seq":1}`),
		encodeRawHistoryCursor(`{"seq":1}`),
		encodeRawHistoryCursor(`{}`),
		encodeRawHistoryCursor(`["seq",1]`),
	}
	for _, cursor := range invalid {
		_, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{Cursor: cursor, Direction: convports.PageOlder})
		require.ErrorIs(t, err, convports.ErrInvalidCursor, "cursor %q", cursor)
	}
	_, err = repo.ReadHistory(ctx, convports.HistoryPageQuery{Direction: convports.PageDirection("sideways")})
	require.Error(t, err)
}

func TestReadHistoryStableUnderAppends(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	seedCompletedMessages(t, db, 6)

	page, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []int64{5, 6}, historySeqs(page.Messages))
	olderCursor := page.OlderCursor
	newerBoundary := page.Messages[len(page.Messages)-1]

	// Append newer messages while the client holds the older cursor.
	appendMessage(t, db, 7, "user", "completed", "message 7")
	appendMessage(t, db, 8, "assistant", "completed", "message 8")

	older, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{
		Cursor: olderCursor, Direction: convports.PageOlder, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{3, 4}, historySeqs(older.Messages))
	require.Empty(t, intersectionSeqs(older.Messages, page.Messages))

	newer, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{
		Cursor: encodeSeqCursor(newerBoundary.Seq), Direction: convports.PageNewer, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{7, 8}, historySeqs(newer.Messages))
	require.Empty(t, newer.NewerCursor)
}

func TestReadHistoryLargeHistoryReconstructsAndUsesIndex(t *testing.T) {
	t.Parallel()
	const total = 350
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	seedCompletedMessages(t, db, total)

	var all []convports.HistoryMessage
	cursor := ""
	pages := 0
	for {
		page, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{
			Cursor: cursor, Direction: convports.PageOlder, Limit: 7,
		})
		require.NoError(t, err)
		pages++
		require.NotEmpty(t, page.Messages)
		require.LessOrEqual(t, len(page.Messages), 7)
		for i := 1; i < len(page.Messages); i++ {
			require.Greater(t, page.Messages[i].Seq, page.Messages[i-1].Seq)
		}
		all = append(append([]convports.HistoryMessage{}, page.Messages...), all...)
		if page.OlderCursor == "" {
			break
		}
		cursor = page.OlderCursor
	}
	require.Len(t, all, total)
	for i, item := range all {
		require.Equal(t, int64(i+1), item.Seq)
		require.Equal(t, msgID(i+1), item.Message.ID())
		require.Equal(t, fmt.Sprintf("message %d", i+1), item.Message.Text())
	}
	require.GreaterOrEqual(t, pages, 50)
	require.LessOrEqual(t, pages, 51)

	plans := []struct {
		query string
		args  []any
	}{
		{query: historyNewestSQL, args: []any{50}},
		{query: historyOlderSQL, args: []any{300, 50}},
		{query: historyNewerSQL, args: []any{50, 50}},
	}
	for _, tc := range plans {
		details := explainQueryPlan(t, db, tc.query, tc.args...)
		joined := strings.Join(details, "\n")
		require.NotContains(t, joined, "TEMP B-TREE", "order must use the seq index: %s", joined)
		require.Contains(t, joined, "messages", "query must use messages table: %s", joined)
	}

	// Reverse traversal reconstructs the same chronological history.
	newest := readAllHistory(t, repo)
	require.Len(t, newest, total)
	require.Equal(t, int64(1), newest[0].Seq)
	require.Equal(t, int64(total), newest[total-1].Seq)
}

func historySeqs(messages []convports.HistoryMessage) []int64 {
	out := make([]int64, len(messages))
	for i, item := range messages {
		out[i] = item.Seq
	}
	return out
}

func intersectionSeqs(a, b []convports.HistoryMessage) []int64 {
	seen := make(map[int64]struct{}, len(a))
	for _, item := range a {
		seen[item.Seq] = struct{}{}
	}
	var out []int64
	for _, item := range b {
		if _, ok := seen[item.Seq]; ok {
			out = append(out, item.Seq)
		}
	}
	return out
}

func appendMessage(t *testing.T, db *DB, n int, role, status, content string) {
	t.Helper()
	base := testBaseTime.UnixMilli() + int64(n)
	execSQL(t, db,
		`INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		string(msgID(n)), role, content, status, base, base)
}

func encodeRawHistoryCursor(raw string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func explainQueryPlan(t *testing.T, db *DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.sql.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query, args...)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id, parent, notUsed int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &notUsed, &detail))
		out = append(out, detail)
	}
	require.NoError(t, rows.Err())
	return out
}
