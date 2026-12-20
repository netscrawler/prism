package auth

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"testing"
	"time"

	"prism/internal/audit"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Константы ниже задают SQL-операции смены и сброса паролей в тестах.
const (
	// newPW — новый пароль в тестах.
	newPW = "BrandNewPassword-1!"
	// getByIDSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	getByIDSQL = "select id, login"
	// chgPwSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	chgPwSQL = "must_change_password = false"
	// resetPwSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	resetPwSQL = "must_change_password = true, failed_logins = 0"
	// delSessSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	delSessSQL = "delete from sessions where account_id"
	// revokeAllSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	revokeAllSQL = "update api_tokens set revoked_at"
	// delLinkCodesSQL — фрагмент SQL для отзыва выданного кода.
	delLinkCodesSQL = "delete from telegram_link_codes"
)

// Идентификаторы ниже задают учётные записи для проверок смены пароля.
var (
	// pwID — фиксированный идентификатор тестовой записи.
	pwID = uuid.MustParse("00000000-0000-0000-0000-00000000c0de")
	// pwTarget — фиксированный идентификатор тестовой записи.
	pwTarget = uuid.MustParse("00000000-0000-0000-0000-00000000ffee")
	// pwAdmin — фиксированный идентификатор тестовой записи.
	pwAdmin = uuid.MustParse("00000000-0000-0000-0000-00000000a000")
)

// details сверяет детали события аудита как JSON-объект: порядок ключей у
// encoding/json/v2 для map не определён, сравниваются значения счётчиков.
type details map[string]any

// Match запоминает аргумент запроса, переданный заглушке БД.
func (d details) Match(v any) bool {
	b, ok := v.([]byte)
	if !ok {
		return false
	}

	var got map[string]any

	if err := json.Unmarshal(b, &got); err != nil || len(got) != len(d) {
		return false
	}

	for k, want := range d {
		if fmt.Sprint(got[k]) != fmt.Sprint(want) {
			return false
		}
	}

	return true
}

// accByID возвращает строку GetAccountByIDForUpdate: порядок колонок —
// как в сгенерированном Scan.
func accByID(
	id uuid.UUID,
	login, source string,
	hash *string,
	failed int32,
	locked pgtype.Timestamptz,
) *pgxmock.Rows {
	return pgxmock.NewRows([]string{
		"id", "login", "display_name", "email", "role", "source",
		"permissions", "password_hash", "must_change_password",
		"failed_logins", "locked_until", "disabled", "telegram_linked",
	}).AddRow(
		pgID(id), login, "Ivan", "i@x.io", "admin", source, []string{},
		hash, false, failed, locked, false, false,
	)
}

// expectGetByID ожидает чтение учётки по id после блокировки.
func expectGetByID(pool pgxmock.PgxPoolIface, row *pgxmock.Rows) {
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(row)
}

// expectRevokeAll ожидает отзыв сессий, токенов и кода привязки учётки.
func expectRevokeAll(
	pool pgxmock.PgxPoolIface,
	id uuid.UUID,
	sessions, tokens, codes int64,
) {
	pool.ExpectExec(delSessSQL).WithArgs(pgID(id)).
		WillReturnResult(pgxmock.NewResult("DELETE", sessions))
	pool.ExpectExec(revokeAllSQL).WithArgs(pgID(id), ts(0)).
		WillReturnResult(pgxmock.NewResult("UPDATE", tokens))
	pool.ExpectExec(delLinkCodesSQL).WithArgs(pgID(id)).
		WillReturnResult(pgxmock.NewResult("DELETE", codes))
}

// TestChangePassword проверяет смену локального пароля.
func TestChangePassword(t *testing.T) {
	s, pool := newSessions(t)

	expectPrelude(pool, pwID)
	expectGetByID(
		pool,
		accByID(pwID, "ivanov", "local", &testHash, 0, pgtype.Timestamptz{}),
	)

	var hash capture

	pool.ExpectExec(chgPwSQL).WithArgs(pgID(pwID), &hash).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectRevokeAll(pool, pwID, 3, 2, 0)
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwID), "ivanov", &testIP, "session", "password.change", "account",
		"ivanov", "success",
		details{"api_tokens": 2, "link_codes": 0, "sessions": 3}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectExec(insertSQL).WithArgs(
		pgxmock.AnyArg(), pgID(pwID), pgxmock.AnyArg(), pgxmock.AnyArg(),
		ts(0), ts(0), &testIP, "Mozilla",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	acc, token, csrf, err := s.ChangePassword(
		t.Context(), pwID, testPW, newPW, testIP, "Mozilla",
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if acc.ID != pwID || acc.Login != "ivanov" || acc.MustChangePassword {
		t.Fatalf("acc = %+v", acc)
	}

	if len(token) != 43 || len(csrf) != 43 || token == csrf {
		t.Fatalf("token=%q csrf=%q", token, csrf)
	}

	got := *hash.args[0].(*string)
	if got == testHash || !CheckPassword(got, newPW) {
		t.Fatal("password_hash is not argon2id(new password)")
	}
}

// TestChangePassword_WrongCurrent проверяет отказ при неверном текущем пароле.
func TestChangePassword_WrongCurrent(t *testing.T) {
	s, pool := newSessions(t)

	expectPrelude(pool, pwID)
	expectGetByID(
		pool,
		accByID(pwID, "ivanov", "local", &testHash, 0, pgtype.Timestamptz{}),
	)
	pool.ExpectRollback()

	_, _, _, err := s.ChangePassword(
		t.Context(), pwID, "WrongCurrent-123!", newPW, testIP, "",
	)
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestChangePassword_NotLocal проверяет запрет смены пароля внешней учётной записи.
func TestChangePassword_NotLocal(t *testing.T) {
	s, pool := newSessions(t)

	expectPrelude(pool, pwID)
	expectGetByID(
		pool, accByID(pwID, "ivanov", "ldap", nil, 0, pgtype.Timestamptz{}),
	)
	pool.ExpectRollback()

	_, _, _, err := s.ChangePassword(
		t.Context(),
		pwID,
		testPW,
		newPW,
		testIP,
		"",
	)
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestChangePassword_InvalidNew проверяет отказ при недопустимом новом пароле.
func TestChangePassword_InvalidNew(t *testing.T) {
	s, _ := newSessions(t)

	// Новый пароль проверяется до транзакции: в БД не должно уйти ничего.
	_, _, _, err := s.ChangePassword(
		t.Context(),
		pwID,
		testPW,
		"короткий",
		testIP,
		"",
	)
	if !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("err = %v", err)
	}
}

// TestChangePassword_RevokesLinkCodes проверяет отзыв кодов привязки после смены пароля.
func TestChangePassword_RevokesLinkCodes(t *testing.T) {
	s, pool := newSessions(t)

	expectPrelude(pool, pwID)
	expectGetByID(
		pool,
		accByID(pwID, "ivanov", "local", &testHash, 0, pgtype.Timestamptz{}),
	)

	pool.ExpectExec(chgPwSQL).WithArgs(pgID(pwID), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectRevokeAll(pool, pwID, 2, 0, 1)
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwID), "ivanov", &testIP, "session", "password.change", "account",
		"ivanov", "success",
		details{"api_tokens": 0, "link_codes": 1, "sessions": 2}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectExec(insertSQL).WithArgs(
		pgxmock.AnyArg(), pgID(pwID), pgxmock.AnyArg(), pgxmock.AnyArg(),
		ts(0), ts(0), pgxmock.AnyArg(), pgxmock.AnyArg(),
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	if _, _, _, err := s.ChangePassword(
		t.Context(), pwID, testPW, newPW, testIP, "",
	); err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestResetPassword проверяет сброс локального пароля администратором.
func TestResetPassword(t *testing.T) {
	s, pool := newSessions(t)

	expectPrelude(pool, pwTarget)
	// Заблокированная учётка: сброс снимает блокировку.
	expectGetByID(
		pool,
		accByID(pwTarget, "target", "local", &testHash, 3, ts(time.Hour)),
	)

	var hash capture

	pool.ExpectExec(resetPwSQL).WithArgs(pgID(pwTarget), &hash).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectRevokeAll(pool, pwTarget, 1, 1, 0)
	pool.ExpectExec("update public_links set revoked_at").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 2))
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "password.reset", "account",
		"target", "success",
		details{
			"api_tokens":   1,
			"link_codes":   0,
			"sessions":     1,
			"public_links": 2,
		}, "",
	).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	ctx := audit.WithActor(t.Context(), audit.Actor{
		ID: pwAdmin, Login: "admin", IP: testIP, Method: audit.MethodSession,
	})

	if err := s.ResetPassword(ctx, pwTarget, newPW); err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	got := *hash.args[0].(*string)
	if got == testHash || !CheckPassword(got, newPW) {
		t.Fatal("password_hash is not argon2id(new password)")
	}
}

// TestResetPassword_NotFound проверяет ответ при сбросе пароля отсутствующей учётной записи.
func TestResetPassword_NotFound(t *testing.T) {
	s, pool := newSessions(t)

	expectPrelude(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnError(pgx.ErrNoRows)
	pool.ExpectRollback()

	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{ID: pwAdmin, Login: "admin"},
	)

	if err := s.ResetPassword(
		ctx,
		pwTarget,
		newPW,
	); !errors.Is(
		err,
		models.ErrNotFound,
	) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestResetPassword_NotLocal проверяет запрет сброса пароля внешней учётной записи.
func TestResetPassword_NotLocal(t *testing.T) {
	s, pool := newSessions(t)

	expectPrelude(pool, pwTarget)
	expectGetByID(
		pool, accByID(pwTarget, "target", "ldap", nil, 0, pgtype.Timestamptz{}),
	)
	pool.ExpectRollback()

	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{ID: pwAdmin, Login: "admin"},
	)

	if err := s.ResetPassword(
		ctx,
		pwTarget,
		newPW,
	); !errors.Is(
		err,
		models.ErrNotFound,
	) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestResetPassword_InvalidNew проверяет отказ при недопустимом новом пароле.
func TestResetPassword_InvalidNew(t *testing.T) {
	s, _ := newSessions(t)

	if err := s.ResetPassword(
		t.Context(),
		pwTarget,
		"too-short",
	); !errors.Is(
		err,
		ErrPasswordTooShort,
	) {
		t.Fatalf("err = %v", err)
	}
}
