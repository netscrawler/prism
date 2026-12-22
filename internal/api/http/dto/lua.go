package dto

import (
	"encoding/json/jsontext"
)

type LuaEditorRequest struct {
	Code   *string `json:"code"`
	Cursor *int    `json:"cursor"`
	Format bool    `json:"format"`
}

type LuaTrialRequest struct {
	Code   *string        `json:"code"`
	Inputs jsontext.Value `json:"inputs"`
	Params jsontext.Value `json:"params"`
}

type LuaTrialDiagnostic struct {
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
}
