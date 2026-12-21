package http

import (
	"strings"
	"testing"

	openapi "prism/docs/api"
	"prism/internal/connection"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestOpenAPIConnectionSecretKeysMatchRegistry(t *testing.T) {
	t.Parallel()

	var spec struct {
		Components struct {
			Schemas struct {
				Kind struct {
					Enum []connection.Kind `yaml:"enum"`
				} `yaml:"ConnectionKind"`
				Keys struct {
					Enum []string `yaml:"enum"`
				} `yaml:"ConnectionSecretKeys"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}

	require.NoError(t, yaml.Unmarshal(openapi.Spec, &spec))

	schemas := spec.Components.Schemas
	keys := make(map[string]bool)

	for _, kind := range schemas.Kind.Enum {
		schema, ok := kind.Schema()
		require.True(t, ok, "%s", kind)
		collectConnectionSecretKeys(keys, schema, nil)
	}

	require.Len(t, schemas.Keys.Enum, len(keys))

	for _, key := range schemas.Keys.Enum {
		require.True(t, keys[key], "%s", key)
		delete(keys, key)
	}
}

func collectConnectionSecretKeys(
	keys map[string]bool,
	schema connection.Schema,
	path []string,
) {
	if schema.Secret {
		keys[strings.Join(path, ".")] = true
	}

	for name, child := range schema.Properties {
		collectConnectionSecretKeys(keys, child, append(path, name))
	}
}

func TestOpenAPIEditorConnections(t *testing.T) {
	t.Parallel()

	schema := openAPIObjectAt(
		newOpenAPIContract(t).document,
		"components",
		"schemas",
		"EditorDictionaries",
	)
	require.Contains(t, schema["required"], "http_secrets")
}
