package smtp

import (
	"bytes"
)

// Mail описывает письмо с адресатами, темой, текстом и вложениями.
type Mail struct {
	// Recipients задаёт основных адресатов письма.
	Recipients []string `json:"recipients"`
	// Copy задаёт адресатов копии письма.
	Copy []string `json:"copy"`

	// Subject задаёт тему письма.
	Subject string `json:"subject"`

	// MessageID задаёт идентификатор письма без угловых скобок.
	MessageID string `json:"-"`

	// Body содержит текст письма.
	Body string `json:"body"`

	// Attachments содержит файлы, вложенные в письмо.
	Attachments []Attachment
}

// Attachment описывает именованный файл, вложенный в письмо.
type Attachment struct {
	// File содержит данные вложения.
	File *bytes.Buffer
	// Name задаёт имя вложения.
	Name string
}
