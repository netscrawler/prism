package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"prism/internal/auth"
	"prism/internal/component"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"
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

type outputRule struct {
	Count       int    `json:"count"`
	Declaration string `json:"declaration"`
}

type catalogComponent struct {
	Name        string                   `json:"name"`
	Kind        component.Kind           `json:"kind"`
	Title       string                   `json:"title"`
	Description string                   `json:"description"`
	Properties  map[string]any           `json:"properties_schema"`
	Inputs      component.InputRule      `json:"inputs"`
	Outputs     outputRule               `json:"outputs"`
	Connection  component.ConnectionRule `json:"connection"`
}

func buildComponentCatalog() []byte {
	defs := component.All()
	entries := make([]catalogComponent, 0, len(defs))

	declarations := map[int]string{
		-1: "properties.outputs",
		0:  "none",
		1:  "output",
	}
	for _, def := range defs {
		if def.Connection.Kinds == nil {
			def.Connection.Kinds = []connection.Kind{}
		}

		entries = append(entries, catalogComponent{
			Name:        def.Name,
			Kind:        def.Kind,
			Title:       def.Title,
			Description: def.Description,
			Properties:  def.Schema(),
			Inputs:      def.Inputs,
			Outputs: outputRule{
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
	w.Header().Set("Content-Type", contentType)

	if _, err := w.Write(data); err != nil {
		h.log.WarnContext(
			r.Context(),
			"write editor contract",
			slog.Any("error", err),
		)
	}
}

type editorConnection struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type editorDictionaries struct {
	HTTPSecrets       map[string][]string                   `json:"http_secrets"`
	BlockFormats      map[layout.BlockType][]layout.Format  `json:"block_formats"`
	Palette           []layout.PaletteColor                 `json:"palette"`
	StylePresets      map[string]layout.StylePreset         `json:"style_presets"`
	ConnectionSchemas map[connection.Kind]connection.Schema `json:"connection_schemas,omitempty"`
	Connections       []editorConnection                    `json:"connections"`
	ExportFormats     []string                              `json:"export_formats"`
	RecipientTypes    []models.RecipientType                `json:"recipient_types"`
	PeriodPresets     []models.PeriodName                   `json:"period_presets"`
	Recipients        []string                              `json:"recipients"`
	Chats             []string                              `json:"chats"`
	Crons             []string                              `json:"crons"`
	Scripts           []string                              `json:"scripts"`
	Secrets           []string                              `json:"secrets"`
}

// Dictionaries возвращает справочные данные редактора.
func (h *EditorContractsHandler) Dictionaries(
	w http.ResponseWriter,
	r *http.Request,
) {
	connections, err := h.queries.ListConnectionNames(r.Context())
	if err != nil {
		h.log.ErrorContext(
			r.Context(),
			"read connection names",
			slog.Any("error", err),
		)
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	names, err := h.queries.GetEditorDictionaryNames(r.Context())
	if err != nil {
		h.log.ErrorContext(
			r.Context(),
			"read editor dictionary names",
			slog.Any("error", err),
		)
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	dictionaries := editorDictionaries{
		BlockFormats:  layout.BlockFormats(),
		Palette:       layout.Palette,
		StylePresets:  layout.StylePresets,
		Connections:   make([]editorConnection, 0, len(connections)),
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
		Scripts: names.Scripts, Secrets: names.Secrets,
	}

	for _, c := range connections {
		dictionaries.Connections = append(
			dictionaries.Connections,
			editorConnection{Name: c.Name, Kind: c.Kind},
		)
		if c.Kind == string(connection.HTTP) {
			dictionaries.HTTPSecrets[c.Name] = compatibleHTTPSecrets(
				c.BaseUrl,
				names,
			)
		}
	}

	principal, ok := auth.PrincipalFrom(r.Context())
	if ok && principal.Role == auth.RoleAdmin {
		dictionaries.ConnectionSchemas = connection.Schemas()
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
