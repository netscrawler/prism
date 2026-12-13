package xlsx

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

func uniqueSheetName(title, fallback string, used []string) string {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(":\\/?*[]", r) {
			return '_'
		}

		return r
	}, title))

	name = strings.Trim(name, "' ")

	if name == "" {
		name = fallback
	}

	for i := 1; ; i++ {
		suffix := ""
		if i > 1 {
			suffix = "_" + strconv.Itoa(i)
		}

		prefix := trimUTF16(name, excelize.MaxSheetNameLength-len(suffix))
		candidate := strings.TrimRight(prefix, "' ") + suffix

		if !sheetNameExists(used, candidate) {
			return candidate
		}
	}
}

func trimUTF16(name string, limit int) string {
	for offset, character := range name {
		limit -= utf16.RuneLen(character)
		if limit < 0 {
			return name[:offset]
		}
	}

	return name
}

func sheetNameExists(names []string, name string) bool {
	for _, existing := range names {
		if strings.EqualFold(name, existing) {
			return true
		}
	}

	return false
}

func addReportSheet(
	book *excelize.File,
	title string,
	index int,
) (string, error) {
	used := book.GetSheetList()
	if index == 0 {
		sheet := uniqueSheetName(title, reportSheet, used[1:])

		return sheet, book.SetSheetName(used[0], sheet)
	}

	sheet := uniqueSheetName(title, reportSheet, used)
	_, err := book.NewSheet(sheet)

	return sheet, err
}
