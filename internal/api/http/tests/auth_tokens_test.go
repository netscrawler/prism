package tests

import (
	"bytes"
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"prism/internal/api/http/handlers"
	"prism/internal/api/http/middlewares"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Шаблоны ниже различают SQL-запросы создания, чтения и отзыва API-токенов.
const (
	// countTokQ содержит SQL-шаблон подсчёта активных API-токенов.
	countTokQ = "select count\\(\\*\\) from api_tokens"
	// insertTokQ содержит SQL-шаблон создания API-токена.
	insertTokQ = "insert into api_tokens"
	// listTokQ содержит SQL-шаблон чтения списка API-токенов.
	listTokQ = "from api_tokens where account_id"
	// getTokQ содержит SQL-шаблон чтения API-токена по идентификатору.
	getTokQ = "select id, revoked_at from api_tokens"
	// revokeTokQ содержит SQL-шаблон отзыва API-токена.
	revokeTokQ = "update api_tokens set revoked_at"
)

// accID задаёт ID учётной записи для тестов токенов.
var accID = uuid.MustParse("00000000-0000-0000-0000-00000000acc1")

// callTok вызывает обработчики токенов под Authenticate+CSRF, как в сервере.
func callTok(
	t *testing.T,
	setup func(pgxmock.PgxPoolIface),
	method, target, body string,
) *httptest.ResponseRecorder {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	expectLookup(pool)
	setup(pool)

	s := auth.NewSessions(pool)
	h := handlers.NewAuthHandler(
		auth.NewLogin(
			pool,
		),
		s,
		nil,
		"",
		testReportTimezone,
		true,
		1024,
		slog.New(slog.DiscardHandler),
	)
	wrap := func(f http.HandlerFunc) http.Handler {
		return middlewares.Authenticate(s, nil, slog.New(slog.DiscardHandler))(
			middlewares.CSRF("")(f),
		)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/auth/tokens", wrap(h.ListTokens))
	mux.Handle("POST /api/v1/auth/tokens", wrap(h.CreateToken))
	mux.Handle("DELETE /api/v1/auth/tokens/{token_id}", wrap(h.RevokeToken))

	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sessTok})
	req.Header.Set(httplib.XCSRFToken, sessCSRF)
	req.Header.Set(httplib.ContentType, "application/json")

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	return rec
}

// expectLockCount настраивает ожидания SQL-запроса для lock count.
func expectLockCount(p pgxmock.PgxPoolIface, n int64) {
	p.ExpectBegin()
	p.ExpectQuery("select source, role, disabled, ad_denied, ad_checked_at").
		WithArgs(pg(accID)).
		WillReturnRows(credentialAccountRow())
	p.ExpectQuery(countTokQ).WithArgs(pg(accID), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(n))
}

// tokArgs запоминает аргументы INSERT api_tokens.
type tokArgs struct {
	// args аргументы вызова SQL, сохранённые для проверки.
	args []any
}

// Match проверяет аргумент SQL-вызова в тесте.
func (c *tokArgs) Match(v any) bool {
	c.args = append(c.args, v)

	return true
}

// TestCreateToken проверяет создание API-токена.
func TestCreateToken(t *testing.T) {
	var a [7]tokArgs

	rec := callTok(t, func(p pgxmock.PgxPoolIface) {
		expectLockCount(p, 0)
		p.ExpectExec(insertTokQ).WithArgs(
			&a[0], &a[1], &a[2], &a[3], &a[4], &a[5], &a[6],
		).WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodPost, "/api/v1/auth/tokens", `{"name":"ci","ttl_days":30}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	var got struct {
		// Token — созданный токен.
		Token string `json:"token"`
		// Prefix — открытый префикс токена.
		Prefix string `json:"prefix"`
		// Name — имя созданного токена.
		Name string `json:"name"`
		// LastUsedAt — время последнего использования токена.
		LastUsedAt *string `json:"last_used_at"`
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(got.Token, "api_") || len(got.Token) != 47 ||
		got.Prefix != got.Token[:12] || got.Name != "ci" ||
		got.LastUsedAt != nil {
		t.Fatalf("body=%s", rec.Body)
	}

	if !bytes.Equal(a[3].args[0].([]byte), auth.HashToken(got.Token)) {
		t.Fatal("token_hash is not sha256(token)")
	}

	for i := range a {
		if a[i].args[0] == got.Token {
			t.Fatalf("plain token in INSERT arg %d", i)
		}
	}
}

// TestCreateToken_DefaultTTL проверяет срок действия токена по умолчанию.
func TestCreateToken_DefaultTTL(t *testing.T) {
	var created, expires tokArgs

	rec := callTok(t, func(p pgxmock.PgxPoolIface) {
		expectLockCount(p, 0)
		p.ExpectExec(insertTokQ).WithArgs(
			pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
			pgxmock.AnyArg(), pgxmock.AnyArg(), &created, &expires,
		).WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodPost, "/api/v1/auth/tokens", `{"name":"ci"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	c := created.args[0].(pgtype.Timestamptz).Time
	e := expires.args[0].(pgtype.Timestamptz).Time

	if e.Sub(c) != 90*24*time.Hour {
		t.Fatalf("ttl = %v", e.Sub(c))
	}
}

// TestCreateToken_Validation проверяет отказ при неверных параметрах нового токена.
func TestCreateToken_Validation(t *testing.T) {
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// body — тело тестового HTTP-запроса.
		body string
		// field — имя поля с ошибкой.
		field string
	}{
		{"ttl 366", `{"name":"ci","ttl_days":366}`, "ttl_days"},
		{"ttl 0", `{"name":"ci","ttl_days":0}`, "ttl_days"},
		{"empty name", `{"name":""}`, "name"},
		{"long name", `{"name":"` + strings.Repeat("я", 101) + `"}`, "name"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := callTok(
				t, func(pgxmock.PgxPoolIface) {},
				http.MethodPost, "/api/v1/auth/tokens", tc.body,
			)

			b := rec.Body.String()
			if rec.Code != http.StatusUnprocessableEntity ||
				!strings.Contains(b, "validation_failed") ||
				!strings.Contains(b, `"field":"`+tc.field+`"`) {
				t.Fatalf("status=%d body=%s", rec.Code, b)
			}
		})
	}
}

// TestCreateToken_Limit проверяет запрет создания токена сверх лимита.
func TestCreateToken_Limit(t *testing.T) {
	rec := callTok(t, func(p pgxmock.PgxPoolIface) {
		expectLockCount(p, 20)
		p.ExpectRollback()
	}, http.MethodPost, "/api/v1/auth/tokens", `{"name":"ci"}`)
	if rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "credential_limit") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestListTokens проверяет список API-токенов пользователя.
func TestListTokens(t *testing.T) {
	id := uuid.New()
	now := time.Now()

	rec := callTok(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectQuery(listTokQ).WithArgs(pg(accID)).WillReturnRows(
			pgxmock.NewRows([]string{
				"id",
				"name",
				"prefix",
				"created_at",
				"expires_at",
				"last_used_at",
			}).AddRow(pg(id), "ci", "api_abcdefgh", now, now, pgtype.Timestamptz{}),
		)
	}, http.MethodGet, "/api/v1/auth/tokens", "")

	b := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(b, `"token"`) ||
		!strings.Contains(b, `"prefix":"api_abcdefgh"`) ||
		!strings.Contains(b, `"last_used_at":null`) {
		t.Fatalf("status=%d body=%s", rec.Code, b)
	}
}

// TestRevokeToken проверяет отзыв API-токена.
func TestRevokeToken(t *testing.T) {
	id := uuid.New()
	cols := []string{"id", "revoked_at"}
	url := "/api/v1/auth/tokens/" + id.String()

	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// url — адрес тестового запроса.
		url string
		// setup — настройка ожиданий тестового хранилища.
		setup func(pgxmock.PgxPoolIface)
		// want — ожидаемый результат сценария.
		want int
	}{
		{"active", url, func(p pgxmock.PgxPoolIface) {
			p.ExpectBegin()
			p.ExpectQuery(getTokQ).WithArgs(pg(id), pg(accID)).WillReturnRows(
				pgxmock.NewRows(cols).AddRow(pg(id), pgtype.Timestamptz{}))
			p.ExpectExec(revokeTokQ).
				WithArgs(pg(id), pg(accID), pgxmock.AnyArg()).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
				WillReturnResult(pgxmock.NewResult("INSERT", 1))
			p.ExpectCommit()
		}, http.StatusNoContent},
		{"already revoked", url, func(p pgxmock.PgxPoolIface) {
			p.ExpectBegin()
			p.ExpectQuery(getTokQ).WithArgs(pg(id), pg(accID)).WillReturnRows(
				pgxmock.NewRows(cols).AddRow(pg(id), pgtype.Timestamptz{
					Time: time.Now(), Valid: true,
				}))
			p.ExpectCommit()
		}, http.StatusNoContent},
		{"unknown", url, func(p pgxmock.PgxPoolIface) {
			p.ExpectBegin()
			p.ExpectQuery(getTokQ).WithArgs(pg(id), pg(accID)).
				WillReturnError(pgx.ErrNoRows)
			p.ExpectCommit()
		}, http.StatusNotFound},
		{
			"bad uuid", "/api/v1/auth/tokens/x", func(pgxmock.PgxPoolIface) {},
			http.StatusNotFound,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := callTok(t, tc.setup, http.MethodDelete, tc.url, "")
			if rec.Code != tc.want {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
			}
		})
	}
}
