package service

import (
	"encoding/json/v2"
	"fmt"

	"prism/internal/dsl"
)

// DatasetGraph содержит только открытые поля. Код узлов, значения параметров
// и произвольные настройки редактора могут содержать секреты.
type DatasetGraph struct {
	Retention         *dsl.DatasetRetention `json:"retention,omitempty"`
	StorageConnection string                `json:"storage_connection,omitempty"`
	SchemaVersion     int                   `json:"schema_version"`
	Cache             *dsl.DatasetCache     `json:"cache,omitempty"`
	Nodes             []struct {
		ID         string   `json:"id"`
		Component  string   `json:"component"`
		Inputs     []string `json:"inputs,omitempty"`
		Output     string   `json:"output,omitempty"`
		Connection string   `json:"connection,omitempty"`
	} `json:"nodes"`
	Outputs    []dsl.DatasetOutput `json:"outputs"`
	Parameters []struct {
		Name     string `json:"name"`
		Type     string `json:"type"`
		Required bool   `json:"required,omitzero"`
	} `json:"parameters,omitempty"`
}

func safeDatasetGraph(raw []byte) (*DatasetGraph, error) {
	var graph DatasetGraph

	if err := json.Unmarshal(raw, &graph); err != nil {
		return nil, fmt.Errorf("read dataset graph: %w", err)
	}

	return &graph, nil
}
