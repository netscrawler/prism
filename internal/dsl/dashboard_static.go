package dsl

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

const (
	staticImage = "image"
	staticLink  = "link"
)

// DashboardStatic хранит содержимое панели, независимое от таблиц.
type DashboardStatic struct {
	Kind    string `json:"kind"`
	Content string `json:"content,omitempty"`
	Label   string `json:"label,omitempty"`
}

func (p DashboardPanel) checkStatic(issues []FieldError) []FieldError {
	if p.Source != nil || p.Visualization != nil {
		return addIssue(
			issues,
			"/static",
			"invalid_schema",
			"Статическая панель несовместима с источником и визуализацией.",
		)
	}

	s := p.Static
	if s.Kind == staticImage || s.Kind == staticLink {
		if strings.TrimSpace(s.Label) == "" {
			return addIssue(
				issues,
				"/static/label",
				"required_field",
				"Введите подпись.",
			)
		}
	} else if s.Label != "" {
		return addIssue(
			issues,
			"/static/label",
			"invalid_schema",
			"Этому виду панели не нужна подпись.",
		)
	}

	var message string

	switch s.Kind {
	case "divider":
		if s.Content != "" {
			message = "Разделителю не нужно содержимое."
		}

	case staticImage:
		if !validDashboardPNG(s.Content) {
			message = "Выберите PNG до 1 МиБ и до 2048 пикселей по каждой стороне."
		}

	case staticLink:
		if !validDashboardLink(s.Content) {
			message = "Укажите абсолютный HTTP(S) URL без учётных данных."
		}

	default:
		if strings.TrimSpace(s.Content) == "" {
			message = "Введите текст панели."
		}
	}

	if message != "" {
		return addIssue(issues, "/static/content", "invalid_schema", message)
	}

	return issues
}

func validDashboardPNG(content string) bool {
	const maxBytes = 1 << 20

	encoded, ok := strings.CutPrefix(content, "data:image/png;base64,")

	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(maxBytes) ||
		strings.ContainsAny(encoded, "\r\n") {
		return false
	}

	data, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(data) > maxBytes {
		return false
	}

	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width > 2048 || config.Height > 2048 {
		return false
	}

	reader := bytes.NewReader(data)

	_, err = png.Decode(reader)

	return err == nil && reader.Len() == 0
}

func validDashboardLink(content string) bool {
	u, err := url.Parse(content)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") ||
		u.Hostname() == "" ||
		u.User != nil {
		return false
	}

	if port := u.Port(); port != "" {
		if _, err = strconv.ParseUint(port, 10, 16); err != nil {
			return false
		}
	}

	return !strings.Contains(content, `\`) &&
		strings.IndexFunc(content, unicode.IsSpace) < 0
}
