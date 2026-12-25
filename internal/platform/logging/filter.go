package logging

import (
	"context"
	"log/slog"
)

// ExcludeMessages returns a logger that drops records whose message exactly
// matches one of messages and forwards everything else unchanged.
func ExcludeMessages(logger *slog.Logger, messages ...string) *slog.Logger {
	if logger == nil || len(messages) == 0 {
		return logger
	}
	excluded := make(map[string]struct{}, len(messages))
	for _, message := range messages {
		excluded[message] = struct{}{}
	}
	return slog.New(&filterHandler{next: logger.Handler(), excluded: excluded})
}

type filterHandler struct {
	next     slog.Handler
	excluded map[string]struct{}
}

func (h *filterHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *filterHandler) Handle(ctx context.Context, record slog.Record) error {
	if _, skip := h.excluded[record.Message]; skip {
		return nil
	}
	return h.next.Handle(ctx, record)
}

func (h *filterHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &filterHandler{next: h.next.WithAttrs(attrs), excluded: h.excluded}
}

func (h *filterHandler) WithGroup(name string) slog.Handler {
	return &filterHandler{next: h.next.WithGroup(name), excluded: h.excluded}
}
