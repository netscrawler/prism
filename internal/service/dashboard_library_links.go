package service

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/dataset"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func invalidLibraryLink() error {
	return &auth.ValidationError{
		Field:   "definition.panels",
		Code:    "invalid_library_panel",
		Message: "Проверьте доступ и версию связанной панели или отвяжите её в макете.",
	}
}

func panelContent(p dsl.DashboardPanel) ([]byte, error) {
	source := p.Source
	if source != nil && source.Scope == sharedScope {
		source = nil
	}

	return json.Marshal(
		dsl.DashboardPanel{
			Title:         p.Title,
			Source:        source,
			Nodes:         p.Nodes,
			Visualization: p.Visualization,
			Static:        p.Static,
		},
		jsontext.ReorderRawObjects(true),
	)
}

func previousPanels(raw []byte) (map[string]dsl.DashboardPanel, error) {
	var doc dsl.Dashboard

	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}

	panels := make(map[string]dsl.DashboardPanel, len(doc.Panels))
	for _, p := range doc.Panels {
		panels[p.ID] = p
	}

	return panels, nil
}

// Историческую версию можно восстановить из публикации или сохранить после отката.
// Новая привязка требует актуальной версии, даже если список открыт давно.
func checkLibraryLinks(
	ctx context.Context,
	q *sqlcgen.Queries,
	panels []dsl.DashboardPanel,
	previous []byte,
) error {
	cache := make(map[string]LibraryPanel)

	var prior map[string]dsl.DashboardPanel

	for _, p := range panels {
		if p.Library == nil {
			continue
		}

		link := *p.Library
		item, ok := cache[link.ID]

		if !ok {
			id, err := uuid.Parse(link.ID)
			if err != nil {
				return invalidLibraryLink()
			}

			item, err = lockLibraryPanel(ctx, q, id)
			if errors.Is(err, models.ErrNotFound) {
				return invalidLibraryLink()
			}

			if err != nil {
				return err
			}

			cache[link.ID] = item
		}

		if link.Version != item.Version && prior == nil && previous != nil {
			var err error

			prior, err = previousPanels(previous)
			if err != nil {
				return err
			}
		}

		var expected dsl.DashboardPanel

		if link.Version == item.Version {
			if err := json.Unmarshal(item.Panel, &expected); err != nil {
				return err
			}
		} else {
			expected = prior[p.ID]
			if expected.Library == nil || *expected.Library != link {
				return invalidLibraryLink()
			}
		}

		want, err := panelContent(expected)
		if err != nil {
			return err
		}

		actual, err := panelContent(p)
		if err != nil {
			return err
		}

		if !bytes.Equal(actual, want) {
			return invalidLibraryLink()
		}
	}

	return nil
}

func applyLibraryPanel(
	ctx context.Context,
	q *sqlcgen.Queries,
	panel LibraryPanel,
	ids []pgtype.UUID,
	limit int64,
) error {
	var template dsl.DashboardPanel

	if err := json.Unmarshal(panel.Panel, &template); err != nil {
		return err
	}

	link := dsl.DashboardLibraryLink{
		ID:      panel.ID.String(),
		Version: panel.Version,
	}

	content, err := panelContent(template)
	if err != nil {
		return err
	}

	change := panelChange{
		link:     link,
		template: template,
		size:     int64(len(content)),
		limit:    limit,
	}
	for _, id := range ids {
		if err := updateLinkedDashboard(
			ctx,
			q,
			id.Bytes,
			change,
		); err != nil {
			return err
		}
	}

	return nil
}

// Сначала обновляем документы независимо, затем фиксируем общие зависимости один раз.
func updateLinkedDashboard(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	change panelChange,
) error {
	row, err := readDashboard(ctx, q, id, true)
	if errors.Is(err, models.ErrNotFound) {
		return auth.ErrPermissionDenied
	}

	if err != nil {
		return err
	}

	var draft dsl.Dashboard

	if decodeErr := json.Unmarshal(row.Draft, &draft); decodeErr != nil {
		return decodeErr
	}

	var published dsl.Dashboard

	pub, err := q.CurrentDashboardGraph(ctx, row.ID)
	if err == nil {
		err = json.Unmarshal(pub.Definition, &published)
	}

	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	updated, err := change.replace(draft, row.Name, row.Description)
	if err != nil {
		return err
	}

	release, err := change.replace(published, pub.Name, pub.Description)
	if err != nil {
		return err
	}

	if updated == nil && release == nil {
		return nil
	}

	graphs := dashboardGraphs(draft)

	var retained [][]dsl.Node

	if updated == nil {
		retained, graphs = graphs, nil
	}

	if release == nil {
		retained = dashboardGraphs(published)
	}

	action := dashboardDraftAction

	if release != nil {
		if !canWriteDashboard(row.Level, dashboardPublishAction) {
			return auth.ErrPermissionDenied
		}

		action = dashboardPublishAction

		graphs = append(graphs, dashboardGraphs(published)...)
	}

	if err := replaceDashboardSources(
		ctx,
		q,
		id,
		graphs,
		retained,
	); err != nil {
		return err
	}

	if updated == nil {
		updated = row.Draft
	}

	if err := q.UpdateDashboardDraft(
		ctx,
		sqlcgen.UpdateDashboardDraftParams{
			ID:          row.ID,
			Name:        row.Name,
			Description: row.Description,
			Draft:       updated,
		},
	); err != nil {
		return err
	}

	if release != nil {
		if err := publishLinkedDashboard(
			ctx,
			q,
			row.ID,
			published,
			release,
		); err != nil {
			return err
		}
	}

	return audit.Write(
		ctx,
		q,
		audit.Event{
			ObjectType: dashboardObject,
			ObjectKey:  id.String(),
			Action:     action,
			Result:     audit.ResultSuccess,
		},
	)
}

type panelChange struct {
	link        dsl.DashboardLibraryLink
	template    dsl.DashboardPanel
	size, limit int64
}

func (c panelChange) replace(
	doc dsl.Dashboard,
	name, description string,
) ([]byte, error) {
	link, template := c.link, c.template

	var expanded int64

	for i := range doc.Panels {
		p := &doc.Panels[i]
		if p.Library == nil || p.Library.ID != link.ID {
			continue
		}

		if p.Source != nil && p.Source.Scope == sharedScope {
			if template.Source != nil {
				return nil, invalidLibraryLink()
			}
		} else {
			p.Source = template.Source
		}

		p.Title = template.Title
		p.Nodes = template.Nodes
		p.Visualization = template.Visualization
		p.Static = template.Static
		p.Library = &link

		expanded += c.size

		if c.limit > 0 && expanded > c.limit {
			return nil, oversizedDashboard()
		}
	}

	if expanded == 0 {
		return nil, nil
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}

	if c.limit > 0 {
		envelope, encodeErr := json.Marshal(
			DashboardDraft{
				Name:        name,
				Description: description,
				Definition:  raw,
			},
		)
		if encodeErr != nil {
			return nil, encodeErr
		}

		if int64(len(envelope)) > c.limit {
			return nil, oversizedDashboard()
		}
	}

	if _, result := dsl.ValidateDashboard(
		raw,
		dsl.ValidationContext{},
	); !result.Valid {
		return nil, invalidLibraryLink()
	}

	return raw, nil
}

func publishLinkedDashboard(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	doc dsl.Dashboard,
	raw []byte,
) error {
	ids := []pgtype.UUID{}
	for _, nodes := range dashboardGraphs(doc) {
		refs, err := dataset.Sources(dsl.Dataset{Nodes: nodes})
		if err != nil {
			return err
		}

		for _, ref := range refs {
			ids = append(ids, accessUUID(ref.ID))
		}
	}

	return q.PublishLibraryDashboard(
		ctx,
		sqlcgen.PublishLibraryDashboardParams{
			ID:       id,
			Document: raw,
			Datasets: ids,
			Actor:    accessActor(ctx),
		},
	)
}

func oversizedDashboard() error {
	return &auth.ValidationError{
		Field:   "panel",
		Code:    "dashboard_too_large",
		Message: "После обновления связанный дашборд превысит допустимый размер.",
	}
}
