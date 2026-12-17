// Package audit пишет события аудита в той же транзакции, что и изменение.
package audit

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"reflect"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Method обозначает способ аутентификации инициатора аудируемого действия.
type Method string

// Способы ниже обозначают источник действия в журнале аудита.
const (
	// MethodSession обозначает вход с пользовательской сессией.
	MethodSession Method = "session"
	// MethodToken обозначает вход по токену.
	MethodToken Method = "token"
	// MethodBot обозначает действие бота.
	MethodBot Method = "bot"
	// MethodCtl отмечает обслуживание после восстановления и прежние команды.
	MethodCtl Method = "ctl"
	// MethodSystem обозначает системное действие.
	MethodSystem Method = "system"
)

// Result обозначает итог аудируемого действия.
type Result string

// Результаты ниже обозначают исход действия в журнале аудита.
const (
	// ResultSuccess обозначает успешное действие.
	ResultSuccess Result = "success"
	// ResultDenied обозначает отказ в доступе.
	ResultDenied Result = "denied"
	// ResultConflict обозначает конфликт состояния.
	ResultConflict Result = "conflict"
	// ResultFailed обозначает ошибку выполнения.
	ResultFailed Result = "failed"
)

// Actor описывает инициатора действия; нулевой ID и невалидный IP означают отсутствие этих данных.
type Actor struct {
	// ID содержит идентификатор учётной записи или нулевой UUID для системного действия.
	ID uuid.UUID
	// Login содержит логин инициатора действия.
	Login string
	// IP содержит IP-адрес инициатора, если он известен.
	IP netip.Addr
	// Method содержит способ аутентификации инициатора.
	Method Method
	// OpID содержит идентификатор операции вне HTTP-запроса.
	OpID string
}

// Event описывает действие и результат для записи в журнал аудита.
type Event struct {
	// Action называет выполненное действие.
	Action string
	// ObjectType называет тип изменённого объекта.
	ObjectType string
	// ObjectKey содержит ключ изменённого объекта.
	ObjectKey string
	// Result содержит итог действия.
	Result Result
	// Details содержит дополнительные значения аудируемого действия.
	Details map[string]any
}

// actorKey служит ключом контекста для инициатора действия.
type actorKey struct{}

// WithActor помещает инициатора аудируемого действия в контекст.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom возвращает инициатора из контекста и признак его наличия.
func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)

	return a, ok
}

// Write записывает событие аудита в транзакции изменения объекта.
func Write(ctx context.Context, q *sqlcgen.Queries, e Event) error {
	a, ok := ActorFrom(ctx)
	if !ok {
		return errors.New("audit: no actor in context")
	}

	details := []byte("{}")
	if len(e.Details) > 0 {
		var err error

		if details, err = json.Marshal(e.Details); err != nil {
			return fmt.Errorf("marshal audit details: %w", err)
		}
	}

	reqID := a.OpID
	if reqID == "" {
		reqID = httplib.RequestIDFrom(ctx)
	}

	var ip *netip.Addr

	if a.IP.IsValid() {
		ip = &a.IP
	}

	if err := q.InsertAuditEvent(ctx, sqlcgen.InsertAuditEventParams{
		ActorID:    pgtype.UUID{Bytes: a.ID, Valid: a.ID != uuid.Nil},
		ActorLogin: a.Login,
		ActorIp:    ip,
		Method:     string(a.Method),
		Action:     e.Action,
		ObjectType: e.ObjectType,
		ObjectKey:  e.ObjectKey,
		Result:     string(e.Result),
		Details:    details,
		RequestID:  reqID,
	}); err != nil {
		return fmt.Errorf("insert audit event: %w", err)
	}

	return nil
}

// WriteStandalone пишет событие отказа/конфликта отдельной транзакцией после отката основной
// и всегда возвращает cause: исходное действие уже отклонено, поэтому сбой аудита только логируется.
func WriteStandalone(
	ctx context.Context,
	pool interface {
		// Begin открывает транзакцию для записи события аудита.
		Begin(context.Context) (pgx.Tx, error)
	},
	log *slog.Logger,
	e Event,
	cause error,
) error {
	if err := db.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		return Write(ctx, q, e)
	}); err != nil {
		log.ErrorContext(ctx, "write audit event",
			slog.String("action", e.Action),
			slog.String("result", string(e.Result)),
			slog.Any("error", err))
	}

	return cause
}

// Diff берёт только поля из allowed (json-имена): это разрешённый перечень, а не маскирование.
func Diff(old, updated any, allowed ...string) (map[string]any, error) {
	oldM, err := toMap(old)
	if err != nil {
		return nil, err
	}

	newM, err := toMap(updated)
	if err != nil {
		return nil, err
	}

	res := map[string]any{}

	for _, k := range allowed {
		ov, oldOK := oldM[k]
		nv, newOK := newM[k]

		if (!oldOK && !newOK) || (oldOK && newOK && reflect.DeepEqual(ov, nv)) {
			continue
		}

		ch := map[string]any{"new": nv}
		if old != nil {
			ch["old"] = ov
		}

		res[k] = ch
	}

	return res, nil
}

// toMap преобразует значение в карту по его JSON-представлению для сравнения полей.
func toMap(v any) (map[string]any, error) {
	if v == nil {
		return map[string]any{}, nil
	}

	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal diff value: %w", err)
	}

	var m map[string]any

	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("unmarshal diff value: %w", err)
	}

	return m, nil
}
