package voiceprefs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type recordingWriter struct {
	mu     sync.Mutex
	order  *[]string
	ctxs   []context.Context
	micErr error
	vvErr  error
}

func (w *recordingWriter) record(name string, ctx context.Context) {
	w.mu.Lock()
	w.ctxs = append(w.ctxs, ctx)
	if w.order != nil {
		*w.order = append(*w.order, "settings:"+name)
	}
	w.mu.Unlock()
}

func (w *recordingWriter) UpdateMicrophoneEnabled(ctx context.Context, _ bool) error {
	w.record("microphoneEnabled", ctx)
	return w.micErr
}

func (w *recordingWriter) UpdateLilyVoiceEnabled(ctx context.Context, _ bool) error {
	w.record("lilyVoiceEnabled", ctx)
	return w.vvErr
}

type recordingReconciler struct {
	mu    sync.Mutex
	order *[]string
	ctxs  []context.Context
	err   error
	calls int
}

func (r *recordingReconciler) ApplyVoicePreferences(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	r.ctxs = append(r.ctxs, ctx)
	if r.order != nil {
		*r.order = append(*r.order, "voice:apply")
	}
	return r.err
}

func TestCoordinatorReconcilesAfterSuccessfulWrite(t *testing.T) {
	tests := []struct {
		name      string
		call      func(w Writer) error
		wantOrder []string
	}{
		{
			name: "microphone updated",
			call: func(w Writer) error {
				return w.UpdateMicrophoneEnabled(context.Background(), false)
			},
			wantOrder: []string{"settings:microphoneEnabled", "voice:apply"},
		},
		{
			name: "lily voice updated",
			call: func(w Writer) error {
				return w.UpdateLilyVoiceEnabled(context.Background(), false)
			},
			wantOrder: []string{"settings:lilyVoiceEnabled", "voice:apply"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var order []string
			writer := &recordingWriter{order: &order}
			reconciler := &recordingReconciler{order: &order}
			coord := New(writer, reconciler, nil)

			require.NoError(t, tc.call(coord))
			require.Equal(t, tc.wantOrder, order)
			require.Equal(t, 1, reconciler.calls)
		})
	}
}

func TestCoordinatorPassesSameContextToWriteAndReconcile(t *testing.T) {
	type ctxKey struct{}
	ctx := context.WithValue(context.Background(), ctxKey{}, "marker")
	writer := &recordingWriter{}
	reconciler := &recordingReconciler{}
	coord := New(writer, reconciler, nil)

	require.NoError(t, coord.UpdateMicrophoneEnabled(ctx, true))
	require.Len(t, writer.ctxs, 1)
	require.Len(t, reconciler.ctxs, 1)
	require.Equal(t, "marker", writer.ctxs[0].Value(ctxKey{}))
	require.Equal(t, "marker", reconciler.ctxs[0].Value(ctxKey{}))
}

func TestCoordinatorSkipsReconcileOnWriteError(t *testing.T) {
	var order []string
	boom := errors.New("save failed")
	writer := &recordingWriter{order: &order, micErr: boom, vvErr: boom}
	reconciler := &recordingReconciler{order: &order}
	coord := New(writer, reconciler, nil)

	require.ErrorIs(t, coord.UpdateMicrophoneEnabled(context.Background(), true), boom)
	require.ErrorIs(t, coord.UpdateLilyVoiceEnabled(context.Background(), true), boom)
	require.Equal(t, []string{"settings:microphoneEnabled", "settings:lilyVoiceEnabled"}, order)
	require.Zero(t, reconciler.calls)
}

func TestCoordinatorSwallowsAndLogsReconcileError(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	reconcileErr := errors.New("reconcile failed")
	writer := &recordingWriter{}
	reconciler := &recordingReconciler{err: reconcileErr}
	coord := New(writer, reconciler, logger)

	require.NoError(t, coord.UpdateMicrophoneEnabled(context.Background(), false))
	require.Equal(t, 1, reconciler.calls)
	require.Contains(t, logs.String(), "bootstrap: reconcile voice preferences")
	require.Contains(t, logs.String(), "microphoneEnabled")
	require.Contains(t, logs.String(), "reconcile failed")
}

func TestCoordinatorWithoutReconcilerIsNoOp(t *testing.T) {
	writer := &recordingWriter{}
	coord := New(writer, nil, nil)

	require.NoError(t, coord.UpdateMicrophoneEnabled(context.Background(), false))
	require.NoError(t, coord.UpdateLilyVoiceEnabled(context.Background(), false))
	require.Len(t, writer.ctxs, 2)
}
