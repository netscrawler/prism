package connection

import (
	"encoding/json"
	"reflect"
)

// WriteInput содержит полную замену открытых свойств и изменения секретов.
type WriteInput struct {
	Name       string
	Kind       Kind
	Properties map[string]json.RawMessage
	Secrets    map[string]json.RawMessage
}

func (input WriteInput) config(previous any) (any, error) {
	schema, ok := input.Kind.Schema()
	if !ok {
		return nil, invalidMutation("unknown connection kind")
	}

	if !validWriteProperties(schema, input.Properties) {
		return nil, invalidMutation("invalid connection properties")
	}

	data, err := json.Marshal(input.Properties)
	if err != nil {
		return nil, invalidMutation("invalid connection properties")
	}

	cfg := reflect.New(input.Kind.ConfigType())
	if err := json.Unmarshal(data, cfg.Interface()); err != nil {
		return nil, invalidMutation("invalid connection properties")
	}

	fields := make(map[string]string)
	if previous != nil {
		before := splitConfig(reflect.ValueOf(previous), "", fields)
		if len(fields) > 0 && input.Kind != Postgres &&
			destinationChanged(before, cfg.Elem()) {
			for path := range fields {
				if _, supplied := input.Secrets[path]; !supplied {
					return nil, invalidMutation(
						"new credentials required for changed destination",
					)
				}
			}
		}
	}

	presence := make(map[string]bool)
	setSecretPresence(schema, "", fields, presence)

	for path, raw := range input.Secrets {
		if _, ok := presence[path]; !ok {
			return nil, invalidMutation("unknown connection secret")
		}

		var value string

		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, invalidMutation(
				"connection secret must be a string or null",
			)
		}

		// JSON null оставляет строку пустой.
		if value == "" {
			delete(fields, path)
		} else {
			fields[path] = value
		}
	}

	if input.Kind == Postgres && fields["dsn"] == "" {
		return nil, invalidMutation("dsn is required")
	}

	restoreSecrets(cfg.Elem(), "", fields, false)

	result := cfg.Elem().Interface()
	if http, ok := result.(HTTPConfig); ok {
		if (http.Auth == httpBearerAuth || http.Auth == httpHeaderAuth) &&
			http.Token == "" ||
			http.Auth == httpBasicAuth && http.Password == "" {
			return nil, invalidMutation("HTTP credentials required")
		}
	}

	return result, nil
}

// Для сетевых источников любое новое открытое поле по умолчанию требует повторной авторизации.
func destinationChanged(before map[string]any, next reflect.Value) bool {
	after := splitConfig(next, "", make(map[string]string))
	for _, properties := range []map[string]any{before, after} {
		delete(properties, "timeout")
		delete(properties, "Timeout")

		if headers, ok := properties["headers"].(map[string]string); ok &&
			len(headers) == 0 {
			delete(properties, "headers")
		}
	}

	return !reflect.DeepEqual(before, after)
}

func validWriteProperties(
	schema Schema,
	fields map[string]json.RawMessage,
) bool {
	for name, raw := range fields {
		property, ok := schema.Properties[name]
		if !ok || property.Secret {
			return false
		}

		if property.Properties != nil {
			var nested map[string]json.RawMessage

			if json.Unmarshal(raw, &nested) != nil ||
				!validWriteProperties(property, nested) {
				return false
			}
		}
	}

	return true
}
