package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// RunJournalEntry contains the selected journal columns before API projection.
type RunJournalEntry struct {
	DatasetID           *uuid.UUID                `json:"dataset_id,omitempty"`
	DatasetVersion      *int64                    `json:"dataset_version,omitempty"`
	DatasetName         *string                   `json:"dataset_name,omitempty"`
	Restricted          bool                      `json:"restricted"`
	ID                  uuid.UUID                 `json:"id"`
	ReportID            *uuid.UUID                `json:"report_id"`
	ReportTitle         *string                   `json:"report_title"`
	Kind                string                    `json:"kind"`
	Mode                string                    `json:"mode"`
	State               models.RunStatus          `json:"state"`
	CreatedAt           time.Time                 `json:"created_at"`
	StartedAt           *time.Time                `json:"started_at"`
	FinishedAt          *time.Time                `json:"finished_at"`
	Period              *models.ResolvedPeriod    `json:"period"`
	ErrorCode           *string                   `json:"error_code"`
	SkipReason          *string                   `json:"skip_reason"`
	ActorName           *string                   `json:"actor_name"`
	DocumentSource      string                    `json:"document_source"`
	PreviewNode         *string                   `json:"preview_node"`
	ArtifactsExpired    bool                      `json:"artifacts_expired"`
	DraftDSL            string                    `json:"draft_dsl,omitempty"`
	ActorID             *uuid.UUID                `json:"author_id"`
	ReportRevision      *int64                    `json:"report_revision"`
	ReportVersion       *int32                    `json:"report_version"`
	ScheduledAt         *time.Time                `json:"scheduled_at"`
	DeadlineAt          *time.Time                `json:"deadline_at"`
	CleanupObligationID *uuid.UUID                `json:"cleanup_obligation_id"`
	Nodes               []models.RunNodeTelemetry `json:"-"`
	ResultTables        []RunResultTable          `json:"result_tables"`
	Artifacts           []RunJournalArtifact      `json:"artifacts"`
	Deliveries          []RunJournalDelivery      `json:"deliveries"`
}

type RunResultTable struct {
	ID         uuid.UUID `json:"id"`
	ExportNode string    `json:"export_node"`
	Name       string    `json:"name"`
}

// RunJournalArtifact holds the public fields of a downloadable artifact.
type RunJournalArtifact struct {
	ID          uuid.UUID `json:"id"`
	ExportNode  string    `json:"export_node"`
	Format      string    `json:"format"`
	Name        string    `json:"name"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// RunJournalDelivery contains the public fields of a delivery in a full run detail.
type RunJournalDelivery struct {
	ID          uuid.UUID                `json:"id"`
	State       string                   `json:"state"`
	Target      runJournalDeliveryTarget `json:"target"`
	ArtifactIDs []uuid.UUID              `json:"artifact_ids"`
	CreatedAt   time.Time                `json:"created_at"`
	UpdatedAt   time.Time                `json:"updated_at"`
	ErrorCode   *string                  `json:"error_code"`
}

type runJournalDeliveryTarget struct {
	Channel   models.RecipientType `json:"channel"`
	Addresses []string             `json:"addresses,omitempty"`
	ChatID    string               `json:"chat_id,omitempty"`
	ThreadID  *int                 `json:"thread_id,omitempty"`
}

// ArtifactForDownload checks the run owner and current report visibility before returning metadata.
func (s *RunStore) ArtifactForDownload(
	ctx context.Context,
	filter sqlcgen.GetRunArtifactForDownloadParams,
) (sqlcgen.GetRunArtifactForDownloadRow, error) {
	filter.RetentionCutoff = s.journalCutoff()

	row, err := s.q.GetRunArtifactForDownload(ctx, filter)

	return row, translateNoRows(err)
}

// RunJournalOptions содержит только подписи, доступные в текущем журнале.
type RunJournalOptions struct {
	Reports []runJournalOption `json:"reports"`
	Actors  []runJournalOption `json:"actors"`
}

type runJournalOption struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// JournalOptions читает варианты фильтров без загрузки телеметрии запусков.
func (s *RunStore) JournalOptions(
	ctx context.Context,
	account uuid.UUID,
	privileged bool,
) (RunJournalOptions, error) {
	rows, err := s.q.ListRunJournalOptions(
		ctx,
		sqlcgen.ListRunJournalOptionsParams{
			RetentionCutoff: s.journalCutoff(),
			AccountID:       pgtype.UUID{Bytes: account, Valid: true},
			Privileged:      privileged,
		},
	)
	if err != nil {
		return RunJournalOptions{}, err
	}

	options := RunJournalOptions{
		Reports: []runJournalOption{},
		Actors:  []runJournalOption{},
	}
	for _, row := range rows {
		item := runJournalOption{ID: uuid.UUID(row.ID.Bytes), Name: row.Name}
		if row.Actor {
			options.Actors = append(options.Actors, item)
		} else {
			options.Reports = append(options.Reports, item)
		}
	}

	return options, nil
}

// Journal applies the same visibility predicate to the page and its total.
func (s *RunStore) Journal(
	ctx context.Context,
	filter sqlcgen.ListRunJournalParams,
) ([]RunJournalEntry, int, error) {
	filter.RetentionCutoff = s.journalCutoff()

	row, err := s.q.ListRunJournal(ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	var entries []RunJournalEntry

	if err := json.Unmarshal(row.Items, &entries); err != nil {
		return nil, 0, fmt.Errorf("decode run journal: %w", err)
	}

	if filter.RunID.Valid && len(entries) == 1 && entries[0].DraftDSL != "" {
		entries[0].DraftDSL = draftGraph(entries[0].DraftDSL)
	}

	if filter.Privileged && len(entries) != 0 {
		if err := s.readJournalNodes(
			ctx,
			entries,
			filter.AccountID,
		); err != nil {
			return nil, 0, err
		}
	}

	return entries, int(row.Total), nil
}

// draftGraph оставляет только структуру схемы, без кода и настроек источников.
func draftGraph(raw string) string {
	report, result := dsl.Validate([]byte(raw), dsl.ValidationContext{})
	if !result.Valid {
		return ""
	}

	type node struct {
		ID        string   `json:"id"`
		Component string   `json:"component"`
		Inputs    []string `json:"inputs,omitempty"`
		Output    string   `json:"output,omitempty"`
	}

	graph := struct {
		SchemaVersion int    `json:"schema_version"`
		Nodes         []node `json:"nodes"`
	}{report.SchemaVersion, make([]node, len(report.Nodes))}
	for i, n := range report.Nodes {
		graph.Nodes[i] = node{n.ID, n.Component, n.Inputs, n.Output}
	}

	data, err := json.Marshal(graph)
	if err != nil {
		return ""
	}

	return string(data)
}

func (s *RunStore) readJournalNodes(
	ctx context.Context,
	entries []RunJournalEntry,
	account pgtype.UUID,
) error {
	ids := make([]pgtype.UUID, 0, len(entries))
	indexes := make(map[pgtype.UUID]int, len(entries))

	for i := range entries {
		// Воркер сохраняет телеметрию при завершении, в другом снимке БД.
		if entries[i].Restricted || entries[i].State == "queued" ||
			entries[i].State == "running" {
			continue
		}

		id := pgtype.UUID{Bytes: entries[i].ID, Valid: true}

		ids = append(ids, id)
		indexes[id] = i
	}

	if len(ids) == 0 {
		return nil
	}

	rows, err := s.q.ListRunNodeTelemetry(ctx, ids)
	if err != nil {
		return err
	}

	for _, row := range rows {
		node, err := decodeRunNodeTelemetry(row)
		if err != nil {
			return err
		}

		entry := &entries[indexes[row.RunID]]

		if entry.ActorID == nil || *entry.ActorID != uuid.UUID(account.Bytes) {
			node.MissingColumn = ""
			if entry.Kind == string(models.RunKindTest) ||
				entry.Mode == "file" {
				node.Artifacts = nil
			}
		}

		entry.Nodes = append(entry.Nodes, node)
	}

	return nil
}

// PreviewForRender читает снимок завершённого предпросмотра указанного узла только для его автора.
func (s *RunStore) PreviewForRender(
	ctx context.Context,
	runID, accountID uuid.UUID,
	nodeID string,
) (sqlcgen.GetPreviewForRenderRow, error) {
	row, err := s.q.GetPreviewForRender(ctx, sqlcgen.GetPreviewForRenderParams{
		RunID: pgtype.UUID{
			Bytes: runID,
			Valid: true,
		},
		AccountID:       pgtype.UUID{Bytes: accountID, Valid: true},
		NodeID:          nodeID,
		RetentionCutoff: s.journalCutoff(),
	})

	return row, translateNoRows(err)
}
