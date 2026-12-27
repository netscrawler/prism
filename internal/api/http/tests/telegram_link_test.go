package tests

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/web"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

const (
	telegramLinkPath = "/api/v1/auth/telegram-link"
)

func telegramLinkServer(
	t *testing.T,
	botUsername string,
	current func(context.Context) bool,
) (*http2.Server, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	t.Cleanup(func() {
		if err := pool.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
	})

	log := slog.New(slog.DiscardHandler)
	deps := testWeb(log)

	deps.Sessions = auth.NewSessions(pool)
	deps.Auth = handlers.NewAuthHandler(
		auth.NewLogin(pool),
		deps.Sessions,
		nil,
		"",
		"Europe/Moscow",
		true,
		1024,
		log,
	).WithTelegramBotUsername(botUsername, current)
	deps.Users = handlers.NewUsersHandler(nil, deps.Sessions, 1024, log)

	return http2.New(
		&http2.Config{MaxBodyBytes: 1024}, &web.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log), deps, log,
	), pool
}

func postTelegramLink(
	s *http2.Server,
	bearer string,
) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, telegramLinkPath, http.NoBody)
	if bearer != "" {
		req.Header.Set(httplib.Authorization, "Bearer "+bearer)
	} else {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: gateTok})
		req.Header.Set(httplib.XCSRFToken, "csrf")
	}

	rec := httptest.NewRecorder()
	s.Router().Mux().ServeHTTP(rec, req)

	return rec
}

func expectTelegramLinkAccountLock(pool pgxmock.PgxPoolIface, id pgtype.UUID) {
	pool.ExpectBegin()
	expectTelegramLinkAccountLockState(pool, id, nil, auth.RoleAdmin, false)
}

func expectTelegramLinkAccountLockState(
	pool pgxmock.PgxPoolIface,
	id pgtype.UUID,
	telegramID *int64,
	role string,
	disabled bool,
) {
	pool.ExpectQuery("select telegram_id.* for update").WithArgs(id).
		WillReturnRows(pgxmock.NewRows([]string{
			"telegram_id", "disabled", "must_change_password", "source",
			"role", "ad_denied", "ad_checked_at", "revision",
		}).AddRow(telegramID, disabled, false, "local", role, false, pgtype.Timestamptz{}, int64(1)))
}

func expectActiveTelegramLinkSession(
	pool pgxmock.PgxPoolIface,
	actor pgtype.UUID,
	present bool,
) {
	session := pgtype.UUID{
		Bytes: uuid.MustParse(
			"00000000-0000-0000-0000-0000000000a1",
		),
		Valid: true,
	}

	rows := pgxmock.NewRows([]string{"id"})
	if present {
		rows.AddRow(session)
	}

	pool.ExpectQuery("from sessions where id.*for update").
		WithArgs(session, actor, pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows)
}

type telegramHashCapture struct{ hash []byte }

func (c *telegramHashCapture) Match(arg any) bool {
	hash, ok := arg.([]byte)

	c.hash = hash

	return ok
}

func TestServer_IssueTelegramLinkCode(t *testing.T) {
	current := func(context.Context) bool { return true }
	stale := func(context.Context) bool { return false }

	checkTelegramLinkCode(t, current, "Prism_test_bot", true, "Prism_test_bot")
	checkTelegramLinkCode(t, current, "", true, "")
	checkTelegramLinkCode(t, current, "Prism_test_bot?start=secret", true, "")
	checkTelegramLinkCode(t, stale, "Prism_test_bot", false, "")
	checkTelegramLinkCode(t, nil, "", false, "")
}

func checkTelegramLinkCode(
	t *testing.T,
	current func(context.Context) bool,
	username string,
	available bool,
	want string,
) {
	t.Helper()

	srv, pool := telegramLinkServer(t, username, current)
	acc := pgtype.UUID{
		Bytes: uuid.MustParse("00000000-0000-0000-0000-00000000acc1"),
		Valid: true,
	}
	expires := time.Date(2026, 10, 25, 9, 10, 0, 0, time.UTC)
	previous := ""

	for i := range 6 {
		lookupGate(pool, false)
		expectTelegramLinkAccountLock(pool, acc)
		expectActiveTelegramLinkSession(pool, acc, true)
		pool.ExpectQuery("from telegram_link_issues").WithArgs(acc).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(i)))

		if i == 5 {
			pool.ExpectRollback()

			rec := postTelegramLink(srv, "")
			if rec.Code != http.StatusTooManyRequests ||
				!strings.Contains(rec.Body.String(), `"rate_limited"`) {
				t.Fatalf("sixth request: %d %s", rec.Code, rec.Body)
			}

			break
		}

		var captured telegramHashCapture

		pool.ExpectQuery(`insert into telegram_link_codes.*on conflict \(account_id\) do update set code_hash = excluded.code_hash`).
			WithArgs(acc, &captured).
			WillReturnRows(pgxmock.NewRows([]string{"expires_at"}).AddRow(expires))
		pool.ExpectExec("insert into telegram_link_issues").WithArgs(acc).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		pool.ExpectExec("insert into audit_events").WithArgs(
			acc, pgxmock.AnyArg(), pgxmock.AnyArg(), "session", "telegram_link.issue", "account",
			uuid.UUID(acc.Bytes).
				String(),
			"success", []byte("{}"), pgxmock.AnyArg(),
		).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		pool.ExpectCommit()

		rec := postTelegramLink(srv, "")
		if rec.Code != http.StatusCreated ||
			rec.Header().Get(httplib.CacheControl) != "no-store" {
			t.Fatalf("request %d: %d %s", i+1, rec.Code, rec.Body)
		}

		validateOpenAPIResponse(t, "POST /api/v1/auth/telegram-link", rec)

		var body struct {
			Code         string `json:"code"`
			ExpiresAt    string `json:"expires_at"`
			BotAvailable bool   `json:"bot_available"`
			BotUsername  string `json:"bot_username"`
		}

		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}

		if body.BotAvailable != available || body.BotUsername != want ||
			strings.Contains(rec.Body.String(), "?start=secret") {
			t.Fatalf("unexpected bot availability or name for %q", username)
		}

		raw, err := base64.RawURLEncoding.Strict().DecodeString(body.Code)
		if err != nil || len(raw) != 16 || body.Code == previous ||
			body.ExpiresAt != "2026-10-25T09:10:00.000Z" ||
			!bytes.Equal(captured.hash, auth.HashToken(body.Code)) {
			t.Fatalf("invalid code or expiry on issuance %d", i+1)
		}

		previous = body.Code
	}
}

func TestServer_IssueTelegramLinkCodeRejectsBearer(t *testing.T) {
	srv, pool := telegramLinkServer(t, "", nil)
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	now := time.Now()

	const token = "api_telegram-link-test"

	pool.ExpectQuery("from api_tokens t join accounts a").
		WithArgs(auth.HashToken(token)).
		WillReturnRows(pgxmock.NewRows([]string{
			"id",
			"account_id",
			"expires_at",
			"last_used_at",
			"revoked_at",
			"login",
			"display_name",
			"email",
			"source",
			"role",
			"permissions",
			"disabled",
			"must_change_password",
			"ad_denied",
			"ad_checked_at",
			"telegram_linked",
		}).AddRow(id, id, now.Add(time.Hour), now, nil, "alice", "Alice", "", "local", "viewer",
			[]string{}, false, false, false, pgtype.Timestamptz{}, false))
	expectTelegramLinkRejection(
		pool,
		id,
		audit.MethodToken,
		auth.AuditTelegramLinkIssue,
		audit.ResultDenied,
	)

	rec := postTelegramLink(srv, token)
	if rec.Code != http.StatusForbidden ||
		!strings.Contains(rec.Body.String(), `"session_required"`) {
		t.Fatalf("bearer request: %d %s", rec.Code, rec.Body)
	}
}

func TestServer_IssueTelegramLinkCodeRechecksSessionAfterLock(t *testing.T) {
	srv, pool := telegramLinkServer(t, "", nil)
	acc := pgtype.UUID{
		Bytes: uuid.MustParse("00000000-0000-0000-0000-00000000acc1"),
		Valid: true,
	}

	lookupGate(pool, false)
	expectTelegramLinkAccountLock(pool, acc)
	expectActiveTelegramLinkSession(pool, acc, false)
	pool.ExpectRollback()
	expectTelegramLinkRejection(
		pool,
		acc,
		audit.MethodSession,
		auth.AuditTelegramLinkIssue,
		audit.ResultDenied,
	)

	rec := postTelegramLink(srv, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session: %d %s", rec.Code, rec.Body)
	}
}

func TestServer_IssueTelegramLinkCodeAuditsAlreadyLinked(t *testing.T) {
	srv, pool := telegramLinkServer(t, "", nil)
	acc := pgtype.UUID{
		Bytes: uuid.MustParse(
			"00000000-0000-0000-0000-00000000acc1",
		),
		Valid: true,
	}
	telegramID := int64(42)

	lookupGate(pool, false)
	pool.ExpectBegin()
	expectTelegramLinkAccountLockState(
		pool,
		acc,
		&telegramID,
		auth.RoleAdmin,
		false,
	)
	expectActiveTelegramLinkSession(pool, acc, true)
	pool.ExpectRollback()
	expectTelegramLinkRejection(
		pool,
		acc,
		audit.MethodSession,
		auth.AuditTelegramLinkIssue,
		audit.ResultConflict,
	)

	rec := postTelegramLink(srv, "")
	if rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), `"telegram_already_linked"`) {
		t.Fatalf("already linked: %d %s", rec.Code, rec.Body)
	}
}

func TestServer_UnlinkTelegramRevokesOutstandingCode(t *testing.T) {
	srv, pool := telegramLinkServer(t, "", nil)
	acc := pgtype.UUID{
		Bytes: uuid.MustParse("00000000-0000-0000-0000-00000000acc1"),
		Valid: true,
	}

	lookupGate(pool, false)
	expectTelegramLinkAccountLock(pool, acc)
	expectActiveTelegramLinkSession(pool, acc, true)
	expectTelegramUnlink(pool, acc, acc, 0)

	rec := deleteTelegramLink(srv, telegramLinkPath, "")
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("unlink: %d %s", rec.Code, rec.Body)
	}
}

func TestServer_AdminUnlinkTelegramRequiresCurrentRevision(t *testing.T) {
	srv, pool := telegramLinkServer(t, "", nil)
	actor := pgtype.UUID{
		Bytes: uuid.MustParse("00000000-0000-0000-0000-00000000acc1"),
		Valid: true,
	}
	target := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	targetID := uuid.UUID(target.Bytes).String()
	path := "/api/v1/users/" + targetID + "/telegram-link"
	tag := httplib.ETag("user", targetID, 4)

	lookupGate(pool, false)

	if rec := deleteTelegramLink(
		srv,
		path,
		"",
	); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match: %d %s", rec.Code, rec.Body)
	}

	lookupGate(pool, false)
	expectAdminTelegramLinkLocks(
		pool,
		actor,
		target,
		4,
		auth.RoleAdmin,
		false,
		true,
	)
	pool.ExpectRollback()
	expectTelegramLinkRejection(
		pool,
		actor,
		audit.MethodSession,
		auth.AuditTelegramLinkUnlink,
		audit.ResultConflict,
	)

	rec := deleteTelegramLink(srv, path, httplib.ETag("user", targetID, 3))
	if rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), `"version_conflict"`) ||
		!strings.Contains(rec.Body.String(), `"revision":4`) {
		t.Fatalf("stale If-Match: %d %s", rec.Code, rec.Body)
	}

	lookupGate(pool, false)
	expectAdminTelegramLinkLocks(
		pool,
		actor,
		target,
		4,
		auth.RoleAdmin,
		false,
		true,
	)
	expectTelegramUnlink(pool, actor, target, 1)

	if rec := deleteTelegramLink(
		srv,
		path,
		tag,
	); rec.Code != http.StatusNoContent ||
		rec.Body.Len() != 0 {
		t.Fatalf("unlink disabled account: %d %s", rec.Code, rec.Body)
	}
}

func TestServer_AdminUnlinkTelegramRechecksActor(t *testing.T) {
	for _, tt := range []struct {
		name           string
		role           string
		disabled       bool
		sessionPresent bool
		status         int
	}{
		{"revoked session", auth.RoleAdmin, false, false, http.StatusUnauthorized},
		{"disabled account", auth.RoleAdmin, true, false, http.StatusUnauthorized},
		{"demoted account", auth.RoleViewer, false, true, http.StatusForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv, pool := telegramLinkServer(t, "", nil)
			actor := pgtype.UUID{
				Bytes: uuid.MustParse("00000000-0000-0000-0000-00000000acc1"),
				Valid: true,
			}
			target := pgtype.UUID{Bytes: uuid.New(), Valid: true}
			targetID := uuid.UUID(target.Bytes).String()
			path := "/api/v1/users/" + targetID + "/telegram-link"

			lookupGate(pool, false)
			expectAdminTelegramLinkLocks(
				pool,
				actor,
				target,
				4,
				tt.role,
				tt.disabled,
				tt.sessionPresent,
			)
			pool.ExpectRollback()
			expectTelegramLinkRejection(
				pool,
				actor,
				audit.MethodSession,
				auth.AuditTelegramLinkUnlink,
				audit.ResultDenied,
			)

			rec := deleteTelegramLink(
				srv,
				path,
				httplib.ETag("user", targetID, 4),
			)
			if rec.Code != tt.status ||
				strings.Contains(rec.Body.String(), targetID) {
				t.Fatalf("admin unlink: %d %s", rec.Code, rec.Body)
			}
		})
	}
}

func expectAdminTelegramLinkLocks(
	pool pgxmock.PgxPoolIface,
	actor, target pgtype.UUID,
	revision int64,
	role string,
	disabled, sessionPresent bool,
) {
	pool.ExpectBegin()
	pool.ExpectQuery("LockTelegramLinkAccounts.*order by id for update").
		WithArgs(actor, target).
		WillReturnRows(pgxmock.NewRows([]string{"id", "revision"}).AddRow(actor, int64(1)).AddRow(target, revision))
	expectTelegramLinkAccountLockState(pool, actor, nil, role, disabled)

	if !disabled {
		expectActiveTelegramLinkSession(pool, actor, sessionPresent)
	}
}

func expectTelegramLinkRejection(
	pool pgxmock.PgxPoolIface,
	actor pgtype.UUID,
	method audit.Method,
	action string,
	result audit.Result,
) {
	pool.ExpectExec("insert into audit_events").
		WithArgs(actor, pgxmock.AnyArg(), pgxmock.AnyArg(),
			string(
				method,
			), action, "account", "", string(result), []byte("{}"), pgxmock.AnyArg(),
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
}

func expectTelegramUnlink(
	pool pgxmock.PgxPoolIface,
	actor, target pgtype.UUID,
	changed int64,
) {
	pool.ExpectExec("update accounts set telegram_id = null, revision").
		WithArgs(target).
		WillReturnResult(pgxmock.NewResult("UPDATE", changed))
	pool.ExpectExec("delete from telegram_link_codes").WithArgs(target).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectExec("CancelQueuedTelegramDeliveries").WithArgs(target).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectExec("insert into audit_events").
		WithArgs(actor, pgxmock.AnyArg(), pgxmock.AnyArg(),
			"session", "telegram_link.unlink", "account", uuid.UUID(target.Bytes).String(), "success", []byte("{}"), pgxmock.AnyArg(),
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()
}

func deleteTelegramLink(
	s *http2.Server,
	path, etag string,
) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodDelete, path, http.NoBody)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: gateTok})
	req.Header.Set(httplib.XCSRFToken, "csrf")

	if etag != "" {
		req.Header.Set(httplib.IfMatch, etag)
	}

	rec := httptest.NewRecorder()
	s.Router().Mux().ServeHTTP(rec, req)

	return rec
}
