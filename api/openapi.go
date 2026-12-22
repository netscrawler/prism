// Package openapi встраивает спецификацию HTTP API Prism в бинарник.
package openapi

import _ "embed"

// Spec содержит OpenAPI-описание HTTP API Prism.
//
//go:embed openapi.yaml
var Spec []byte
