package artifact

import (
	"fmt"
	"path"
	"strings"

	"prism/internal/export/layout"
	"prism/internal/pipeline"
)

func downloadNames(files []pipeline.Artifact) []string {
	names := make([]string, len(files))
	used := make(map[string]int, len(files))
	// Сначала резервируем все исходные имена, включая совпадающие с будущими префиксами.
	for i, file := range files {
		if file.Format == TableFormat {
			names[i] = file.Name

			continue
		}

		name := path.Base(strings.ReplaceAll(file.Name, `\`, "/"))
		ext := path.Ext(name)
		base := strings.TrimRight(strings.TrimSuffix(name, ext), ".")

		name = layout.CleanFileName(base+ext, "report")

		names[i] = strings.Map(func(r rune) rune {
			if strings.ContainsRune(`<>:"|?*`, r) {
				return '_'
			}

			return r
		}, name)
		used[strings.ToLower(names[i])]++
	}

	for i, name := range names {
		if files[i].Format == TableFormat || used[strings.ToLower(name)] == 1 {
			continue
		}

		node := files[i].NodeID
		candidate := node + "-" + name

		for n := 2; used[strings.ToLower(candidate)] != 0; n++ {
			candidate = fmt.Sprintf("%s-%d-%s", node, n, name)
		}

		names[i] = candidate
		used[strings.ToLower(candidate)] = 1
	}

	return names
}
