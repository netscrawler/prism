package prometheus

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// placeholder находит именованные параметры вида ${name} в PromQL-запросе.
var placeholder = regexp.MustCompile(`\$\{(\w+)\}`)

// buildRequest подставляет ${name} в PromQL и выбирает instant/range по params.
func buildRequest(
	query string,
	params map[string]string,
) (string, url.Values, error) {
	var missing string

	q := placeholder.ReplaceAllStringFunc(query, func(m string) string {
		name := placeholder.FindStringSubmatch(m)[1]

		v, ok := params[name]
		if !ok && missing == "" {
			missing = name
		}

		return v
	})

	if missing != "" {
		return "", nil, fmt.Errorf("no value in params for ${%s}", missing)
	}

	vals := url.Values{"query": {q}}

	var absent []string

	for _, k := range []string{"start", "end", "step"} {
		if v, ok := params[k]; ok {
			vals.Set(k, v)
		} else {
			absent = append(absent, k)
		}
	}

	switch len(absent) {
	case 0:
		return "/api/v1/query_range", vals, nil
	case 3:
		if t, ok := params["time"]; ok {
			vals.Set("time", t)
		}

		return "/api/v1/query", vals, nil

	default:
		return "", nil, fmt.Errorf(
			"incomplete range query, missing: %s",
			strings.Join(absent, ", "),
		)
	}
}

// ValidQuery проверяет подстановки и взаимоисключающие параметры времени.
func ValidQuery(query string, params map[string]string) bool {
	_, values, err := buildRequest(query, params)
	if err != nil || strings.TrimSpace(values.Get("query")) == "" {
		return false
	}

	for _, key := range []string{"time", "start", "end", "step"} {
		if v, ok := params[key]; ok && strings.TrimSpace(v) == "" {
			return false
		}
	}

	return params["time"] == "" || params["start"] == ""
}
