package connection

import (
	"encoding/json"
	"math"
	"reflect"
	"time"
)

// WriteInput содержит полную замену открытых свойств и изменения секретов.
type WriteInput struct {
	Postgres       *PostgresInput
	Name           string
	Kind           Kind
	Properties     map[string]json.RawMessage
	Secrets        map[string]json.RawMessage
	HTTPCredential *HTTPCredential
}

func (input WriteInput) config(previous Entry) (any, error) {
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
	if json.Unmarshal(data, cfg.Interface()) != nil {
		return nil, invalidMutation("invalid connection properties")
	}

	fields, err := input.savedFields(previous, cfg.Elem())
	if err != nil {
		return nil, err
	}

	presence := make(map[string]bool)
	setSecretPresence(schema, "", fields, presence)

	for path, raw := range input.Secrets {
		if _, ok := presence[path]; !ok {
			return nil, invalidMutation("unknown connection secret")
		}

		var value string

		if json.Unmarshal(raw, &value) != nil {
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

	if input.Postgres != nil {
		if input.Kind != Postgres || len(input.Secrets) != 0 {
			return nil, invalidMutation("invalid postgres input")
		}

		fields["dsn"], err = input.Postgres.dsn(fields["dsn"])
		if err != nil {
			return nil, err
		}
	}

	if input.Kind == Postgres && fields["dsn"] == "" {
		return nil, invalidMutation("dsn is required")
	}

	restoreSecrets(cfg.Elem(), "", fields, false)

	result := cfg.Elem().Interface()
	if http, ok := result.(HTTPConfig); ok {
		if input.linked(previous.HTTPSecretName) {
			if http.Auth == "" || len(input.Secrets) > 0 || http.User != "" ||
				http.Password != "" ||
				http.Token != "" {
				return nil, invalidMutation("invalid linked HTTP credentials")
			}

			return result, nil
		}

		if (http.Auth == httpBearerAuth || http.Auth == httpHeaderAuth) &&
			http.Token == "" ||
			http.Auth == httpBasicAuth &&
				(http.Password == "" || http.User == "") {
			return nil, invalidMutation("HTTP credentials required")
		}
	}

	return result, nil
}

func (input WriteInput) savedFields(
	previous Entry,
	next reflect.Value,
) (map[string]string, error) {
	fields := make(map[string]string)
	if input.HTTPCredential != nil {
		if input.Kind != HTTP || !input.HTTPCredential.valid() {
			return nil, invalidMutation("invalid HTTP credential")
		}

		return fields, nil
	}

	if previous.Config == nil {
		return fields, nil
	}

	before := splitConfig(reflect.ValueOf(previous.Config), "", fields)
	if input.Kind == Postgres || !destinationChanged(before, next) {
		return fields, nil
	}

	if previous.HTTPSecretName != "" {
		return nil, invalidMutation(
			"changed HTTP destination requires an explicit credential choice",
		)
	}

	for path := range fields {
		if _, supplied := input.Secrets[path]; !supplied {
			return nil, invalidMutation(
				"new credentials required for changed destination",
			)
		}
	}

	return fields, nil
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

		switch name {
		case "timeout", "Timeout", "statement_timeout":
			var d time.Duration

			if json.Unmarshal(raw, &d) != nil || d < 0 {
				return false
			}

			// PostgreSQL принимает statement_timeout в целых миллисекундах.
			if name == "statement_timeout" &&
				(d%time.Millisecond != 0 || d.Milliseconds() > math.MaxInt32) {
				return false
			}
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
