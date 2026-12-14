package cli

import (
	"bytes"
	"strings"
	"testing"

	"support_bot/internal/dsl"
	"support_bot/internal/models"

	"github.com/stretchr/testify/require"
)

func TestCtlExampleAndExportValidateAsDSL2(t *testing.T) {
	t.Parallel()

	_, err := readReportDSL(t.Context(), []byte(dslExample))
	require.NoError(t, err)

	raw := strings.TrimSpace(dslExample)

	const xui = `{ "z": [1,   2], "a" : {"x":true} }`

	raw = strings.TrimSuffix(raw, "}") +
		`,"x-ui":` + xui + `,"recipients":[{"name":"finance","type":"email","email":{"dest":["finance@example.test"],"subject":"Orders"}}]}`

	parsed, err := readReportDSL(t.Context(), []byte(raw))
	require.NoError(t, err)

	canonical, err := dsl.Parse(parsed.raw)
	require.NoError(t, err)
	require.Equal(t, []string{"finance"}, canonical.Recipients)
	require.True(t, bytes.Equal([]byte(xui), canonical.XUI))

	data, err := exportReportDSL(
		models.Report{DSL: parsed.raw, Recipients: parsed.recipients},
	)
	require.NoError(t, err)
	require.True(t, bytes.Contains(data, []byte(xui)))

	reimported, err := readReportDSL(t.Context(), data)
	require.NoError(t, err)
	require.Equal(t, parsed.recipients, reimported.recipients)
}

func TestCtlRejectsV1AndDuplicateKeysBeforeNormalizingDSL(t *testing.T) {
	t.Parallel()

	_, err := readReportDSL(
		t.Context(),
		[]byte(`{"name":"legacy","queries":[]}`),
	)
	require.ErrorContains(t, err, "schema_version")

	duplicate := strings.Replace(
		dslExample,
		`"schema_version": 2`,
		`"schema_version": 2, "schema_version": 2`,
		1,
	)

	_, err = readReportDSL(t.Context(), []byte(duplicate))
	require.ErrorContains(t, err, "duplicate")
}

func TestCtlApplyRequiresDefaultsForCron(t *testing.T) {
	t.Parallel()

	const crons = `,"crons":[{"name":"daily","cron":"0 9 * * *"}]`

	base := strings.TrimSuffix(strings.TrimSpace(dslExample), "}") +
		`,"parameters":[{"name":"region","type":"string","required":true`

	_, err := readReportDSL(t.Context(), []byte(base+`}]`+crons+`}`))

	var issue dsl.FieldError

	require.ErrorAs(t, err, &issue)
	require.Equal(t, "param_missing", issue.Code)
	require.Equal(t, "/params/region", issue.Path)

	_, err = readReportDSL(t.Context(), []byte(base+`}]}`))
	require.NoError(t, err)

	_, err = readReportDSL(
		t.Context(),
		[]byte(base+`,"default":"msk"}]`+crons+`}`),
	)
	require.NoError(t, err)
}
