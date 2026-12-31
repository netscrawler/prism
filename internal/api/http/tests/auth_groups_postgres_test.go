package tests

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/dto"
	"prism/internal/api/http/handlers"
	"prism/internal/artifact"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/exploration"
	"prism/internal/integration"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
	"prism/internal/status"
	"prism/internal/testpostgres"
	"prism/internal/web"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// authClient хранит данные для запроса по сессии или API-токену.
type authClient struct {
	contentType string
	cookie      *http.Cookie
	csrf        string
	bearer      string
	etag        string
}

// newAuthCall отправляет запросы клиентов через общий HTTP-маршрутизатор с тестовой БД.
func newAuthCall(
	t *testing.T,
	pool *pgxpool.Pool,
) func(authClient, string, string, string, int) *httptest.ResponseRecorder {
	t.Helper()

	return newAuthCallWithIntegrations(t, pool, integration.New(pool, nil))
}

func newAuthCallWithIntegrations(
	t *testing.T,
	pool *pgxpool.Pool,
	settings *integration.Service,
) func(authClient, string, string, string, int) *httptest.ResponseRecorder {
	t.Helper()

	return newAuthCallWithServices(t, pool, settings, nil, nil)
}

func newAuthCallWithServices(
	t *testing.T,
	pool *pgxpool.Pool,
	settings *integration.Service,
	datasets *service.DatasetManager,
	artifacts *artifact.Store,
) func(authClient, string, string, string, int) *httptest.ResponseRecorder {
	t.Helper()

	const (
		authTestOrigin = "https://cabinet.example"
		maxBody        = 1024
	)

	log := slog.New(slog.DiscardHandler)
	deps := testWeb(log)

	deps.SystemStatus = handlers.SystemStatus(
		status.New(pool, "test", nil, func() bool { return true }, nil), log,
	)
	deps.Integrations = handlers.Integrations(settings, maxBody, log)

	limits := auth.NewExplorationLimits(pool)
	research := exploration.NewSessions(limits.Effective, time.Hour, log)
	t.Cleanup(func() { require.NoError(t, research.Close()) })

	queries := sqlcgen.New(pool)
	cipher := explorationTestKey(t)
	sources, err := connection.NewProvider(t.Context(), queries, cipher)
	require.NoError(t, err)

	history := exploration.History{Pool: pool}
	storage := exploration.Storage{Pool: pool}

	deps.ExplorationSessions = handlers.ExplorationSessions(
		research,
		history,
		log,
	)
	deps.Explorations = handlers.NewExplorationsHandler(storage, log)
	deps.ExplorationHistory = handlers.ExplorationHistory(history, log)
	deps.ExplorationCatalog = handlers.ExplorationCatalog(queries, sources, log)
	deps.ExecuteExploration = handlers.ExecuteExploration(
		research,
		history,
		storage,
		sources,
		cipher,
		datasets,
		service.NewDashboardManager(pool, log, datasets, nil),
		artifacts,
		maxBody,
		log,
	)
	deps.ExplorationLimits = handlers.ExplorationLimits(limits, maxBody, log)

	deps.Groups = handlers.NewGroupsHandler(auth.NewGroups(pool), maxBody, log)
	deps.Reports = handlers.NewReportsHandler(
		service.NewReportReader(pool),
		nil,
		nil,
		log,
	)
	deps.Sessions = auth.NewSessions(pool)
	deps.Users = handlers.NewUsersHandler(
		auth.NewAdmin(pool),
		deps.Sessions,
		maxBody,
		log,
	)
	deps.Auth = handlers.NewAuthHandler(
		auth.NewLogin(pool),
		deps.Sessions,
		nil,
		authTestOrigin,
		"Europe/Moscow",
		true,
		maxBody,
		log,
	)

	router := http2.New(
		&http2.Config{MaxBodyBytes: maxBody},
		&web.Config{Enabled: true, PublicOrigin: authTestOrigin},
		handlers.NewHandler(notFoundProvider{}, log),
		deps,
		log,
	).Router().Mux()

	return func(c authClient, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()

		if !strings.HasPrefix(path, "/") {
			path = "/api/v1/auth/" + path
		}

		req := httptest.NewRequestWithContext(
			t.Context(),
			method,
			path,
			strings.NewReader(body),
		)
		req.Header.Set(httplib.ContentType, "application/json")

		if c.contentType != "" {
			req.Header.Set(httplib.ContentType, c.contentType)
		}

		req.Header.Set(httplib.Origin, authTestOrigin)

		if c.cookie != nil {
			req.AddCookie(c.cookie)
			req.Header.Set(httplib.XCSRFToken, c.csrf)
		}

		if c.etag != "" &&
			(method == http.MethodPut || method == http.MethodPost || method == http.MethodDelete) {
			req.Header.Set(httplib.IfMatch, c.etag)
		}

		if c.bearer != "" {
			req.Header.Set(httplib.Authorization, "Bearer "+c.bearer)
		}

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, path)

		return rec
	}
}

// TestPostgresSessionGroupNames сверяет членство и замену сессии во всех ответах Me.
func TestPostgresSessionGroupNames(t *testing.T) {
	t.Parallel()

	const (
		loginPath       = "login"
		mePath          = "me"
		passwordPath    = "password"
		initialPassword = "initial-test-password"
		newPassword     = "new-test-password"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	id := uuid.New()
	hash, err := auth.HashPassword(initialPassword)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into accounts (id, login, source, role, password_hash, must_change_password)
		values ($1, 'initial-admin', 'local', 'admin', $2, true)
	`, id, hash)
	require.NoError(t, err)

	details := []dto.SessionGroup{}
	for _, name := range []string{"Alpha", "Zeta", "Чужая группа"} {
		groupID := uuid.New()

		_, err = pool.Exec(ctx, `
			insert into access_groups (id, name, name_norm) values ($1, $2, $3)
		`, groupID, name, strings.ToLower(name))
		require.NoError(t, err)

		if name != "Чужая группа" {
			details = append(details, dto.SessionGroup{
				ID: groupID.String(), Name: name,
			})
			_, err = pool.Exec(ctx, `
				insert into account_groups (account_id, group_id) values ($1, $2)
			`, id, groupID)
			require.NoError(t, err)
		}
	}

	call := newAuthCall(t, pool)

	var client authClient

	readMe := func(rec *httptest.ResponseRecorder) dto.MeResponse {
		t.Helper()

		var me dto.MeResponse

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))

		assert.Equal(t, details, me.GroupDetails)
		require.NotNil(t, me.CSRFToken)
		assert.NotEmpty(t, *me.CSRFToken)

		return me
	}

	names := []string{"Alpha", "Zeta"}
	rec := call(
		client,
		http.MethodPost,
		loginPath,
		`{"login":"initial-admin","password":"`+initialPassword+`"}`,
		http.StatusOK,
	)
	me := readMe(rec)
	assert.Equal(t, names, me.Groups, loginPath)
	require.Len(t, rec.Result().Cookies(), 1)

	client.cookie, client.csrf = rec.Result().Cookies()[0], *me.CSRFToken

	me = readMe(call(client, http.MethodGet, mePath, "", http.StatusOK))
	assert.Equal(t, names, me.Groups, mePath)
	assert.True(t, me.MustChangePassword)

	rec = call(
		client,
		http.MethodPost,
		passwordPath,
		`{"current_password":"`+initialPassword+`","new_password":"`+newPassword+`"}`,
		http.StatusOK,
	)
	me = readMe(rec)
	assert.Equal(t, names, me.Groups, passwordPath)
	assert.False(t, me.MustChangePassword)
	assert.NotEqual(t, *me.CSRFToken, client.csrf, "CSRF должен обновиться")
	require.Len(t, rec.Result().Cookies(), 1)

	nextCookie := rec.Result().Cookies()[0]
	assert.NotEqual(
		t,
		nextCookie.Value,
		client.cookie.Value,
		"Cookie должна обновиться",
	)
	call(client, http.MethodGet, mePath, "", http.StatusUnauthorized)

	client.cookie = nextCookie
	details = details[:0]

	_, err = pool.Exec(
		ctx,
		"delete from account_groups where account_id = $1",
		id,
	)
	require.NoError(t, err)

	me = readMe(call(client, http.MethodGet, mePath, "", http.StatusOK))
	assert.Equal(t, []string{}, me.Groups)
}

// TestPostgresGroupDescription проверяет запись описания и доступ к нему по ролям.
func TestPostgresGroupDescription(t *testing.T) {
	t.Parallel()

	const path = "/api/v1/groups"

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	call := newAuthCall(t, pool)
	id := uuid.New()
	hash, err := auth.HashPassword("test-admin-password")
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into accounts(id,login,source,role,password_hash)
		values ($1,'admin','local','admin',$2)`,
		id,
		hash,
	)
	require.NoError(t, err)

	rec := call(
		authClient{},
		http.MethodPost,
		"login",
		`{"login":"admin","password":"test-admin-password"}`,
		http.StatusOK,
	)

	var me dto.MeResponse

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))

	client := authClient{cookie: rec.Result().Cookies()[0], csrf: *me.CSRFToken}

	for _, body := range []string{
		`{"name":"Other","description":null}`,
		`{"name":"Other","description":"\u0000"}`,
	} {
		call(client, http.MethodPost, path, body, http.StatusBadRequest)
	}

	rec = call(
		client,
		http.MethodPost,
		path,
		`{"name":"Sales","description":"weekly"}`,
		http.StatusCreated,
	)

	var group dto.Group

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &group))

	card := path + "/" + group.ID

	_, err = pool.Exec(
		ctx,
		`insert into account_groups(account_id,group_id) values ($1,$2)`,
		id,
		group.ID,
	)
	require.NoError(t, err)

	rec = call(client, http.MethodGet, card, "", http.StatusOK)
	require.Contains(t, rec.Body.String(), `"description":"weekly"`)

	client.etag = rec.Header().Get(httplib.HeaderETag)
	call(
		client,
		http.MethodPut,
		card,
		`{"name":"Sales","description":null}`,
		http.StatusBadRequest,
	)

	rec = call(
		client,
		http.MethodPut,
		card,
		`{"name":"Sales","description":"daily"}`,
		http.StatusOK,
	)

	var updated dto.Group

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &updated))
	require.Equal(t, "weekly", group.Description)
	require.Equal(t, "daily", updated.Description)
	require.Equal(t, group.Revision+1, updated.Revision)
	require.Equal(t, group.CreatedAt, updated.CreatedAt)
	require.Equal(t, group.Name, updated.Name)
	require.Equal(t, group.ID, updated.ID)
	call(
		client,
		http.MethodPut,
		card,
		`{"name":"Sales","description":"stale"}`,
		http.StatusConflict,
	)

	client.etag = rec.Header().Get(httplib.HeaderETag)
	rec = call(
		client,
		http.MethodPut,
		card,
		`{"name":"Renamed"}`,
		http.StatusOK,
	)
	require.Contains(t, rec.Body.String(), `"description":"daily"`)

	var auditDetails string

	require.NoError(
		t,
		pool.QueryRow(ctx, `
			select details::text from audit_events
			where action='group.update' and object_key='Sales'
		`).Scan(&auditDetails),
	)
	require.JSONEq(t, `{"description_changed":true}`, auditDetails)

	client.etag = rec.Header().Get(httplib.HeaderETag)

	var token dto.CreatedToken

	rec = call(
		client,
		http.MethodPost,
		"tokens",
		`{"name":"test"}`,
		http.StatusCreated,
	)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &token))

	api := authClient{bearer: token.Value}
	for _, role := range []string{"editor", "viewer"} {
		_, err = pool.Exec(
			ctx,
			"update accounts set role=$1 where id=$2",
			role,
			id,
		)
		require.NoError(t, err)

		rec = call(api, http.MethodGet, "me", "", http.StatusOK)

		var body map[string]json.RawMessage

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.JSONEq(
			t,
			`[{"id":"`+group.ID+`","name":"Renamed","description":"daily"}]`,
			string(body["group_details"]),
		)
		call(api, http.MethodGet, card, "", http.StatusForbidden)

		if role == "editor" {
			rec = call(api, http.MethodGet, path, "", http.StatusOK)
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.JSONEq(
				t,
				`[{"id":"`+group.ID+`","name":"Renamed"}]`,
				string(body["items"]),
			)
		} else {
			call(api, http.MethodGet, path, "", http.StatusForbidden)
		}
	}

	_, err = pool.Exec(ctx, "update accounts set role='admin' where id=$1", id)
	require.NoError(t, err)

	rec = call(
		client,
		http.MethodPut,
		card,
		`{"name":"Renamed","description":""}`,
		http.StatusOK,
	)
	require.Contains(t, rec.Body.String(), `"description":""`)

	t.Run("G13ObjectOwnerCannotPromoteSelf", func(t *testing.T) {
		t.Parallel()

		call := newAuthCall(t, pool)
		_, err := pool.Exec(t.Context(), `
			with owned as (
				insert into reports (id, name, dsl, owner_id, group_mask)
				values ($1, 'sales', '{}', $2, 7) returning id
			)
			insert into report_access_groups (report_id, group_id) select id, $3 from owned
		`, uuid.New(), id, group.ID)
		require.NoError(t, err)

		_, err = pool.Exec(t.Context(), `
			update accounts set role='editor', permissions='{manage_delivery,publish_reports}' where id=$1
		`, id)
		require.NoError(t, err)

		for _, c := range []authClient{client, api} {
			call(c, http.MethodGet, "me", "", http.StatusOK)

			for _, endpoint := range []string{
				card, "/api/v1/users", "/api/v1/ldap-mappings", "/api/v1/audit", "/api/v1/system/status",
			} {
				call(c, http.MethodGet, endpoint, "", http.StatusForbidden)
			}

			c.etag = httplib.ETag("user", id.String(), 1)
			call(
				c,
				http.MethodPut,
				"/api/v1/users/"+id.String(),
				`{"role":"admin","display_name":"","email":"","disabled":false,"permissions":[],"groups":[]}`,
				http.StatusForbidden,
			)
		}

		_, err = pool.Exec(
			t.Context(),
			"update accounts set disabled=true where id=$1",
			id,
		)
		require.NoError(t, err)
		call(client, http.MethodGet, "me", "", http.StatusUnauthorized)
		call(api, http.MethodGet, "me", "", http.StatusUnauthorized)
	})
}

// TestPostgresG13PersonalTokens отделяет личный отзыв от управления чужими токенами.
func TestPostgresG13PersonalTokens(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, testMigrations)
	call := newAuthCall(t, pool)
	sessions := auth.NewSessions(pool)
	issue := func(role string) (string, auth.CreatedToken) {
		t.Helper()

		id := uuid.New()
		ctx := audit.WithActor(
			t.Context(),
			audit.Actor{ID: id, Login: role, Method: audit.MethodSession},
		)
		_, err := pool.Exec(
			ctx,
			"insert into accounts(id,login,source,role) values ($1,$2,'local',$2)",
			id,
			role,
		)
		require.NoError(t, err)

		token, err := sessions.CreateToken(ctx, id, "test", 1)
		require.NoError(t, err)

		return id.String(), token
	}
	owner, own := issue(auth.RoleAdmin)
	id, other := issue(auth.RoleViewer)
	admin := authClient{bearer: own.Token}
	user := authClient{bearer: other.Token}
	path := "/api/v1/users/" + id + "/tokens"
	key := "/" + other.ID.String()

	personal := call(
		admin,
		http.MethodGet,
		"tokens",
		"",
		http.StatusOK,
	).Body.String()
	require.Contains(t, personal, own.ID.String())
	require.NotContains(t, personal, other.ID.String())
	require.NotContains(t, personal, own.Token)
	call(admin, http.MethodDelete, "tokens"+key, "", http.StatusNotFound)
	call(user, http.MethodGet, "me", "", http.StatusOK)

	managed := call(
		admin,
		http.MethodGet,
		path,
		"",
		http.StatusOK,
	).Body.String()
	require.Contains(t, managed, other.ID.String())
	require.NotContains(t, managed, own.ID.String())
	require.NotContains(t, managed, other.Token)
	call(admin, http.MethodDelete, path+key, "", http.StatusNoContent)
	call(user, http.MethodGet, "me", "", http.StatusUnauthorized)

	_, err := pool.Exec(
		t.Context(),
		"update accounts set role='viewer' where id=$1",
		owner,
	)
	require.NoError(t, err)
	call(admin, http.MethodGet, path, "", http.StatusForbidden)
	call(admin, http.MethodGet, "me", "", http.StatusOK)

	_, err = pool.Exec(
		t.Context(),
		"update api_tokens set expires_at=now() where id=$1",
		own.ID,
	)
	require.NoError(t, err)
	call(admin, http.MethodGet, "me", "", http.StatusUnauthorized)
}

// TestPostgresGroupRoster проверяет единое сохранение группы и локальных участников.
func TestPostgresGroupRoster(t *testing.T) {
	t.Parallel()

	const path = "/api/v1/groups"

	pool := testpostgres.NewPool(t, testMigrations)
	call := newAuthCall(t, pool)
	admin, first, second, third, ldap := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{ID: admin, Login: "admin", Method: audit.MethodSession},
	)
	_, err := pool.Exec(ctx, `insert into accounts(id,login,source,role) values
		($1,'admin','local','admin'),($2,'first','local','editor'),
		($3,'second','local','viewer'),($4,'third','local','viewer'),($5,'ldap','ldap','viewer')`,
		admin, first, second, third, ldap)
	require.NoError(t, err)

	token, err := auth.NewSessions(pool).CreateToken(ctx, admin, "test", 1)
	require.NoError(t, err)

	client := authClient{bearer: token.Token}
	etag := func(url string) string {
		t.Helper()

		rec := call(client, http.MethodGet, url, "", http.StatusOK)

		return rec.Header().Get(httplib.HeaderETag)
	}
	post := func(body string, status int) *httptest.ResponseRecorder {
		t.Helper()

		return call(client, http.MethodPost, path, body, status)
	}
	change := func(id uuid.UUID, rev int, member bool) string {
		return fmt.Sprintf(
			`{"user_id":%q,"revision":%d,"member":%t}`,
			id,
			rev,
			member,
		)
	}
	body := func(changes ...string) string {
		return `{"name":"Logistics","member_changes":[` + strings.Join(
			changes,
			",",
		) + `]}`
	}

	const users = "/api/v1/users/"

	other := uuid.NewString()

	_, err = pool.Exec(
		ctx,
		`insert into access_groups(id,name,name_norm) values ($1,'Other','other')`,
		other,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into account_groups(account_id,group_id) values ($1,$2)`,
		first,
		other,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`update accounts set display_name='First', email='a@example.org', disabled=true, permissions='{manage_delivery}' where id=$1`,
		first,
	)
	require.NoError(t, err)

	user := func(id uuid.UUID) dto.User {
		t.Helper()

		var result dto.User

		rec := call(
			client,
			http.MethodGet,
			users+id.String(),
			"",
			http.StatusOK,
		)
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))

		return result
	}
	before := user(first)
	old := client

	old.etag = etag(users + first.String())

	add := change(first, 1, true)

	for _, invalid := range []string{
		add, change(second, 1, false), change(ldap, 1, true),
		`{"user_id":"` + second.String() + `","revision":1}`,
		`{"user_id":"` + second.String() + `","member":true}`,
		`{"revision":1,"member":true}`,
	} {
		post(body(add, invalid), http.StatusUnprocessableEntity)
	}

	post(`{"name":"Logistics","member_changes":null}`, http.StatusBadRequest)

	for _, stale := range []string{change(uuid.New(), 1, true), change(second, 2, true)} {
		rec := post(body(add, stale), http.StatusConflict)
		require.Equal(t, "version_conflict", errCode(t, rec))
	}

	require.Equal(t, before, user(first))

	create := body(add, change(second, 1, true))
	rec := post(create, http.StatusCreated)

	var group dto.Group

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &group))

	card := path + "/" + group.ID
	put := func(body string, status int) *httptest.ResponseRecorder {
		t.Helper()

		return call(client, http.MethodPut, card, body, status)
	}

	client.etag = etag(card)

	groupRef := dto.GroupRef{ID: group.ID, Name: group.Name}
	require.Contains(t, user(first).Groups, groupRef)
	require.Contains(t, user(second).Groups, groupRef)
	require.EqualValues(t, 2, user(first).Revision)

	replace := func(groups string) string {
		return `{"display_name":"","email":"","disabled":false,"role":"viewer","permissions":[],"groups":[` + groups + `]}`
	}

	call(
		old,
		http.MethodPut,
		users+first.String(),
		replace(""),
		http.StatusConflict,
	)

	// Правка третьей учётки в другой форме не должна пропасть при сохранении группы.
	edit := client

	edit.etag = etag(users + third.String())
	call(
		edit,
		http.MethodPut,
		users+third.String(),
		replace(`"`+other+`"`),
		http.StatusOK,
	)

	remove := change(first, 2, false)

	rec = put(body(remove, change(third, 1, true)), http.StatusConflict)
	require.Equal(t, "version_conflict", errCode(t, rec))
	require.Contains(t, user(first).Groups, groupRef)
	require.EqualValues(t, 2, user(first).Revision)
	require.Equal(
		t,
		client.etag,
		etag(card),
	)

	update := body(remove, change(third, 2, true))

	rec = put(update, http.StatusOK)
	require.NotEqual(t, client.etag, rec.Header().Get(httplib.HeaderETag))
	put(body(change(second, 2, false)), http.StatusConflict)

	before.Revision += 2
	require.Equal(t, before, user(first))
	require.EqualValues(t, 2, user(second).Revision)
	require.ElementsMatch(
		t,
		[]dto.GroupRef{groupRef, {ID: other, Name: "Other"}},
		user(third).Groups,
	)
	require.EqualValues(t, 3, user(third).Revision)
	require.EqualValues(t, 1, user(ldap).Revision)

	var details string

	require.NoError(
		t,
		pool.QueryRow(ctx, `select details::text from audit_events where action='group.update' and object_key='Logistics'`).
			Scan(&details),
	)
	require.JSONEq(
		t,
		`{"members_added":["`+third.String()+`"],"members_removed":["`+first.String()+`"]}`,
		details,
	)

	client.etag = rec.Header().Get(httplib.HeaderETag)

	put(body(change(second, 2, true)), http.StatusOK)
	require.EqualValues(t, 2, user(second).Revision)
	require.Equal(t, []dto.GroupRef{groupRef}, user(second).Groups)

	// Роль отозвана после авторизации запроса, до входа в транзакцию.
	_, err = pool.Exec(
		ctx,
		`update accounts set role='viewer' where id=$1`,
		admin,
	)
	require.NoError(t, err)

	staleCtx := auth.WithPrincipal(
		ctx,
		auth.Principal{AccountID: admin, Role: auth.RoleAdmin},
	)

	_, err = auth.NewGroups(pool).
		Create(staleCtx, "Denied", "", auth.GroupMemberChange{
			UserID: second, Revision: 2, Member: new(true),
		})
	require.ErrorIs(t, err, auth.ErrPermissionDenied)
	post(body(change(second, 2, true)), http.StatusForbidden)

	var count int

	require.NoError(
		t,
		pool.QueryRow(ctx, `select count(*) from access_groups where name='Denied'`).
			Scan(&count),
	)
	require.Zero(t, count)
}

// TestA03GroupRemoval проверяет №163 через HTTP и фактические права после каскада.
func TestA03GroupRemoval(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, testMigrations)
	call := newAuthCall(t, pool)
	admin, first, second, group, other, report := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{ID: admin, Login: "admin", Method: audit.MethodSession},
	)
	exec := func(sql string, args ...any) {
		t.Helper()

		_, err := pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	exec(
		`insert into accounts(id,login,role,source) values ($1,'admin','admin','local'),($2,'first','viewer','local'),($3,'second','viewer','local')`,
		admin,
		first,
		second,
	)
	exec(
		`insert into access_groups(id,name,name_norm) values ($1,'Sales','sales'),($2,'Other','other')`,
		group,
		other,
	)
	exec(
		`insert into account_groups values ($1,$3),($2,$3),($2,$4)`,
		first,
		second,
		group,
		other,
	)
	exec(
		`insert into reports(id,name,dsl,active,group_mask) values ($1,'ReviewDraft','{}',true,1)`,
		report,
	)
	exec(
		`insert into report_access_groups values ($1,$2),($1,$3)`,
		report,
		group,
		other,
	)
	exec(
		`insert into ldap_mappings(id,ad_group_guid,ad_group_dn,kind,access_group_id)
 values ($1,$2,'CN=Sales','access_group',$3)`,
		uuid.New(),
		uuid.New(),
		group,
	)

	token, err := auth.NewSessions(pool).CreateToken(ctx, admin, "test", 1)
	require.NoError(t, err)

	client := authClient{bearer: token.Token}
	path := "/api/v1/groups/" + group.String()
	read := func() string {
		t.Helper()

		rec := call(
			client,
			http.MethodGet,
			path+"/removal-impact",
			"",
			http.StatusOK,
		)

		client.etag = rec.Header().Get(httplib.HeaderETag)
		require.NotEmpty(t, client.etag)

		return rec.Body.String()
	}
	body := read()

	for _, part := range []string{`"member_count":2`, `"kind":"ldap"`, `"name":"ReviewDraft"`, `"lost":["first"]`, `"retained":["second"]`} {
		require.Contains(t, body, part)
	}

	exec("update reports set everyone_mask=1")

	conflict := func(kind string) {
		t.Helper()

		rec := call(client, http.MethodDelete, path, "", http.StatusConflict)
		require.Contains(t, rec.Body.String(), kind)
	}
	conflict("version_conflict")
	require.Contains(t, read(), `"retained":["first","second"]`)
	exec("update reports set everyone_mask=0")
	exec("insert into report_alert_groups values ($1,$2)", report, group)
	require.Contains(t, read(), `"kind":"report_alert"`)
	exec(
		`with template as (insert into email_templates(dest,subject) values (array['ops@example.test'],'Test') returning id),
 dest as (insert into recipients(public_id,name,type,email_id) select $1,'ops','email',id from template returning id)
 insert into alert_rules(id,name,enabled,scope_kind,scope_ids,events,recipient_id)
 select $2,'Disabled',false,'groups',array[$3::uuid],array['failed'],id from dest`,
		uuid.New(),
		uuid.New(),
		group,
	)
	conflict("version_conflict")

	body = read()
	require.Contains(t, body, `"blocked":true`)
	require.Contains(t, body, `"kind":"alert_scope"`)
	conflict("resource_in_use")

	var unchanged bool

	require.NoError(
		t,
		pool.QueryRow(ctx, `select scope_kind='groups' and scope_ids=array[$1::uuid] from alert_rules`, group).
			Scan(&unchanged),
	)
	require.True(t, unchanged)
	exec("delete from alert_rules")
	require.Contains(t, read(), `"blocked":false`)
	call(client, http.MethodDelete, path, "", http.StatusNoContent)
	call(
		client,
		http.MethodGet,
		path+"/removal-impact",
		"",
		http.StatusNotFound,
	)

	var ok bool

	require.NoError(
		t,
		pool.QueryRow(ctx, `select report_permissions($1,$2)=0 and report_permissions($1,$3)=1
 and (select revision=2 from reports where id=$1)
 and (select revision=2 from accounts where id=$2)
 and not exists(select from ldap_mappings)
 and not exists(select from report_alert_groups)
 and (select count(*)=1 from audit_events where action='group.delete')`, report, first, second).
			Scan(&ok),
	)
	require.True(t, ok)
}
