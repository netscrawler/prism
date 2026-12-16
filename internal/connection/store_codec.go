package connection

import (
	"iter"
	"reflect"
	"strings"

	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
)

// Credentials возвращает секретные значения закреплённого подключения.
func (e Entry) Credentials() []secret.String {
	cfg := reflect.ValueOf(e.Config)
	if cfg.Kind() != reflect.Struct {
		return nil
	}

	fields := make(map[string]string)
	splitConfig(cfg, "", fields)

	values := make([]secret.String, 0, len(fields))
	for _, value := range fields {
		values = append(values, secret.String(value))
	}

	switch config := e.Config.(type) {
	case PostgresConfig:
		if config.DSN != "" {
			parsed, err := pgx.ParseConfig(config.DSN.Value())
			if err == nil && parsed.Password != "" {
				values = append(values, secret.String(parsed.Password))
			}
		}

	case HTTPConfig:
		if config.Password != "" {
			values = append(
				values,
				secret.BasicAuthCredential(config.User, config.Password),
			)
		}

	case PrometheusConfig:
		if auth := config.BasicAuth; auth != nil {
			values = append(
				values,
				secret.BasicAuthCredential(auth.User, auth.Password),
			)
		}
	}

	return values
}

func splitConfig(
	cfg reflect.Value,
	prefix string,
	secrets map[string]string,
) map[string]any {
	properties := make(map[string]any, cfg.NumField())

	for name, field := range configFields(cfg) {
		value := reflect.Indirect(field)
		switch {
		case value.Kind() == reflect.Struct:
			properties[name] = splitConfig(value, prefix+name+".", secrets)
		case value.IsValid() && value.Type() == reflect.TypeFor[secret.String]():
			if !value.IsZero() {
				secrets[prefix+name] = value.String()
			}

		case field.Kind() == reflect.Int64:
			// Длительности в схеме и JSON представлены целыми числами.
			properties[name] = field.Int()
		default:
			properties[name] = field.Interface()
		}
	}

	return properties
}

func restoreSecrets(
	cfg reflect.Value,
	prefix string,
	secrets map[string]string,
	register bool,
) {
	for name, field := range configFields(cfg) {
		path := prefix + name
		fieldType := field.Type()

		if field.Kind() == reflect.Pointer && field.IsNil() &&
			fieldType.Elem().Kind() == reflect.Struct &&
			hasNestedSecret(secrets, path+".") {
			field.Set(reflect.New(fieldType.Elem()))
		}

		value := reflect.Indirect(field)
		switch {
		case value.Kind() == reflect.Struct:
			restoreSecrets(value, path+".", secrets, register)
		case value.IsValid() && value.Type() == reflect.TypeFor[secret.String]():
			plain := secrets[path]
			delete(secrets, path)
			// Очищаем и значения, попавшие в properties при повреждении записи.
			value.SetString(plain)

			if register {
				secret.Register(secret.String(plain))
			}
		}
	}
}

func hasNestedSecret(secrets map[string]string, prefix string) bool {
	for path := range secrets {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}

	return false
}

func configFields(cfg reflect.Value) iter.Seq2[string, reflect.Value] {
	return func(yield func(string, reflect.Value) bool) {
		for field := range cfg.Type().Fields() {
			name := jsonFieldName(field)
			if name != "" && name != "-" &&
				!yield(name, cfg.FieldByIndex(field.Index)) {
				return
			}
		}
	}
}
