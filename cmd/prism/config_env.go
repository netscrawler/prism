package main

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/joho/godotenv"
)

// generateEnv создаёт файл окружения из переданных настроек приложения.
func generateEnv(v any, groupComment string) (string, error) {
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}

	if rv.Kind() != reflect.Struct {
		return "", errors.New("expected struct")
	}

	rt := rv.Type()

	var b strings.Builder

	if groupComment != "" {
		for line := range strings.SplitSeq(groupComment, "\n") {
			b.WriteString("# ")
			b.WriteString(line)
			b.WriteString("\n")
		}

		b.WriteString("\n")
	}

	for i := range rv.NumField() {
		field := rt.Field(i)
		fv := rv.Field(i)

		if field.PkgPath != "" {
			continue
		}

		envKey := field.Tag.Get("env")
		comment := field.Tag.Get("comment")

		if fv.Kind() == reflect.Struct {
			subEnv, err := generateEnv(fv.Interface(), comment)
			if err != nil {
				return "", err
			}

			b.WriteString(subEnv)
			b.WriteString("\n")

			continue
		}

		if envKey == "" {
			continue
		}

		if comment != "" {
			for line := range strings.SplitSeq(comment, "\n") {
				b.WriteString("# ")
				b.WriteString(line)
				b.WriteString("\n")
			}
		}

		var value string

		switch v := fv.Interface().(type) {
		case []string:
			value = strings.Join(v, ",")
		default:
			if fv.Kind() == reflect.String {
				value = fv.String() // secret.String маскируется при форматировании.
			} else {
				value = fmt.Sprint(v)
			}
		}

		line := envKey + "=" + value
		if strings.ContainsAny(value, " \t\n\r#$\"'") {
			quoted, err := godotenv.Marshal(map[string]string{envKey: value})
			if err != nil {
				return "", fmt.Errorf("encode %s", envKey)
			}

			line = quoted
		}

		// Парсер godotenv не всегда читает собственное экранирование без потерь.
		parsed, err := godotenv.Unmarshal(line)
		if err != nil || parsed[envKey] != value {
			return "", fmt.Errorf("cannot safely encode %s", envKey)
		}

		b.WriteString(line)
		b.WriteString("\n\n")
	}

	return b.String(), nil
}
