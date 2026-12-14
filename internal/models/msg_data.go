package models

import (
	"bytes"

	"support_bot/internal/export/layout"
	"support_bot/internal/pkg/text"
)

// sendKind определяет способ доставки части отчёта.
type sendKind int

// Виды данных различают текст, форматированный текст, файл и изображение.
const (
	// SendTextKind — обычный текст.
	SendTextKind sendKind = iota
	// sendImageKind — изображение.
	sendImageKind
	// sendFileKind — файл.
	sendFileKind
	// SendRichTextKind — форматированный текст.
	SendRichTextKind
)

// Data содержит одну часть отчёта и её способ доставки.
type Data struct {
	// Data — байты содержимого.
	Data *bytes.Buffer
	// FileName — имя файла при доставке.
	FileName string

	// Type — способ доставки содержимого.
	Type sendKind
	// Format — формат артефакта v2. Для данных v1 поле пустое.
	Format layout.Format
	// RunID связывает артефакт графа с записью в журнале.
	RunID int64 `json:"-"`
}

// NewArtifactData превращает готовый артефакт в часть отчёта, сохраняя исходное имя.
func NewArtifactData(format layout.Format, name string, content []byte) Data {
	var kind sendKind

	switch format {
	case layout.FormatText:
		kind = SendTextKind
	case layout.FormatPNG:
		kind = sendImageKind
	default:
		kind = sendFileKind
	}

	return Data{
		Data:     bytes.NewBuffer(content),
		FileName: name,
		Type:     kind,
		Format:   format,
	}
}

// NewTextData создаёт обычную или форматированную текстовую часть отчёта.
func NewTextData(buf *bytes.Buffer, eType string) Data {
	if eType == "rich_text" {
		return Data{
			Data: buf,
			Type: SendRichTextKind,
		}
	}

	return Data{
		Data: buf,
		Type: SendTextKind,
	}
}

// NewImageData создаёт изображение и вычисляет его имя из шаблона.
func NewImageData(image *bytes.Buffer, name string) (Data, error) {
	n, err := text.ExecuteTemplate(name, nil)
	if err != nil {
		return Data{}, err
	}

	return Data{
		Data:     image,
		FileName: n,
		Type:     sendImageKind,
	}, nil
}

// NewFileData создаёт файл и вычисляет его имя из шаблона.
func NewFileData(file *bytes.Buffer, name string) (Data, error) {
	n, err := text.ExecuteTemplate(name, nil)
	if err != nil {
		return Data{}, err
	}

	return Data{
		Data:     file,
		FileName: n,
		Type:     sendFileKind,
	}, nil
}

// Read читает содержимое части отчёта.
func (d Data) Read(p []byte) (n int, err error) {
	return d.Data.Read(p)
}

// Name возвращает имя файла части отчёта.
func (d Data) Name() string {
	return d.FileName
}
