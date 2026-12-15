package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAppendCtxKeepsSiblingFieldsIndependent(t *testing.T) {
	var out bytes.Buffer

	log := getLogger(
		"json",
		&out,
		nil,
	).WithGroup("fields").
		With("module", "source")
	attrs := make([]slog.Attr, 1, 4)

	attrs[0] = slog.Int64("run_id", 9)

	parent := context.WithValue(t.Context(), slogFields, attrs)
	left := AppendCtx(parent, slog.String("node_id", "left"))
	right := AppendCtx(parent, slog.String("node_id", "right"))

	log.InfoContext(left, "left node")
	log.InfoContext(right, "right node")

	for _, name := range []string{"left", "right"} {
		var line struct {
			Fields struct {
				RunID  int64  `json:"run_id"`
				NodeID string `json:"node_id"`
				Module string `json:"module"`
			} `json:"fields"`
		}

		record, err := out.ReadBytes('\n')
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(record, &line))
		require.EqualValues(t, 9, line.Fields.RunID)
		require.Equal(t, "source", line.Fields.Module)
		require.Equal(t, name, line.Fields.NodeID)
	}
}

func TestWithoutLogsSuppressesOnlyBoundOperation(t *testing.T) {
	var out bytes.Buffer

	log := getLogger(
		"json",
		&out,
		nil,
	).WithGroup("fields").
		With("module", "alert")
	ctx := t.Context()
	log.ErrorContext(WithoutLogs(ctx), "private recipient error")
	log.ErrorContext(ctx, "public error category")

	require.NotContains(t, out.String(), "private recipient error")
	require.Contains(t, out.String(), "public error category")
}

// TestSetup_ExcludeFields проверяет исключение настроенных атрибутов из записи журнала.
func TestSetup_ExcludeFields(t *testing.T) {
	tests := []struct {
		// name задаёт имя тестового случая.
		name string
		// config задаёт проверяемую конфигурацию.
		config LogConfig
		// expectedExcluded задаёт поля, которые должны отсутствовать в записи.
		expectedExcluded []string
	}{
		{
			name: "default should have all fields",
			config: LogConfig{
				Level:  "debug",
				Format: "text",
				Output: []string{"stdout"},
			},
			expectedExcluded: nil,
		},
		{
			name: "exclude time",
			config: LogConfig{
				Level:   "debug",
				Format:  "text",
				Output:  []string{"stdout"},
				Exclude: []string{"time"},
			},
			expectedExcluded: []string{"time"},
		},
		{
			name: "exclude level and msg",
			config: LogConfig{
				Level:   "debug",
				Format:  "text",
				Output:  []string{"stdout"},
				Exclude: []string{"level", "msg"},
			},
			expectedExcluded: []string{"level", "msg"},
		},
		{
			name: "json format: exclude time",
			config: LogConfig{
				Level:   "debug",
				Format:  "json",
				Output:  []string{"stdout"},
				Exclude: []string{"time"},
			},
			expectedExcluded: []string{"time"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			opts := getOpts(tt.config)

			log := getLogger(tt.config.Format, &buf, opts)
			log.Info("test message")

			output := buf.String()

			for _, field := range []string{"time", "level", "msg"} {
				excluded := slices.Contains(tt.expectedExcluded, field)

				var found bool

				if tt.config.Format == "json" {
					found = strings.Contains(output, "\""+field+"\":")
				} else {
					found = strings.Contains(output, field+"=")
				}

				if excluded && found {
					t.Errorf(
						"field %s should be excluded but found in output: %s",
						field,
						output,
					)
				}

				if !excluded && !found {
					t.Errorf(
						"field %s should be present but not found in output: %s",
						field,
						output,
					)
				}
			}
		})
	}
}
