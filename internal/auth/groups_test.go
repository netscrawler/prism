package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Шаблоны SQL групп не пересекаются: порядок вызовов внутри транзакции
// проверяется упорядоченными ожиданиями pgxmock.
const (
	// insGrpSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	insGrpSQL = "insert into access_groups"
	// grpByNameSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	grpByNameSQL = "where name_norm"
	// getGrpSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	getGrpSQL = "from access_groups where id"
	// updGrpSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	updGrpSQL = "update access_groups"
	// delGrpSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	delGrpSQL = "delete from access_groups"
	// listGrpSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	listGrpSQL = "order by name_norm"
	// grpAccsSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	grpAccsSQL = "select account_id from account_groups"
	// bumpAccsSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	bumpAccsSQL    = "update accounts set revision"
	bumpReportsSQL = "update reports as r set revision"
)

// Идентификаторы ниже задают группы и учётные записи для проверок связей.
var (
	// grpID — фиксированный идентификатор тестовой записи.
	grpID = uuid.MustParse("00000000-0000-0000-0000-00000000f101")
	// grpID2 — фиксированный идентификатор тестовой записи.
	grpID2 = uuid.MustParse("00000000-0000-0000-0000-00000000f102")
	// grpAcc1 — фиксированный идентификатор тестовой записи.
	grpAcc1 = uuid.MustParse("00000000-0000-0000-0000-00000000b101")
	// grpAcc2 — фиксированный идентификатор тестовой записи.
	grpAcc2 = uuid.MustParse("00000000-0000-0000-0000-00000000b102")
)

// newGroups создаёт сервис групп с заглушкой PostgreSQL.
func newGroups(t *testing.T) (*Groups, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	return NewGroups(pool), pool
}

// grpCols — колонки CreateAccessGroup, GetAccessGroupByID и
// UpdateAccessGroup (порядок как в Scan).
var grpCols = []string{
	"id",
	"name",
	"name_norm",
	"created_at",
	"revision",
	"description",
}

// grpRow — строка чтения группы: name_norm согласован с именем.
func grpRow(id uuid.UUID, name string, rev int64) *pgxmock.Rows {
	return pgxmock.NewRows(grpCols).
		AddRow(pgID(id), name, strings.ToLower(name), ts(0), rev, "")
}

// bumpArgs запоминает аргументы BumpAccountsRevision.
type bumpArgs struct {
	// ids — идентификаторы учётных записей, переданные в запрос.
	ids []pgtype.UUID
}

// Match запоминает идентификаторы учётных записей, затронутых обновлением группы.
func (c *bumpArgs) Match(v any) bool {
	ids, ok := v.([]pgtype.UUID)
	if !ok {
		return false
	}

	c.ids = append(c.ids, ids...)

	return true
}

// expectGrpAudit — INSERT audit_events без проверки актора и request id;
// object_type у групп всегда "group", результат — success.
func expectGrpAudit(
	pool pgxmock.PgxPoolIface,
	action, objectKey string,
	d details,
) {
	pool.ExpectExec(auditSQL).WithArgs(
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
		pgxmock.AnyArg(), action, "group", objectKey, "success", d,
		pgxmock.AnyArg(),
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
}

// groupAdminCtx задаёт инициатора для повторной проверки полномочий.
func groupAdminCtx() context.Context {
	return WithPrincipal(adminCtx(), Principal{AccountID: pwAdmin})
}

// expectGroupWrite проверяет повторное чтение прав до изменения группы.
func expectGroupWrite(pool pgxmock.PgxPoolIface) {
	pool.ExpectBegin()
	pool.ExpectQuery("LockAccountForMutation").
		WithArgs(pgID(pwAdmin)).
		WillReturnRows(
			pgxmock.NewRows([]string{"role", "source", "permissions", "disabled", "must_change_password", "ad_denied", "ad_checked_at"}).
				AddRow("admin", "local", []string{}, false, false, false, pgtype.Timestamptz{}),
		)
}

// TestGroupsCreate_NormalizesName проверяет нормализацию имени создаваемой группы.
func TestGroupsCreate_NormalizesName(t *testing.T) {
	g, pool := newGroups(t)

	expectGroupWrite(pool)
	pool.ExpectQuery(insGrpSQL).WithArgs(
		pgxmock.AnyArg(), "Sales", "sales", "",
	).WillReturnRows(grpRow(grpID, "Sales", 0))
	// Диф с одним "new" — старого значения нет, как у account.create.
	expectGrpAudit(pool, "group.create", "Sales",
		details{"name": map[string]any{"new": "Sales"}})
	pool.ExpectCommit()

	out, err := g.Create(groupAdminCtx(), "  Sales  ", "")
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if out.ID != grpID || out.Name != "Sales" || out.Revision != 0 {
		t.Fatalf("out = %+v", out)
	}

	if !out.CreatedAt.Equal(testNow) {
		t.Fatalf("created_at = %v, want %v", out.CreatedAt, testNow)
	}
}

// TestGroupsCreate_NameTaken проверяет отказ при занятом имени группы.
func TestGroupsCreate_NameTaken(t *testing.T) {
	g, pool := newGroups(t)

	// Есть "Sales", создаётся "sales": нарушение уникальности name_norm.
	expectGroupWrite(pool)
	pool.ExpectQuery(insGrpSQL).WithArgs(
		pgxmock.AnyArg(), "sales", "sales", "",
	).WillReturnError(&pgconn.PgError{Code: "23505"})
	pool.ExpectRollback()

	if _, err := g.Create(groupAdminCtx(), "sales", ""); !errors.Is(
		err, ErrGroupNameTaken,
	) {
		t.Fatalf("err = %v", err)
	}
}

// TestGroupsCreate_InvalidName проверяет отказ при недопустимом имени группы.
func TestGroupsCreate_InvalidName(t *testing.T) {
	g, _ := newGroups(t) // до БД дело не доходит

	for _, name := range []string{"", "   ", strings.Repeat("а", 129)} {
		_, err := g.Create(groupAdminCtx(), name, "")

		var verr *ValidationError

		if !errors.As(err, &verr) || verr.Field != "name" {
			t.Fatalf("name %q: err = %v, want 422 by field name", name, err)
		}
	}
}

// TestGroupsList проверяет список групп для администратора.
func TestGroupsList(t *testing.T) {
	g, pool := newGroups(t)

	pool.ExpectQuery(listGrpSQL).WillReturnRows(
		grpRow(grpID, "Sales", 3).
			AddRow(pgID(grpID2), "Support", "support", ts(0), int64(0), ""),
	)

	items, err := g.List(adminCtx())
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if len(items) != 2 ||
		items[0].Name != "Sales" || items[0].Revision != 3 ||
		items[1].Name != "Support" || !items[0].CreatedAt.Equal(testNow) {
		t.Fatalf("items = %+v", items)
	}
}

// TestGroupsGet_NotFound проверяет ответ при чтении отсутствующей группы.
func TestGroupsGet_NotFound(t *testing.T) {
	g, pool := newGroups(t)

	pool.ExpectQuery(getGrpSQL).WithArgs(pgID(grpID)).
		WillReturnError(pgx.ErrNoRows)

	if _, err := g.Get(adminCtx(), grpID); !errors.Is(
		err, models.ErrNotFound,
	) {
		t.Fatalf("err = %v, want models.ErrNotFound", err)
	}
}

// TestGroupsRename проверяет переименование группы и обновление связей.
func TestGroupsRename(t *testing.T) {
	t.Run("success bumps revision", func(t *testing.T) {
		g, pool := newGroups(t)

		expectGroupWrite(pool)
		pool.ExpectQuery(grpByNameSQL).WithArgs("support").
			WillReturnError(pgx.ErrNoRows)
		pool.ExpectQuery(getGrpSQL).WithArgs(pgID(grpID)).
			WillReturnRows(grpRow(grpID, "Sales", 4))
		pool.ExpectQuery(updGrpSQL).WithArgs(
			pgID(grpID), "Support", "support", int64(4), "",
		).WillReturnRows(grpRow(grpID, "Support", 5))
		expectGrpAudit(pool, "group.update", "Support",
			details{"name": map[string]any{"new": "Support", "old": "Sales"}})
		pool.ExpectCommit()

		out, err := g.Update(groupAdminCtx(), grpID, 4, " Support ", nil)
		if err != nil {
			t.Fatal(err)
		}

		if err := pool.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}

		if out.Revision != 5 || out.Name != "Support" {
			t.Fatalf("out = %+v", out)
		}
	})

	t.Run("own name is a no-op rename", func(t *testing.T) {
		g, pool := newGroups(t)

		// Pre-check находит собственный ID — это не дубль; имя в том же
		// регистре, диф пуст, ревизия всё равно растёт.
		expectGroupWrite(pool)
		pool.ExpectQuery(grpByNameSQL).WithArgs("sales").
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pgID(grpID)))
		pool.ExpectQuery(getGrpSQL).WithArgs(pgID(grpID)).
			WillReturnRows(grpRow(grpID, "Sales", 4))
		pool.ExpectQuery(updGrpSQL).WithArgs(
			pgID(grpID), "Sales", "sales", int64(4), "",
		).WillReturnRows(grpRow(grpID, "Sales", 5))
		expectGrpAudit(pool, "group.update", "Sales",
			details{})
		pool.ExpectCommit()

		out, err := g.Update(groupAdminCtx(), grpID, 4, " Sales ", nil)
		if err != nil {
			t.Fatal(err)
		}

		if err := pool.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}

		if out.Revision != 5 {
			t.Fatalf("revision = %d, want 5", out.Revision)
		}
	})

	t.Run("foreign name is taken", func(t *testing.T) {
		g, pool := newGroups(t)

		expectGroupWrite(pool)
		pool.ExpectQuery(grpByNameSQL).WithArgs("sales").
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pgID(grpID2)))
		pool.ExpectRollback()

		if _, err := g.Update(
			groupAdminCtx(),
			grpID,
			4,
			"sales",
			nil,
		); !errors.Is(
			err,
			ErrGroupNameTaken,
		) {
			t.Fatalf("err = %v, want ErrGroupNameTaken", err)
		}
	})

	t.Run("stale revision conflicts", func(t *testing.T) {
		g, pool := newGroups(t)

		expectGroupWrite(pool)
		pool.ExpectQuery(grpByNameSQL).WithArgs("support").
			WillReturnError(pgx.ErrNoRows)
		pool.ExpectQuery(getGrpSQL).WithArgs(pgID(grpID)).
			WillReturnRows(grpRow(grpID, "Sales", 5))
		pool.ExpectRollback()

		_, err := g.Update(groupAdminCtx(), grpID, 4, "support", nil)

		var vc *models.VersionConflictError

		if !errors.As(err, &vc) || vc.Current != 5 {
			t.Fatalf("err = %v, want VersionConflictError{5}", err)
		}
	})

	t.Run("lost race conflicts", func(t *testing.T) {
		g, pool := newGroups(t)

		// Обновление не нашло строку: ревизию успел сменить другой запрос.
		expectGroupWrite(pool)
		pool.ExpectQuery(grpByNameSQL).WithArgs("support").
			WillReturnError(pgx.ErrNoRows)
		pool.ExpectQuery(getGrpSQL).WithArgs(pgID(grpID)).
			WillReturnRows(grpRow(grpID, "Sales", 4))
		pool.ExpectQuery(updGrpSQL).WithArgs(
			pgID(grpID), "support", "support", int64(4), "",
		).WillReturnError(pgx.ErrNoRows)
		pool.ExpectRollback()

		_, err := g.Update(groupAdminCtx(), grpID, 4, "support", nil)

		var vc *models.VersionConflictError

		if !errors.As(err, &vc) || vc.Current != 4 {
			t.Fatalf("err = %v, want VersionConflictError{4}", err)
		}
	})

	t.Run("unique violation on race is taken", func(t *testing.T) {
		g, pool := newGroups(t)

		// Гонка с параллельным созданием такого же имени.
		expectGroupWrite(pool)
		pool.ExpectQuery(grpByNameSQL).WithArgs("sales").
			WillReturnError(pgx.ErrNoRows)
		pool.ExpectQuery(getGrpSQL).WithArgs(pgID(grpID)).
			WillReturnRows(grpRow(grpID, "Other", 4))
		pool.ExpectQuery(updGrpSQL).WithArgs(
			pgID(grpID), "sales", "sales", int64(4), "",
		).WillReturnError(&pgconn.PgError{Code: "23505"})
		pool.ExpectRollback()

		if _, err := g.Update(
			groupAdminCtx(),
			grpID,
			4,
			"sales",
			nil,
		); !errors.Is(
			err,
			ErrGroupNameTaken,
		) {
			t.Fatalf("err = %v, want ErrGroupNameTaken", err)
		}
	})

	t.Run("update error rolls back without reread", func(t *testing.T) {
		g, pool := newGroups(t)
		updateErr := errors.New("update failed")

		expectGroupWrite(pool)
		pool.ExpectQuery(grpByNameSQL).WithArgs("support").
			WillReturnError(pgx.ErrNoRows)
		pool.ExpectQuery(getGrpSQL).WithArgs(pgID(grpID)).
			WillReturnRows(grpRow(grpID, "Sales", 4))
		pool.ExpectQuery(updGrpSQL).WithArgs(
			pgID(grpID), "support", "support", int64(4), "",
		).WillReturnError(updateErr)
		pool.ExpectRollback()

		_, err := g.Update(groupAdminCtx(), grpID, 4, "support", nil)
		if !errors.Is(err, updateErr) {
			t.Fatalf("err = %v, want %v", err, updateErr)
		}

		if err := pool.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("invalid name is 422 before tx", func(t *testing.T) {
		g, _ := newGroups(t) // до БД дело не доходит

		_, err := g.Update(groupAdminCtx(), grpID, 4, " ", nil)

		var verr *ValidationError

		if !errors.As(err, &verr) || verr.Field != "name" {
			t.Fatalf("err = %v, want 422 by field name", err)
		}
	})
}

// TestRemovalImpact проверяет, что внутренние ключи влияют на версию, но не попадают в ответ.
func TestRemovalImpact(t *testing.T) {
	g, pool := newGroups(t)
	read := func(key string) GroupRemovalImpact {
		t.Helper()

		raw := fmt.Sprintf(
			`{"name":"Sales","assignments":[{"kind":"alert_scope","id":%q}]}`,
			key,
		)
		pool.ExpectQuery("GetGroupRemovalImpact").
			WithArgs(pgID(pwAdmin), pgID(grpID)).
			WillReturnRows(pgxmock.NewRows([]string{"snapshot"}).AddRow([]byte(raw)))

		impact, err := g.RemovalImpact(groupAdminCtx(), grpID)
		if err != nil {
			t.Fatal(err)
		}

		data, err := json.Marshal(impact)
		if err != nil || !impact.Blocked ||
			strings.Contains(string(data), key) {
			t.Fatalf("impact=%s, err=%v", data, err)
		}

		return impact
	}

	if read("hidden-one").Revision == read("hidden-two").Revision {
		t.Fatal("replacement did not change revision")
	}
}

// TestGroupsDelete проверяет обновление ревизий перед каскадным удалением связей.
func TestGroupsDelete(t *testing.T) {
	t.Run("bumps revisions and audits count", func(t *testing.T) {
		g, pool := newGroups(t)

		var bumped bumpArgs

		pool.ExpectBegin()
		expectBumpLDAPMappingsRevision(pool)
		pool.ExpectQuery(getGrpSQL).WithArgs(pgID(grpID)).
			WillReturnRows(grpRow(grpID, "Sales", 3))
		pool.ExpectQuery(grpAccsSQL).WithArgs(pgID(grpID)).
			WillReturnRows(pgxmock.NewRows([]string{"account_id"}).
				AddRow(pgID(grpAcc1)).
				AddRow(pgID(grpAcc2)))
		pool.ExpectQuery("LockGroupAccounts").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"id", "source", "revision"}))
		pool.ExpectQuery("LockAccountForMutation").WithArgs(pgID(pwAdmin)).
			WillReturnRows(pgxmock.NewRows([]string{"role", "source", "permissions", "disabled", "must_change_password", "ad_denied", "ad_checked_at"}).
				AddRow("admin", "local", []string{}, false, false, false, pgtype.Timestamptz{}),
			)
		pool.ExpectExec(bumpAccsSQL).WithArgs(&bumped).
			WillReturnResult(pgxmock.NewResult("UPDATE", 2))
		pool.ExpectExec("LockAccessGroupForDelete").WithArgs(pgID(grpID)).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		pool.ExpectExec(bumpReportsSQL).WithArgs(pgID(grpID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		pool.ExpectExec("BumpDeliveryAccessForGroup").
			WithArgs(pgID(grpID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		pool.ExpectExec("BumpSourceAccessForGroup").
			WithArgs(pgID(grpID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		pool.ExpectExec("BumpScriptAccessForGroup").
			WithArgs(pgID(grpID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		pool.ExpectExec("LockExplorationsForGroup").WithArgs(pgID(grpID)).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		pool.ExpectExec("LockLibraryPanelsForGroup").WithArgs(pgID(grpID)).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		pool.ExpectExec("LockDatasetsForGroup").WithArgs(pgID(grpID)).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		pool.ExpectExec("LockDashboardsForGroup").WithArgs(pgID(grpID)).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))

		raw := []byte(
			fmt.Sprintf(
				`{"name":"Sales","members":[%q,%q],"assignments":[]}`,
				grpAcc1,
				grpAcc2,
			),
		)
		pool.ExpectQuery("GetGroupRemovalImpact").
			WithArgs(pgID(pwAdmin), pgID(grpID)).
			WillReturnRows(pgxmock.NewRows([]string{"snapshot"}).AddRow(raw))
		pool.ExpectExec(delGrpSQL).WithArgs(pgID(grpID)).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectGrpAudit(pool, "group.delete", "Sales",
			details{"accounts": 2})
		pool.ExpectCommit()

		if err := g.Delete(
			groupAdminCtx(),
			grpID,
			impactRevision(raw),
		); err != nil {
			t.Fatal(err)
		}

		if err := pool.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}

		// Порядок и состав: сначала затронутые учётки, затем удаление.
		if len(bumped.ids) != 2 ||
			uuid.UUID(bumped.ids[0].Bytes) != grpAcc1 ||
			uuid.UUID(bumped.ids[1].Bytes) != grpAcc2 {
			t.Fatalf("bumped = %v", bumped.ids)
		}
	})

	t.Run("missing group is not found", func(t *testing.T) {
		g, pool := newGroups(t)

		// Повторное удаление: группы уже нет.
		pool.ExpectBegin()
		expectBumpLDAPMappingsRevision(pool)
		pool.ExpectQuery(getGrpSQL).WithArgs(pgID(grpID)).
			WillReturnError(pgx.ErrNoRows)
		pool.ExpectRollback()

		if err := g.Delete(groupAdminCtx(), grpID, 1); !errors.Is(
			err, models.ErrNotFound,
		) {
			t.Fatalf("err = %v, want models.ErrNotFound", err)
		}
	})
}
