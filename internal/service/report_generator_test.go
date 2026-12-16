package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"support_bot/internal/models"
	"support_bot/internal/runqueue"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeReportGenerator возвращает подготовленный результат генерации.
type fakeReportGenerator struct {
	// data задаёт данные, возвращаемые тестовым генератором.
	data models.Data
	// err задаёт ошибку, возвращаемую тестовой реализацией.
	err error
}

// Generate возвращает заданные данные и ошибку генерации.
func (f fakeReportGenerator) Generate(
	_ context.Context,
	_ models.Report,
	_ runqueue.PublicAdmission,
) (models.Data, error) {
	return f.data, f.err
}

// TestGenerateReport_NotFoundFromDB проверяет, что GenerateReport
// возвращает models.ErrNotFound, если хеш токена отсутствует в БД.
func TestGenerateReport_NotFoundFromDB(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	r := NewReport(pool, nil, (fakeReportGenerator{}).Generate)

	_, err := r.GenerateReport(
		t.Context(),
		sha256.Sum256([]byte("missing")),
		nil,
	)
	if !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("GenerateReport() error = %v, want models.ErrNotFound", err)
	}
}

// TestGenerateReport_NotFoundFromGenerator проверяет, что GenerateReport
// пробрасывает models.ErrNotFound, если сам генератор вернул эту ошибку
// (отчет найден в БД, но генерация сообщает об отсутствии данных).
func TestGenerateReport_NotFoundFromGenerator(t *testing.T) {
	r, hash := newPublicReportFixture(
		t,
		fakeReportGenerator{err: models.ErrNotFound},
	)

	_, err := r.GenerateReport(t.Context(), hash, nil)
	if !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("GenerateReport() error = %v, want models.ErrNotFound", err)
	}
}

// TestGenerateReport_ReturnsGeneratedData проверяет, что при успешном поиске
// отчета и успешной генерации GenerateReport возвращает данные без ошибки.
func TestGenerateReport_ReturnsGeneratedData(t *testing.T) {
	want := models.Data{FileName: "out.csv"}
	r, hash := newPublicReportFixture(t, fakeReportGenerator{data: want})

	got, err := r.GenerateReport(t.Context(), hash, nil)
	if err != nil {
		t.Fatalf("GenerateReport() error = %v", err)
	}

	if got.FileName != want.FileName {
		t.Fatalf("GenerateReport() = %+v, want %+v", got, want)
	}
}

func TestPostgresPublicLinkRejectsParallelGeneration(t *testing.T) {
	r, hash := newPublicReportFixture(t, fakeReportGenerator{})
	started, finished := make(chan struct{}), make(chan error, 1)
	ctx, cancel := context.WithCancel(t.Context())

	defer cancel()

	r.gen = func(ctx context.Context, _ models.Report, _ runqueue.PublicAdmission) (models.Data, error) {
		close(started)
		<-ctx.Done()

		return models.Data{}, ctx.Err()
	}

	go func() {
		_, err := r.GenerateReport(ctx, hash, nil)
		finished <- err
	}()

	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("generation did not start: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("generation did not start")
	}

	_, err := r.GenerateReport(t.Context(), hash, nil)

	var limit *PublicLinkRateLimitError

	require.ErrorAs(t, err, &limit)
	require.Positive(t, limit.RetryAfter)

	cancel()
	require.ErrorIs(t, <-finished, context.Canceled)
}

func newPublicReportFixture(
	t *testing.T,
	gen fakeReportGenerator,
) (*Report, [32]byte) {
	t.Helper()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	report, link := uuid.New(), uuid.New()
	hash := sha256.Sum256([]byte("public token"))
	_, err := pool.Exec(
		t.Context(),
		`insert into reports (id, name, dsl, active) values ($1, 'public', '{"schema_version":2}', true)`,
		report,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		t.Context(),
		`insert into public_links (id, report_id, token_hash) values ($1, $2, $3)`,
		link,
		report,
		hash[:],
	)
	require.NoError(t, err)

	return NewReport(pool, nil, gen.Generate), hash
}
