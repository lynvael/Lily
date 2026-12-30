package ports_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/ports"
)

func TestNormalizeHistoryPageQuery(t *testing.T) {
	tests := []struct {
		name      string
		cursor    string
		direction ports.PageDirection
		limit     int
		want      ports.HistoryPageQuery
		wantErr   bool
	}{
		{
			name: "empty direction defaults older and limit defaults",
			want: ports.HistoryPageQuery{Direction: ports.PageOlder, Limit: ports.DefaultHistoryLimit},
		},
		{
			name:      "zero limit uses default",
			cursor:    "12",
			direction: ports.PageNewer,
			limit:     0,
			want:      ports.HistoryPageQuery{Cursor: "12", Direction: ports.PageNewer, Limit: ports.DefaultHistoryLimit},
		},
		{
			name:      "negative limit uses default",
			cursor:    "12",
			direction: ports.PageOlder,
			limit:     -1,
			want:      ports.HistoryPageQuery{Cursor: "12", Direction: ports.PageOlder, Limit: ports.DefaultHistoryLimit},
		},
		{
			name:      "oversize limit clamps",
			cursor:    "12",
			direction: ports.PageNewer,
			limit:     ports.MaxHistoryLimit + 100,
			want:      ports.HistoryPageQuery{Cursor: "12", Direction: ports.PageNewer, Limit: ports.MaxHistoryLimit},
		},
		{
			name:      "limit within bounds preserved",
			direction: ports.PageNewer,
			limit:     7,
			want:      ports.HistoryPageQuery{Direction: ports.PageNewer, Limit: 7},
		},
		{
			name:      "invalid direction rejected",
			direction: ports.PageDirection("sideways"),
			limit:     10,
			wantErr:   true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ports.NormalizeHistoryPageQuery(tc.cursor, tc.direction, tc.limit)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
