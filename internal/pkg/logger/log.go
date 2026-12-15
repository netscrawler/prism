package logger

import (
	"context"
	"log/slog"
	"slices"
)

// ctxKey отделяет ключи журнала в контексте от ключей других пакетов.
type ctxKey string

// Ключи ниже связывают дополнительные поля журнала с контекстом.
const (
	// slogFields задаёт ключ для полей slog в контексте.
	slogFields   ctxKey = "slog_fields"
	suppressLogs ctxKey = "suppress_logs"
)

// contextHandler добавляет поля из контекста к записям slog.
type contextHandler struct {
	// Handler передаёт записи базовому обработчику slog.
	slog.Handler
}

// Enabled пропускает записи, отключённые для конкретной операции.
func (h contextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return ctx.Value(suppressLogs) != true && h.Handler.Enabled(ctx, level)
}

// Handle добавляет атрибуты из контекста к записи и передаёт её вложенному обработчику.
func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if attrs, ok := ctx.Value(slogFields).([]slog.Attr); ok {
		for _, v := range attrs {
			r.AddAttrs(v)
		}
	}

	return h.Handler.Handle(ctx, r)
}

// WithAttrs сохраняет обработку атрибутов контекста в дочернем логгере.
func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{Handler: h.Handler.WithAttrs(attrs)}
}

// WithGroup сохраняет обработку атрибутов контекста внутри группы.
func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{Handler: h.Handler.WithGroup(name)}
}

// AppendCtx добавляет атрибуты к контексту для последующих записей журнала.
func AppendCtx(parent context.Context, attr ...slog.Attr) context.Context {
	if parent == nil {
		parent = context.Background()
	}

	if previous, ok := parent.Value(slogFields).([]slog.Attr); ok {
		return context.WithValue(
			parent,
			slogFields,
			slices.Concat(previous, attr),
		)
	}

	return context.WithValue(parent, slogFields, slices.Clone(attr))
}

// WithoutLogs отключает подробные записи операций в этом контексте.
func WithoutLogs(ctx context.Context) context.Context {
	return context.WithValue(ctx, suppressLogs, true)
}
