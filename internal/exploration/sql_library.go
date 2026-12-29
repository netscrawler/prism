package exploration

import (
	"context"
	"encoding/json"
	"strings"

	"prism/internal/connection"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
)

// SQLEntry хранит только текст фрагмента или настройки запроса без данных результата.
type SQLEntry struct {
	Name       string            `json:"name"`
	Type       string            `json:"type"`
	SQL        string            `json:"sql"`
	Kind       connection.Kind   `json:"kind,omitempty"`
	Connection string            `json:"connection,omitempty"`
	Params     map[string]string `json:"params,omitempty"`
}

func (s Storage) SaveSQL(
	ctx context.Context,
	owner uuid.UUID,
	entry SQLEntry,
) (json.RawMessage, error) {
	if strings.TrimSpace(entry.Name) == "" ||
		strings.ContainsRune(entry.Name, 0) ||
		strings.TrimSpace(entry.SQL) == "" ||
		strings.ContainsRune(entry.SQL, 0) {
		return nil, ErrInvalidSQL
	}

	switch entry.Type {
	case "snippet":
		if entry.Kind != "" || entry.Connection != "" || entry.Params != nil {
			return nil, ErrInvalidSQL
		}

	case "query":
		req := SQLRequest{
			Kind:       entry.Kind,
			Connection: entry.Connection,
			SQL:        entry.SQL,
			Params:     entry.Params,
		}
		if !req.ValidSQL() {
			return nil, ErrInvalidSQL
		}

		entry.Params = publicParams(entry.Params)

	default:
		return nil, ErrInvalidSQL
	}

	data, err := json.Marshal(entry)
	if err != nil {
		return nil, err
	}

	err = sqlcgen.New(s.Pool).
		SaveExplorationSQL(ctx, sqlcgen.SaveExplorationSQLParams{OwnerID: pgID(owner), Entry: data})

	return data, err
}

func (s Storage) SQLLibrary(
	ctx context.Context,
	owner uuid.UUID,
) ([]json.RawMessage, error) {
	rows, err := sqlcgen.New(s.Pool).ListExplorationSQL(ctx, pgID(owner))
	if err != nil {
		return nil, err
	}

	entries := make([]json.RawMessage, len(rows))
	for i, row := range rows {
		entries[i] = row
	}

	return entries, nil
}
