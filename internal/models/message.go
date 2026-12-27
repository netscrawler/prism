package models

import "prism/internal/export/layout"

// Message объединяет содержимое отчёта и адресатов доставки.
type Message struct {
	// PersonalEmail обозначает личное письмо автору без шаблона рассылки.
	PersonalEmail bool
	// AuthorChatID задан только для личной выдачи автору запуска через Telegram.
	AuthorChatID *int64
	// ReportName — системное имя отчёта.
	ReportName string

	// Meta — дополнительные сведения о сообщении.
	Meta map[string]any

	// Recipients — адресаты отчёта.
	Recipients []Recipient

	// Text — обычные текстовые части.
	Text []Data
	// Files — файлы, прикладываемые к сообщению.
	Files []Data
	// Images — изображения, прикладываемые к сообщению.
	Images []Data
}

// NewMessage распределяет данные отчёта по видам вложений и добавляет адресатов.
func NewMessage(
	rName string,
	data []Data,
	additionalInfo map[string]any,
	rcpts ...Recipient,
) *Message {
	var txt, fl, imgs []Data

	// Каждый вид данных доставляется своим способом, поэтому сохраняем отдельные списки.
	for _, d := range data {
		if d.Format == layout.FormatHTML {
			continue
		}

		switch d.Type {
		case SendTextKind:
			txt = append(txt, d)
		case sendFileKind:
			fl = append(fl, d)
		case sendImageKind:
			imgs = append(imgs, d)
		default:
		}
	}

	return &Message{
		ReportName: rName,
		Recipients: rcpts,
		Text:       txt,
		Files:      fl,
		Images:     imgs,
		Meta:       additionalInfo,
	}
}
