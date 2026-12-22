package dto

import (
	"prism/internal/component"
)

type ComponentOutputRule struct {
	Count       int    `json:"count"`
	Declaration string `json:"declaration"`
}

type CatalogComponent struct {
	Name        string                   `json:"name"`
	Kind        component.Kind           `json:"kind"`
	Title       string                   `json:"title"`
	Description string                   `json:"description"`
	Properties  map[string]any           `json:"properties_schema"`
	Inputs      component.InputRule      `json:"inputs"`
	Outputs     ComponentOutputRule      `json:"outputs"`
	Connection  component.ConnectionRule `json:"connection"`
}
