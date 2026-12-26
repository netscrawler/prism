// Package guard проверяет право запуска непосредственно перед сетевой попыткой.
package guard

import (
	"context"

	"prism/internal/pkg/retry"
)

type (
	contextKey     struct{}
	chatKey        struct{}
	destinationKey struct{}
)

// WithDestinationCheck проверяет адрес при каждой попытке, включая загрузку вложений.
func WithDestinationCheck(
	ctx context.Context,
	check func(context.Context) error,
) context.Context {
	return context.WithValue(ctx, destinationKey{}, check)
}

// CheckDestination не отзывает доступ ко всему отчёту при смене одного адреса.
func CheckDestination(ctx context.Context) error {
	if check, ok := ctx.Value(destinationKey{}).(func(context.Context) error); ok {
		return check(ctx)
	}

	return nil
}

// WithChatCheck ограничивает проверку одним адресатом, не отменяя весь запуск.
func WithChatCheck(
	ctx context.Context,
	check func(context.Context) error,
) context.Context {
	return context.WithValue(ctx, chatKey{}, check)
}

// state хранит итог проверок и факт подтверждённой доставки в рамках запуска.
// Оркестратор отправляет сообщения последовательно.
type state struct {
	check     func(context.Context) error
	err       error
	confirmed bool
}

// WithCheck связывает повторную проверку с исполнением одного запуска.
func WithCheck(
	ctx context.Context,
	check func(context.Context) error,
) context.Context {
	return context.WithValue(ctx, contextKey{}, &state{check: check})
}

// Outcome возвращает первый отказ проверки и наличие подтверждённой доставки.
func Outcome(ctx context.Context) (bool, error) {
	if s, ok := ctx.Value(contextKey{}).(*state); ok {
		return s.confirmed, s.err
	}

	return false, nil
}

// Check выполняет свежую проверку и прекращает дальнейшие попытки после первого отказа.
func Check(ctx context.Context) error {
	s, ok := ctx.Value(contextKey{}).(*state)
	if !ok {
		return nil
	}

	if s.err == nil {
		s.err = s.check(ctx)
	}

	return s.err
}

// Attempt проверяет право перед сетевым вызовом. Подготовительная загрузка не подтверждает доставку.
func Attempt(
	ctx context.Context,
	confirmsDelivery bool,
	send func(context.Context) error,
) error {
	if err := Check(ctx); err != nil {
		return retry.Permanent(err)
	}

	if err := CheckDestination(ctx); err != nil {
		return retry.Permanent(err)
	}

	if check, ok := ctx.Value(chatKey{}).(func(context.Context) error); ok {
		if err := check(ctx); err != nil {
			return retry.Permanent(err)
		}
	}

	err := send(ctx)
	if err == nil && confirmsDelivery {
		if s, ok := ctx.Value(contextKey{}).(*state); ok {
			s.confirmed = true
		}
	}

	return err
}
