package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"prism/internal/api/http/dto"
	"prism/internal/auth"
	"prism/internal/component"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// EditorContractsHandler публикует схему отчёта, каталог и справочники редактора.
type EditorContractsHandler struct {
	queries    *sqlcgen.Queries
	log        *slog.Logger
	schema     []byte
	components []byte
}

var (
	reportSchema     = sync.OnceValue(dsl.JSONSchema)
	componentCatalog = sync.OnceValue(buildComponentCatalog)
)

// NewEditorContractsHandler подготавливает неизменяемые контракты при запуске.
func NewEditorContractsHandler(
	queries *sqlcgen.Queries,
	log *slog.Logger,
) *EditorContractsHandler {
	return &EditorContractsHandler{
		queries: queries, log: log,
		schema: reportSchema(), components: componentCatalog(),
	}
}

func buildComponentCatalog() []byte {
	defs := component.All()
	entries := make([]dto.CatalogComponent, 0, len(defs))

	declarations := map[int]string{
		-1: "properties.outputs",
		0:  "none",
		1:  "output",
	}
	for _, def := range defs {
		if def.Connection.Kinds == nil {
			def.Connection.Kinds = []connection.Kind{}
		}

		entries = append(entries, dto.CatalogComponent{
			Name:        def.Name,
			Kind:        def.Kind,
			Title:       def.Title,
			Description: def.Description,
			Properties:  def.Schema(),
			Inputs:      def.Inputs,
			Outputs: dto.ComponentOutputRule{
				Count:       def.Outputs,
				Declaration: declarations[def.Outputs],
			},
			Connection: def.Connection,
		})
	}

	data, err := json.Marshal(entries)
	if err != nil {
		panic(fmt.Errorf("encode editor component catalog: %w", err))
	}

	return data
}

// ReportSchema возвращает схему DSL v2.
func (h *EditorContractsHandler) ReportSchema(
	w http.ResponseWriter,
	r *http.Request,
) {
	h.writeContract(w, r, "application/schema+json", h.schema)
}

// Components возвращает каталог компонентов графа отчёта.
func (h *EditorContractsHandler) Components(
	w http.ResponseWriter,
	r *http.Request,
) {
	h.writeContract(w, r, "application/json", h.components)
}

func (h *EditorContractsHandler) writeContract(
	w http.ResponseWriter,
	r *http.Request,
	contentType string,
	data []byte,
) {
	w.Header().Set(httplib.ContentType, contentType)

	if _, err := w.Write(data); err != nil {
		h.log.WarnContext(
			r.Context(),
			"write editor contract",
			slog.Any("error", err),
		)
	}
}

// Dictionaries возвращает справочные данные редактора.
func (h *EditorContractsHandler) Dictionaries(
	w http.ResponseWriter,
	r *http.Request,
) {
	actor := editorActor(r)

	scope := connection.ScopeFrom(r.Context())
	if err := connection.TouchDraft(r.Context(), h.queries); err != nil {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	connections, err := h.queries.ListConnectionNames(
		r.Context(),
		sqlcgen.ListConnectionNamesParams{
			Actor: actor,
			ReportID: pgtype.UUID{
				Bytes: scope.ReportID,
				Valid: scope.ReportID != uuid.Nil,
			},
			DraftID: pgtype.UUID{
				Bytes: scope.DraftID,
				Valid: scope.DraftID != uuid.Nil,
			},
		},
	)
	if err != nil {
		h.log.ErrorContext(
			r.Context(),
			"read connection names",
			slog.Any("error", err),
		)
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	names, err := h.queries.GetEditorDictionaryNames(r.Context(), actor)
	if err != nil {
		h.log.ErrorContext(
			r.Context(),
			"read editor dictionary names",
			slog.Any("error", err),
		)
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	scripts, err := h.queries.ListEditorScripts(r.Context(), actor)
	if err != nil {
		h.log.ErrorContext(
			r.Context(),
			"read editor scripts",
			slog.Any("error", err),
		)
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	dictionaries := dto.EditorDictionaries{
		BlockFormats:  layout.BlockFormats(),
		Palette:       layout.Palette,
		StylePresets:  layout.StylePresets,
		Connections:   make([]dto.EditorConnection, 0, len(connections)),
		HTTPSecrets:   make(map[string][]string),
		ExportFormats: layout.OutputFormats(),
		RecipientTypes: []models.RecipientType{
			models.EmailRecipient,
			models.TelegramRecipient,
			models.SambaRecipient,
			models.MaxRecipient,
		},
		PeriodPresets: models.PeriodPresets(),
		Recipients:    names.Recipients, Chats: names.Chats, Crons: names.Crons,
		Scripts:           make([]string, 0, len(scripts)),
		ScriptActions:     make(map[string]auth.ObjectActions, len(scripts)),
		Secrets:           names.Secrets,
		SecretIDs:         make(map[string]uuid.UUID, len(names.Secrets)),
		ConnectionSchemas: connection.Schemas(),
	}

	for i, name := range names.Secrets {
		dictionaries.SecretIDs[name] = names.SecretIds[i].Bytes
	}

	for _, s := range scripts {
		dictionaries.Scripts = append(dictionaries.Scripts, s.Name)
		dictionaries.ScriptActions[s.Name] = auth.NewObjectActions(
			s.Mask,
			s.CanManage,
		)
	}

	for _, c := range connections {
		area := "personal"
		if connection.IsLocal(c.Name) {
			area = reportObjectType
		}

		dictionaries.Connections = append(
			dictionaries.Connections,
			dto.EditorConnection{
				ID:          c.ID.Bytes,
				Name:        c.Name,
				Kind:        c.Kind,
				Scope:       area,
				DisplayName: c.DisplayName,
			},
		)
		if c.Kind == string(connection.HTTP) {
			dictionaries.HTTPSecrets[c.Name] = compatibleHTTPSecrets(
				c.BaseUrl,
				names,
			)
		}
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		dictionaries,
		"write editor dictionaries",
	)
}

func compatibleHTTPSecrets(
	address string,
	names sqlcgen.GetEditorDictionaryNamesRow,
) []string {
	allowed := []string{}
	u, err := connection.ParseHTTPURL(address)

	if err != nil || u.Hostname() == "" || u.User != nil {
		return allowed
	}

	for i, host := range names.SecretHosts {
		if secret.HostMatches(host, u) {
			allowed = append(allowed, names.Secrets[i])
		}
	}

	return allowed
}

func editorActor(r *http.Request) pgtype.UUID {
	principal, ok := auth.PrincipalFrom(r.Context())

	return pgtype.UUID{Bytes: principal.AccountID, Valid: ok}
}
