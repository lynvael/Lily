package domain_test

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

func beginStreamingReply(t *testing.T) (*domain.Reply, domain.MessageID) {
	t.Helper()
	id := mustMessageID(t)
	reply, err := domain.NewPendingReply(id, testNow)
	require.NoError(t, err)
	require.NoError(t, reply.StartStreaming(testNow))
	return reply, id
}

func TestReplyAppendReasoning(t *testing.T) {
	t.Run("accumulates deltas", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		later := testNow.Add(time.Second)
		accepted, err := reply.AppendReasoning("step one, ", later)
		require.NoError(t, err)
		require.Equal(t, "step one, ", accepted)
		accepted, err = reply.AppendReasoning("", later)
		require.NoError(t, err)
		require.Empty(t, accepted)
		accepted, err = reply.AppendReasoning("step two", later)
		require.NoError(t, err)
		require.Equal(t, "step two", accepted)

		require.Equal(t, "step one, step two", reply.Reasoning())
		require.Empty(t, reply.Text())
		require.True(t, reply.UpdatedAt().Equal(later))
	})

	t.Run("requires streaming state", func(t *testing.T) {
		id := mustMessageID(t)
		reply, err := domain.NewPendingReply(id, testNow)
		require.NoError(t, err)
		_, err = reply.AppendReasoning("x", testNow)
		require.ErrorIs(t, err, domain.ErrInvalidMessageState)
	})

	t.Run("new pending reply validates id", func(t *testing.T) {
		_, err := domain.NewPendingReply(domain.MessageID("bad"), testNow)
		require.Error(t, err)
	})

	clips := []struct {
		name    string
		delta   string
		wantLen int
	}{
		{
			name:    "exactly at cap",
			delta:   strings.Repeat("a", domain.MaxReasoningBytes),
			wantLen: domain.MaxReasoningBytes,
		},
		{
			name:    "ascii over cap clipped",
			delta:   strings.Repeat("a", domain.MaxReasoningBytes+1),
			wantLen: domain.MaxReasoningBytes,
		},
		{
			name:    "multibyte over cap clipped at rune boundary",
			delta:   strings.Repeat("中", domain.MaxReasoningBytes/3+1),
			wantLen: domain.MaxReasoningBytes - 2,
		},
	}
	for _, tc := range clips {
		t.Run(tc.name, func(t *testing.T) {
			reply, _ := beginStreamingReply(t)
			accepted, err := reply.AppendReasoning(tc.delta, testNow)
			require.NoError(t, err)
			require.Len(t, reply.Reasoning(), tc.wantLen)
			require.True(t, utf8.ValidString(reply.Reasoning()))
			require.Equal(t, reply.Reasoning(), accepted)
		})
	}

	t.Run("deltas past the cap are ignored", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		full := strings.Repeat("a", domain.MaxReasoningBytes)
		accepted, err := reply.AppendReasoning(full, testNow)
		require.NoError(t, err)
		require.Equal(t, full, accepted)
		accepted, err = reply.AppendReasoning("b", testNow)
		require.NoError(t, err)
		require.Empty(t, accepted)
		require.Equal(t, full, reply.Reasoning())
	})

	t.Run("clipping latches on first overflow", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		prefix := strings.Repeat("a", domain.MaxReasoningBytes-1)
		accepted, err := reply.AppendReasoning(prefix, testNow)
		require.NoError(t, err)
		require.Equal(t, prefix, accepted)
		accepted, err = reply.AppendReasoning("é", testNow)
		require.NoError(t, err)
		require.Empty(t, accepted)
		accepted, err = reply.AppendReasoning("b", testNow)
		require.NoError(t, err)
		require.Empty(t, accepted)
		accepted, err = reply.AppendReasoning(strings.Repeat("c", 16), testNow)
		require.NoError(t, err)
		require.Empty(t, accepted)
		require.Equal(t, prefix, reply.Reasoning())
		require.True(t, utf8.ValidString(reply.Reasoning()))
	})

	t.Run("partial fragment is accepted before clipping", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		prefix := strings.Repeat("a", domain.MaxReasoningBytes-3)
		accepted, err := reply.AppendReasoning(prefix, testNow)
		require.NoError(t, err)
		require.Equal(t, prefix, accepted)
		accepted, err = reply.AppendReasoning("éé", testNow)
		require.NoError(t, err)
		require.Equal(t, "é", accepted)
		accepted, err = reply.AppendReasoning("z", testNow)
		require.NoError(t, err)
		require.Empty(t, accepted)
		require.Equal(t, prefix+"é", reply.Reasoning())
	})
}

func TestReplyStartToolCall(t *testing.T) {
	t.Run("appends running records with synthesized ids", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		later := testNow.Add(time.Second)

		first, err := reply.StartToolCall(domain.ToolCallRecord{
			Name:      "web_search",
			Arguments: `{"q":"lily"}`,
		}, later)
		require.NoError(t, err)
		require.Equal(t, 0, first)

		second, err := reply.StartToolCall(domain.ToolCallRecord{
			ID:   "call_abc",
			Name: "clock",
		}, later)
		require.NoError(t, err)
		require.Equal(t, 1, second)

		calls := reply.ToolCalls()
		require.Len(t, calls, 2)
		require.Equal(t, "tc_1", calls[0].ID)
		require.Equal(t, "web_search", calls[0].Name)
		require.Equal(t, `{"q":"lily"}`, calls[0].Arguments)
		require.Equal(t, domain.ToolCallRunning, calls[0].Status)
		require.Empty(t, calls[0].Result)
		require.Zero(t, calls[0].Duration)
		require.Equal(t, "call_abc", calls[1].ID)
		require.Equal(t, "clock", calls[1].Name)
		require.Equal(t, domain.ToolCallRunning, calls[1].Status)
		require.True(t, reply.UpdatedAt().Equal(later))
	})

	t.Run("forces running state and clears caller result fields", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		_, err := reply.StartToolCall(domain.ToolCallRecord{
			ID:        "call_1",
			Name:      "clock",
			Result:    "stale",
			Status:    domain.ToolCallCompleted,
			IsError:   true,
			Duration:  time.Second,
			Truncated: true,
		}, testNow)
		require.NoError(t, err)
		calls := reply.ToolCalls()
		require.Len(t, calls, 1)
		require.Equal(t, "call_1", calls[0].ID)
		require.Equal(t, "clock", calls[0].Name)
		require.Equal(t, domain.ToolCallRunning, calls[0].Status)
		require.Empty(t, calls[0].Result)
		require.False(t, calls[0].IsError)
		require.Zero(t, calls[0].Duration)
		require.False(t, calls[0].Truncated)
	})

	t.Run("empty name rejected", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		_, err := reply.StartToolCall(domain.ToolCallRecord{Arguments: "{}"}, testNow)
		require.ErrorIs(t, err, domain.ErrInvalidToolCall)
		require.Nil(t, reply.ToolCalls())
	})

	idCases := []struct {
		name string
		ids  []string
		want []string
	}{
		{
			name: "synthesized id skips provider ids",
			ids:  []string{"tc_2", ""},
			want: []string{"tc_2", "tc_3"},
		},
		{
			name: "provider id collides with synthesized id",
			ids:  []string{"", "tc_1"},
			want: []string{"tc_1", "tc_1_2"},
		},
		{
			name: "repeated provider id",
			ids:  []string{"call_1", "call_1", "call_1"},
			want: []string{"call_1", "call_1_2", "call_1_3"},
		},
	}
	for _, tc := range idCases {
		t.Run(tc.name, func(t *testing.T) {
			reply, _ := beginStreamingReply(t)
			for _, callID := range tc.ids {
				_, err := reply.StartToolCall(domain.ToolCallRecord{
					ID:   callID,
					Name: "clock",
				}, testNow)
				require.NoError(t, err)
			}
			records := reply.ToolCalls()
			got := make([]string, 0, len(records))
			for _, rec := range records {
				got = append(got, rec.ID)
			}
			require.Equal(t, tc.want, got)
		})
	}

	t.Run("requires streaming state", func(t *testing.T) {
		id := mustMessageID(t)
		reply, err := domain.NewPendingReply(id, testNow)
		require.NoError(t, err)
		_, err = reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
		require.ErrorIs(t, err, domain.ErrInvalidMessageState)
	})

	clips := []struct {
		name          string
		arguments     string
		wantArguments string
		wantTruncated bool
	}{
		{
			name:          "exactly at cap",
			arguments:     strings.Repeat("a", domain.MaxToolArgumentBytes),
			wantArguments: strings.Repeat("a", domain.MaxToolArgumentBytes),
		},
		{
			name:          "ascii over cap clipped",
			arguments:     strings.Repeat("a", domain.MaxToolArgumentBytes+1),
			wantArguments: strings.Repeat("a", domain.MaxToolArgumentBytes),
			wantTruncated: true,
		},
		{
			name:          "multibyte over cap clipped at rune boundary",
			arguments:     strings.Repeat("中", domain.MaxToolArgumentBytes/3+1),
			wantArguments: strings.Repeat("中", domain.MaxToolArgumentBytes/3),
			wantTruncated: true,
		},
	}
	for _, tc := range clips {
		t.Run("arguments "+tc.name, func(t *testing.T) {
			reply, _ := beginStreamingReply(t)
			_, err := reply.StartToolCall(domain.ToolCallRecord{
				Name:      "web_search",
				Arguments: tc.arguments,
			}, testNow)
			require.NoError(t, err)
			rec := reply.ToolCalls()[0]
			require.Equal(t, tc.wantArguments, rec.Arguments)
			require.Equal(t, tc.wantTruncated, rec.Truncated)
		})
	}

	t.Run("tool calls getter returns a copy", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
		require.NoError(t, err)
		copied := reply.ToolCalls()
		copied[0].Name = "changed"
		require.Equal(t, "clock", reply.ToolCalls()[0].Name)
	})
}

func TestReplyFinishToolCall(t *testing.T) {
	t.Run("finalizes the record", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		_, err := reply.StartToolCall(domain.ToolCallRecord{
			ID:        "call_1",
			Name:      "web_search",
			Arguments: `{"q":"lily"}`,
		}, testNow)
		require.NoError(t, err)
		later := testNow.Add(250 * time.Millisecond)
		require.NoError(t, reply.FinishToolCall(
			0,
			`{"hits":3}`,
			domain.ToolCallCompleted,
			false,
			120*time.Millisecond,
			false,
			later,
		))
		require.Equal(t, []domain.ToolCallRecord{
			{
				ID:        "call_1",
				Name:      "web_search",
				Arguments: `{"q":"lily"}`,
				Result:    `{"hits":3}`,
				Status:    domain.ToolCallCompleted,
				Duration:  120 * time.Millisecond,
			},
		}, reply.ToolCalls())
		require.True(t, reply.UpdatedAt().Equal(later))
	})

	t.Run("failed and cancelled terminal statuses", func(t *testing.T) {
		tests := []struct {
			name    string
			status  domain.ToolCallStatus
			isError bool
		}{
			{name: "failed", status: domain.ToolCallFailed, isError: true},
			{name: "cancelled", status: domain.ToolCallCancelled, isError: false},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				reply, _ := beginStreamingReply(t)
				_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
				require.NoError(t, err)
				require.NoError(t, reply.FinishToolCall(
					0,
					"denied",
					tc.status,
					tc.isError,
					time.Millisecond,
					false,
					testNow,
				))
				rec := reply.ToolCalls()[0]
				require.Equal(t, tc.status, rec.Status)
				require.Equal(t, tc.isError, rec.IsError)
				require.Equal(t, "denied", rec.Result)
			})
		}
	})

	invalid := []struct {
		name     string
		index    int
		status   domain.ToolCallStatus
		duration time.Duration
		wantErr  error
	}{
		{
			name:    "running status rejected",
			status:  domain.ToolCallRunning,
			wantErr: domain.ErrInvalidToolCall,
		},
		{
			name:    "unknown status rejected",
			status:  domain.ToolCallStatus("done"),
			wantErr: domain.ErrInvalidToolCall,
		},
		{
			name:     "negative duration rejected",
			status:   domain.ToolCallCompleted,
			duration: -time.Millisecond,
			wantErr:  domain.ErrInvalidToolCall,
		},
		{
			name:    "index below range rejected",
			index:   -1,
			status:  domain.ToolCallCompleted,
			wantErr: domain.ErrInvalidToolCall,
		},
		{
			name:    "index above range rejected",
			index:   1,
			status:  domain.ToolCallCompleted,
			wantErr: domain.ErrInvalidToolCall,
		},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			reply, _ := beginStreamingReply(t)
			_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
			require.NoError(t, err)
			err = reply.FinishToolCall(
				tc.index,
				"result",
				tc.status,
				false,
				tc.duration,
				false,
				testNow.Add(time.Second),
			)
			require.ErrorIs(t, err, tc.wantErr)
			rec := reply.ToolCalls()[0]
			require.Equal(t, domain.ToolCallRunning, rec.Status)
			require.Empty(t, rec.Result)
			require.Zero(t, rec.Duration)
		})
	}

	t.Run("finishing a finished record rejected", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
		require.NoError(t, err)
		require.NoError(t, reply.FinishToolCall(
			0, "first", domain.ToolCallCompleted, false, time.Millisecond, false, testNow,
		))
		err = reply.FinishToolCall(
			0, "second", domain.ToolCallFailed, true, time.Second, false, testNow,
		)
		require.ErrorIs(t, err, domain.ErrInvalidToolCall)
		require.Equal(t, "first", reply.ToolCalls()[0].Result)
		require.Equal(t, domain.ToolCallCompleted, reply.ToolCalls()[0].Status)
	})

	t.Run("requires streaming state", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
		require.NoError(t, err)
		require.NoError(t, reply.FinishToolCall(
			0, "done", domain.ToolCallCompleted, false, time.Millisecond, false, testNow,
		))
		require.NoError(t, reply.Complete(testNow, nil))
		err = reply.FinishToolCall(
			0, "late", domain.ToolCallCompleted, false, time.Millisecond, false, testNow,
		)
		require.ErrorIs(t, err, domain.ErrInvalidMessageState)
	})

	clips := []struct {
		name          string
		result        string
		wantResult    string
		wantTruncated bool
	}{
		{
			name:       "exactly at cap",
			result:     strings.Repeat("a", domain.MaxToolResultBytes),
			wantResult: strings.Repeat("a", domain.MaxToolResultBytes),
		},
		{
			name:          "ascii over cap clipped",
			result:        strings.Repeat("a", domain.MaxToolResultBytes+1),
			wantResult:    strings.Repeat("a", domain.MaxToolResultBytes),
			wantTruncated: true,
		},
		{
			name:          "multibyte over cap clipped at rune boundary",
			result:        strings.Repeat("中", domain.MaxToolResultBytes/3+2),
			wantResult:    strings.Repeat("中", domain.MaxToolResultBytes/3),
			wantTruncated: true,
		},
	}
	for _, tc := range clips {
		t.Run("result "+tc.name, func(t *testing.T) {
			reply, _ := beginStreamingReply(t)
			_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
			require.NoError(t, err)
			require.NoError(t, reply.FinishToolCall(
				0, tc.result, domain.ToolCallCompleted, false, time.Millisecond, false, testNow,
			))
			rec := reply.ToolCalls()[0]
			require.Equal(t, tc.wantResult, rec.Result)
			require.Equal(t, tc.wantTruncated, rec.Truncated)
			require.True(t, utf8.ValidString(rec.Result))
		})
	}

	t.Run("caller truncated flag kept with short result", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
		require.NoError(t, err)
		require.NoError(t, reply.FinishToolCall(
			0, "ok", domain.ToolCallCompleted, false, time.Millisecond, true, testNow,
		))
		require.True(t, reply.ToolCalls()[0].Truncated)
	})

	t.Run("argument truncation kept when result fits", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		_, err := reply.StartToolCall(domain.ToolCallRecord{
			Name:      "web_search",
			Arguments: strings.Repeat("a", domain.MaxToolArgumentBytes+1),
		}, testNow)
		require.NoError(t, err)
		require.NoError(t, reply.FinishToolCall(
			0, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow,
		))
		require.True(t, reply.ToolCalls()[0].Truncated)
	})
}

func TestReplyFinalizesRunningToolCallsOnReplyEnd(t *testing.T) {
	t.Run("fail finalizes running calls with elapsed duration", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
		require.NoError(t, err)
		started := testNow.Add(2 * time.Second)
		_, err = reply.StartToolCall(domain.ToolCallRecord{Name: "web_search"}, started)
		require.NoError(t, err)
		require.NoError(t, reply.FinishToolCall(
			0, "done", domain.ToolCallCompleted, false, 5*time.Millisecond, false, started,
		))
		failedAt := started.Add(700 * time.Millisecond)
		require.NoError(t, reply.Fail("provider down", failedAt, nil))

		require.Equal(t, domain.MessageFailed, reply.Status())
		calls := reply.ToolCalls()
		require.Equal(t, domain.ToolCallCompleted, calls[0].Status)
		require.Equal(t, 5*time.Millisecond, calls[0].Duration)
		require.Equal(t, domain.ToolCallFailed, calls[1].Status)
		require.True(t, calls[1].IsError)
		require.Equal(t, 700*time.Millisecond, calls[1].Duration)
	})

	t.Run("cancel finalizes running calls without error flag", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		started := testNow.Add(time.Second)
		_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "web_search"}, started)
		require.NoError(t, err)
		cancelledAt := started.Add(300 * time.Millisecond)
		require.NoError(t, reply.Cancel(cancelledAt, nil))

		require.Equal(t, domain.MessageCancelled, reply.Status())
		rec := reply.ToolCalls()[0]
		require.Equal(t, domain.ToolCallCancelled, rec.Status)
		require.False(t, rec.IsError)
		require.Equal(t, 300*time.Millisecond, rec.Duration)
	})

	t.Run("restored running call has zero elapsed time", func(t *testing.T) {
		msg, err := domain.RestoreMessage(
			mustMessageID(t),
			domain.RoleAssistant,
			"partial",
			domain.MessageStreaming,
			testNow,
			testNow,
			domain.RestoredArtifacts{
				ToolCalls: []domain.ToolCallRecord{
					{ID: "call_1", Name: "clock", Status: domain.ToolCallRunning},
				},
			},
			nil,
		)
		require.NoError(t, err)
		reply, err := domain.RestoreReply(
			msg.ID(), msg.Status(), msg.Text(), msg.CreatedAt(), msg.UpdatedAt(),
			domain.RestoredArtifacts{ToolCalls: msg.ToolCalls()}, msg.Stats(),
		)
		require.NoError(t, err)
		require.NoError(t, reply.Cancel(testNow.Add(time.Minute), nil))
		rec := reply.ToolCalls()[0]
		require.Equal(t, domain.ToolCallCancelled, rec.Status)
		require.Zero(t, rec.Duration)
	})

	t.Run("complete rejected while call is running", func(t *testing.T) {
		reply, _ := beginStreamingReply(t)
		_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
		require.NoError(t, err)
		err = reply.Complete(testNow, nil)
		require.ErrorIs(t, err, domain.ErrInvalidToolCall)
		require.Equal(t, domain.MessageStreaming, reply.Status())
		require.Equal(t, domain.ToolCallRunning, reply.ToolCalls()[0].Status)
	})
}

func TestReplySnapshotsCloneToolCalls(t *testing.T) {
	reply, _ := beginStreamingReply(t)
	_, err := reply.StartToolCall(domain.ToolCallRecord{Name: "clock"}, testNow)
	require.NoError(t, err)
	byValue := reply.Message()
	clone := reply.Clone()
	require.Equal(t, domain.ToolCallRunning, byValue.ToolCalls()[0].Status)
	require.Equal(t, domain.ToolCallRunning, clone.ToolCalls()[0].Status)

	require.NoError(t, reply.FinishToolCall(
		0, "done", domain.ToolCallCompleted, false, time.Millisecond, false, testNow,
	))
	require.Equal(t, domain.ToolCallRunning, byValue.ToolCalls()[0].Status)
	require.Empty(t, byValue.ToolCalls()[0].Result)
	require.Equal(t, domain.ToolCallRunning, clone.ToolCalls()[0].Status)
	require.Empty(t, clone.ToolCalls()[0].Result)
	goClone := reply.Clone()
	require.Equal(t, domain.ToolCallCompleted, goClone.ToolCalls()[0].Status)
	require.Equal(t, "done", goClone.ToolCalls()[0].Result)
}

func TestRestoreMessageArtifacts(t *testing.T) {
	t.Run("assistant artifacts restored", func(t *testing.T) {
		calls := []domain.ToolCallRecord{
			{
				ID:        "call_1",
				Name:      "web_search",
				Arguments: `{"q":"lily"}`,
				Result:    `{"hits":3}`,
				Status:    domain.ToolCallCompleted,
				Duration:  120 * time.Millisecond,
			},
			{
				ID:        "tc_2",
				Name:      "clock",
				Result:    "denied",
				Status:    domain.ToolCallFailed,
				IsError:   true,
				Duration:  time.Second,
				Truncated: true,
			},
		}
		msg, err := domain.RestoreMessage(
			mustMessageID(t),
			domain.RoleAssistant,
			"answer",
			domain.MessageCompleted,
			testNow,
			testNow,
			domain.RestoredArtifacts{Reasoning: "let me think", ToolCalls: calls},
			nil,
		)
		require.NoError(t, err)
		require.Equal(t, "let me think", msg.Reasoning())
		require.Equal(t, calls, msg.ToolCalls())
		calls[0].Name = "changed"
		require.Equal(t, "web_search", msg.ToolCalls()[0].Name)
	})

	t.Run("no artifacts gives empty reasoning and nil tool calls", func(t *testing.T) {
		msg, err := domain.RestoreMessage(
			mustMessageID(t),
			domain.RoleAssistant,
			"answer",
			domain.MessageCompleted,
			testNow,
			testNow,
			domain.RestoredArtifacts{},
			nil,
		)
		require.NoError(t, err)
		require.Empty(t, msg.Reasoning())
		require.Nil(t, msg.ToolCalls())
	})

	invalid := []struct {
		name      string
		role      domain.Role
		status    domain.MessageStatus
		artifacts domain.RestoredArtifacts
		wantErr   error
	}{
		{
			name:      "reasoning on user rejected",
			role:      domain.RoleUser,
			artifacts: domain.RestoredArtifacts{Reasoning: "thought"},
			wantErr:   domain.ErrInvalidMessageArtifacts,
		},
		{
			name: "tool calls on user rejected",
			role: domain.RoleUser,
			artifacts: domain.RestoredArtifacts{
				ToolCalls: []domain.ToolCallRecord{
					{ID: "call_1", Name: "clock", Status: domain.ToolCallCompleted},
				},
			},
			wantErr: domain.ErrInvalidMessageArtifacts,
		},
		{
			name:      "reasoning on system rejected",
			role:      domain.RoleSystem,
			artifacts: domain.RestoredArtifacts{Reasoning: "thought"},
			wantErr:   domain.ErrInvalidMessageArtifacts,
		},
		{
			name: "unknown tool status rejected",
			role: domain.RoleAssistant,
			artifacts: domain.RestoredArtifacts{
				ToolCalls: []domain.ToolCallRecord{
					{ID: "call_1", Name: "clock", Status: domain.ToolCallStatus("done")},
				},
			},
			wantErr: domain.ErrInvalidToolCall,
		},
		{
			name: "negative tool duration rejected",
			role: domain.RoleAssistant,
			artifacts: domain.RestoredArtifacts{
				ToolCalls: []domain.ToolCallRecord{{
					ID:       "call_1",
					Name:     "clock",
					Status:   domain.ToolCallCompleted,
					Duration: -time.Millisecond,
				}},
			},
			wantErr: domain.ErrInvalidToolCall,
		},
		{
			name: "empty tool name rejected",
			role: domain.RoleAssistant,
			artifacts: domain.RestoredArtifacts{
				ToolCalls: []domain.ToolCallRecord{
					{ID: "call_1", Status: domain.ToolCallCompleted},
				},
			},
			wantErr: domain.ErrInvalidToolCall,
		},
		{
			name: "empty tool id rejected",
			role: domain.RoleAssistant,
			artifacts: domain.RestoredArtifacts{
				ToolCalls: []domain.ToolCallRecord{
					{Name: "clock", Status: domain.ToolCallCompleted},
				},
			},
			wantErr: domain.ErrInvalidMessageArtifacts,
		},
		{
			name: "duplicate tool id rejected",
			role: domain.RoleAssistant,
			artifacts: domain.RestoredArtifacts{
				ToolCalls: []domain.ToolCallRecord{
					{ID: "call_1", Name: "clock", Status: domain.ToolCallCompleted},
					{ID: "call_1", Name: "web_search", Status: domain.ToolCallFailed},
				},
			},
			wantErr: domain.ErrInvalidMessageArtifacts,
		},
		{
			name:   "running tool call on completed message rejected",
			role:   domain.RoleAssistant,
			status: domain.MessageCompleted,
			artifacts: domain.RestoredArtifacts{
				ToolCalls: []domain.ToolCallRecord{
					{ID: "call_1", Name: "clock", Status: domain.ToolCallRunning},
				},
			},
			wantErr: domain.ErrInvalidToolCall,
		},
		{
			name:   "running tool call on failed message rejected",
			role:   domain.RoleAssistant,
			status: domain.MessageFailed,
			artifacts: domain.RestoredArtifacts{
				ToolCalls: []domain.ToolCallRecord{
					{ID: "call_1", Name: "clock", Status: domain.ToolCallRunning},
				},
			},
			wantErr: domain.ErrInvalidToolCall,
		},
		{
			name:   "running tool call on cancelled message rejected",
			role:   domain.RoleAssistant,
			status: domain.MessageCancelled,
			artifacts: domain.RestoredArtifacts{
				ToolCalls: []domain.ToolCallRecord{
					{ID: "call_1", Name: "clock", Status: domain.ToolCallRunning},
				},
			},
			wantErr: domain.ErrInvalidToolCall,
		},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			status := tc.status
			if status == "" {
				status = domain.MessageCompleted
			}
			_, err := domain.RestoreMessage(
				mustMessageID(t),
				tc.role,
				"",
				status,
				testNow,
				testNow,
				tc.artifacts,
				nil,
			)
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}
