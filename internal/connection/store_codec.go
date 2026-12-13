package connection

import (
	"iter"
	"reflect"

	"support_bot/internal/pkg/secret"
)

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
) {
	for name, field := range configFields(cfg) {
		value := reflect.Indirect(field)
		switch {
		case value.Kind() == reflect.Struct:
			restoreSecrets(value, prefix+name+".", secrets)
		case value.IsValid() && value.Type() == reflect.TypeFor[secret.String]():
			path := prefix + name
			plain := secrets[path]
			delete(secrets, path)
			// Очищаем и значения, попавшие в properties при повреждении записи.
			value.SetString(plain)
			secret.Register(secret.String(plain))
		}
	}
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
