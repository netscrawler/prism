package text

import (
	"bytes"
	"html/template"
	"maps"

	"github.com/Masterminds/sprig/v3"
)

// ParseTemplate компилирует редактируемый в ЛК шаблон с функциями обработки данных отчёта.
func ParseTemplate(templ string) (*template.Template, error) {
	funcs := sprig.TxtFuncMap()
	// Шаблоны ЛК получают данные отчёта без доступа к окружению и сети процесса.
	delete(funcs, "env")
	delete(funcs, "expandenv")
	delete(funcs, "getHostByName")

	return parseTemplate(templ, funcs)
}

func parseTemplate(
	templ string,
	funcs template.FuncMap,
) (*template.Template, error) {
	maps.Copy(funcs, FuncMap)

	return template.New("text_templ").Funcs(funcs).Parse(templ)
}

// ExecuteTemplate выполняет текстовый шаблон с функциями обработки данных отчёта.
func ExecuteTemplate(templ string, data ...any) (string, error) {
	t, err := parseTemplate(templ, sprig.TxtFuncMap())
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer

	if executeErr := t.Execute(&buf, data); executeErr != nil {
		return "", executeErr
	}

	return buf.String(), nil
}
