package dto

import (
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/export/layout"
	"prism/internal/models"

	"github.com/google/uuid"
)

type EditorConnection struct {
	Scope       string    `json:"scope"`
	DisplayName string    `json:"display_name"`
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Kind        string    `json:"kind"`
}

type EditorDictionaries struct {
	SecretIDs         map[string]uuid.UUID                  `json:"secret_ids"`
	HTTPSecrets       map[string][]string                   `json:"http_secrets"`
	BlockFormats      map[layout.BlockType][]layout.Format  `json:"block_formats"`
	Palette           []layout.PaletteColor                 `json:"palette"`
	StylePresets      map[string]layout.StylePreset         `json:"style_presets"`
	ConnectionSchemas map[connection.Kind]connection.Schema `json:"connection_schemas,omitempty"`
	Connections       []EditorConnection                    `json:"connections"`
	ExportFormats     []string                              `json:"export_formats"`
	RecipientTypes    []models.RecipientType                `json:"recipient_types"`
	PeriodPresets     []models.PeriodName                   `json:"period_presets"`
	Recipients        []string                              `json:"recipients"`
	Chats             []string                              `json:"chats"`
	Crons             []string                              `json:"crons"`
	ScriptActions     map[string]auth.ObjectActions         `json:"script_actions"`
	Scripts           []string                              `json:"scripts"`
	Secrets           []string                              `json:"secrets"`
}
