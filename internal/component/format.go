package component

import (
	"regexp"
	"strconv"
	"strings"
)

// Пробел после % означает обычный текст, например «100% done».
var printfToken = regexp.MustCompile(
	`%%|%[-+0#]*(\d*)(?:\.(\d*))?[sdiufFgGeExXocb]|%`,
)

// PrintfPattern проверяет шаблон для одного поля и экранирует буквальные проценты.
func PrintfPattern(pattern string) (string, bool) {
	if len(pattern) > 4096 || strings.ContainsRune(pattern, 0) {
		return "", false
	}

	var result strings.Builder

	used := false

	for {
		before, _, found := strings.Cut(pattern, "%")
		result.WriteString(before)

		if !found {
			return result.String(), true
		}

		pattern = pattern[len(before):]

		token := printfToken.FindStringSubmatch(pattern)

		pattern = pattern[len(token[0]):]

		if token[0] == "%" || token[0] == "%%" {
			result.WriteString("%%")

			continue
		}

		if used {
			return "", false
		}

		used = true

		for _, digits := range token[1:] {
			if digits == "" {
				continue
			}

			n, err := strconv.Atoi(digits)
			if err != nil || n > 1024 {
				return "", false
			}
		}

		result.WriteString(token[0])
	}
}

// ParseColumnNames разбирает список через запятую и сохраняет позиции, включая пустые имена для проверки.
func ParseColumnNames(raw string) []string {
	names := strings.Split(raw, ",")
	for i, name := range names {
		names[i] = strings.TrimSpace(name)
	}

	return names
}

// ParseRegexReplacement считает байты текста и повторы ссылок на совпадение (0) и группы (1–9).
func ParseRegexReplacement(
	raw string,
) (literalBytes int, groups [10]int, ok bool) {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			literalBytes++

			continue
		}

		i++
		switch {
		case i == len(raw):
			return 0, groups, false
		case raw[i] == '\\':
			literalBytes++
		case raw[i] >= '0' && raw[i] <= '9':
			groups[raw[i]-'0']++
		default:
			return 0, groups, false
		}
	}

	return literalBytes, groups, true
}
