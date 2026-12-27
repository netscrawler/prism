package artifact

import (
	"testing"

	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestDownloadNames(t *testing.T) {
	files := []pipeline.Artifact{
		{NodeID: "preview", Name: "preview.json"},
		{NodeID: "out", Name: "Orders..html"},
		{NodeID: "plain", Name: "Отчёт"},
		{NodeID: "short", Name: "../Orders_p01.png"},
		{NodeID: "long", Name: "Orders_p01.png"},
		{NodeID: "third", Name: "short-Orders_p01.png"},
		{NodeID: "short", Name: "Orders_p02.png"},
		{NodeID: "short", Name: "Заказы\r\n?.csv"},
		{NodeID: "long", Name: "Заказы_.csv"},
	}
	require.Equal(t, []string{
		"preview.json", "Orders.html", "Отчёт",
		"short-2-Orders_p01.png", "long-Orders_p01.png", "short-Orders_p01.png",
		"Orders_p02.png", "short-Заказы_.csv", "long-Заказы_.csv",
	}, downloadNames(files))
}
