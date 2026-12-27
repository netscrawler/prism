package connection

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// ErrKindMismatch означает, что имя существует, но ни один вид не подходит узлу.
var ErrKindMismatch = errors.New("connection_kind_mismatch")

// Usage перечисляет узлы одного отчёта, зависящие от подключения.
type Usage struct {
	Hidden      bool
	ReportID    uuid.UUID
	ReportName  string
	Archived    bool
	NodeIDs     []string
	HTTPSecrets []string `json:"-"`
}

// UsageFinder находит текущие ссылки на подключение в отчётах.
type UsageFinder interface {
	Find(ctx context.Context, kind Kind, name string) ([]Usage, error)
}
