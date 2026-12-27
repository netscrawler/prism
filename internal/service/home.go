package service

import (
	"context"
	"fmt"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
)

// Home содержит доступные владельцу закрепления и последние посещения.
type Home struct {
	Pinned []HomeItem `json:"pinned"`
	Recent []HomeItem `json:"recent"`
}

// HomeItem ведёт на отчёт либо на его HTML-выход.
type HomeItem struct {
	ReportID    uuid.UUID `json:"report_id"`
	Title       string    `json:"title"`
	NodeID      string    `json:"node_id,omitempty"`
	ReportTitle string    `json:"report_title,omitempty"`
	Pinned      bool      `json:"pinned"`
}

// Home читает обе подборки с проверкой текущих прав и названий.
func (r *ReportReader) Home(
	ctx context.Context,
	p auth.Principal,
) (Home, error) {
	rows, err := r.q.ListHome(ctx, accessUUID(p.AccountID))
	if err != nil {
		return Home{}, fmt.Errorf("list home: %w", err)
	}

	home := Home{Pinned: []HomeItem{}, Recent: []HomeItem{}}
	for _, row := range rows {
		item := HomeItem{
			ReportID:    uuid.UUID(row.ReportID.Bytes),
			NodeID:      row.NodeID,
			Title:       row.Title,
			ReportTitle: row.ReportTitle,
			Pinned:      row.Pinned,
		}
		if row.Pinned {
			home.Pinned = append(home.Pinned, item)
		}

		if row.Recent {
			home.Recent = append(home.Recent, item)
		}
	}

	return home, nil
}

// Visit поднимает объект в начало истории, сохраняя закрепление.
func (r *ReportReader) Visit(
	ctx context.Context,
	p auth.Principal,
	id uuid.UUID,
	node string,
) error {
	return r.updateHome(ctx, p, id, node, nil)
}

// SetPin меняет закрепление без записи визита.
func (r *ReportReader) SetPin(
	ctx context.Context,
	p auth.Principal,
	id uuid.UUID,
	node string,
	pinned bool,
) error {
	return r.updateHome(ctx, p, id, node, &pinned)
}

func (r *ReportReader) updateHome(
	ctx context.Context,
	p auth.Principal,
	id uuid.UUID,
	node string,
	pinned *bool,
) error {
	updated, err := r.q.UpdateHome(ctx, sqlcgen.UpdateHomeParams{
		AccountID: accessUUID(p.AccountID),
		ReportID:  accessUUID(id),
		NodeID:    node,
		Pinned:    pinned,
	})
	if err != nil {
		return fmt.Errorf("update home: %w", err)
	}

	if !updated {
		return models.ErrNotFound
	}

	return nil
}
