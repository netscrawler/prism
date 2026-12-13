package logger

import (
	"context"
	"log/slog"
)

// ctxKey отделяет ключи журнала в контексте от ключей других пакетов.
type ctxKey string

// Ключи ниже связывают дополнительные поля журнала с контекстом.
const (
	// slogFields задаёт ключ для полей slog в контексте.
	slogFields ctxKey = "slog_fields"
)

// contextHandler добавляет поля из контекста к записям slog.
type contextHandler struct {
	// Handler передаёт записи базовому обработчику slog.
	slog.Handler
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

// AppendCtx добавляет атрибуты к контексту для последующих записей журнала.
func AppendCtx(parent context.Context, attr ...slog.Attr) context.Context {
	if parent == nil {
		parent = context.Background()
	}

	if v, ok := parent.Value(slogFields).([]slog.Attr); ok {
		v = append(v, attr...)

		return context.WithValue(parent, slogFields, v)
	}

	v := make([]slog.Attr, 0, len(attr))

	v = append(v, attr...)

	return context.WithValue(parent, slogFields, v)
}
