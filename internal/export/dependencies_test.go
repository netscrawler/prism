package export

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExportProductionAvoidsLegacyRenderer(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(
		t.Context(),
		"go",
		"list",
		"-deps",
		"-tags",
		"chromium",
		"./...",
	)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "go list: %s", output)

	for dependency := range strings.FieldsSeq(string(output)) {
		for _, forbidden := range []string{
			"github.com/SebastiaanKlippert/go-wkhtmltopdf",
			"support_bot/internal/exporter",
		} {
			if dependency == forbidden ||
				strings.HasPrefix(dependency, forbidden+"/") {
				t.Errorf("запрещённая зависимость экспорта: %s", dependency)
			}
		}
	}
}
