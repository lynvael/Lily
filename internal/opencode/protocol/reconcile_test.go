package protocol_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/opencode/protocol"
)

func loadPage(t *testing.T, name string) protocol.Page {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	page, err := protocol.ParsePage(raw)
	require.NoError(t, err)
	return page
}

func TestReconcile(t *testing.T) {
	tests := []struct {
		name     string
		promptID string
		fixtures []string
		want     protocol.Result
		wantErr  error
	}{
		{
			name:     "paged succeeded reply ignores reasoning and tool payloads",
			promptID: "msg_prompt",
			fixtures: []string{"page_anchor.json", "page_reply.json"},
			want:     protocol.Result{Outcome: protocol.OutcomeSucceeded, Text: "FIXED_REPLY"},
		},
		{
			name:     "interrupted terminal idle returns no partial text",
			promptID: "msg_prompt",
			fixtures: []string{"page_interrupted.json"},
			want:     protocol.Result{Outcome: protocol.OutcomeInterrupted},
		},
		{
			name:     "failed terminal idle returns no partial text",
			promptID: "msg_prompt",
			fixtures: []string{"page_failed.json"},
			want:     protocol.Result{Outcome: protocol.OutcomeFailed},
		},
		{
			name:     "prior succeeded idle does not complete busy turn",
			promptID: "msg_prompt",
			fixtures: []string{"page_prior_idle_busy.json"},
			wantErr:  protocol.ErrNoTerminalIdle,
		},
		{
			name:     "missing exact anchor",
			promptID: "msg_missing",
			fixtures: []string{"page_missing_anchor.json"},
			wantErr:  protocol.ErrMissingAnchor,
		},
		{
			name:     "no identifiable final text",
			promptID: "msg_prompt",
			fixtures: []string{"page_no_final_text.json"},
			wantErr:  protocol.ErrNoFinalText,
		},
		{
			name:     "interleaved user message is ambiguous",
			promptID: "msg_prompt",
			fixtures: []string{"page_ambiguous.json"},
			wantErr:  protocol.ErrAmbiguous,
		},
		{
			name:     "repeated page cursor",
			promptID: "msg_prompt",
			fixtures: []string{"page_anchor.json", "page_reply_repeated_cursor.json"},
			wantErr:  protocol.ErrRepeatedCursor,
		},
		{
			name:     "multiple assistants are ambiguous",
			promptID: "msg_prompt",
			fixtures: []string{"page_multiple_assistants.json"},
			wantErr:  protocol.ErrAmbiguous,
		},
		{
			name:     "unknown message boundary fails closed",
			promptID: "msg_prompt",
			fixtures: []string{"page_unknown_boundary.json"},
			wantErr:  protocol.ErrUnknownBoundary,
		},
		{
			name:     "successful idle requires finish stop",
			promptID: "msg_prompt",
			fixtures: []string{"page_unfinished_assistant.json"},
			wantErr:  protocol.ErrAssistantNotFinished,
		},
		{
			name:     "duplicate prompt anchor fails closed",
			promptID: "msg_prompt",
			fixtures: []string{"page_duplicate_anchor.json"},
			wantErr:  protocol.ErrDuplicateMessageID,
		},
		{
			name:     "queued p2 cannot use shared idle after p3 interleaves",
			promptID: "msg_p2",
			fixtures: []string{"page_queue_p2_p3.json"},
			wantErr:  protocol.ErrAmbiguous,
		},
		{
			name:     "queued p3 cannot use shared idle without prior idle boundary",
			promptID: "msg_p3",
			fixtures: []string{"page_queue_p2_p3.json"},
			wantErr:  protocol.ErrAmbiguous,
		},
		{
			name:     "anchor without beginning or prior idle fails closed",
			promptID: "msg_prompt",
			fixtures: []string{"page_prior_assistant_no_idle.json"},
			wantErr:  protocol.ErrAmbiguous,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pages := make([]protocol.Page, 0, len(tt.fixtures))
			for _, name := range tt.fixtures {
				pages = append(pages, loadPage(t, name))
			}

			got, err := protocol.Reconcile(tt.promptID, pages)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Zero(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
