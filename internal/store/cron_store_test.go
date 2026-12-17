package store

import (
	"context"
	"reflect"
	"testing"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/pashagolub/pgxmock/v4"
)

// TestCronStore_LoadActive_MapsCronNameAndEventType проверяет, что
// LoadActive выполняет запрос активных расписаний (is_active = true) и
// корректно маппит строку результата (cron, name, event_type) в
// models.SheduleUnit.
func TestCronStore_LoadActive_MapsCronNameAndEventType(t *testing.T) {
	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	defer pool.Close()

	pool.ExpectQuery("select cron, name, event_type from crons where is_active = true").
		WillReturnRows(pgxmock.NewRows([]string{"cron", "name", "event_type"}).
			AddRow("0 9 * * 1", "weekly", int32(models.EventTypeGenReport)))

	store := &CronStore{q: sqlcgen.New(pool)}

	got, err := store.LoadActive(context.Background())
	if err != nil {
		t.Fatalf("LoadActive() error = %v", err)
	}

	want := []models.SheduleUnit{
		{
			Crontab:   "0 9 * * 1",
			Name:      "weekly",
			EventType: int(models.EventTypeGenReport),
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("LoadActive() = %#v, want %#v", got, want)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}
