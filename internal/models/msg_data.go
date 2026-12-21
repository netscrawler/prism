package models

import (
	"bytes"

	"prism/internal/export/layout"

	"github.com/google/uuid"
)

// sendKind определяет способ доставки части отчёта.
type sendKind int

// Виды данных различают текст, файл и изображение.
const (
	// SendTextKind — обычный текст.
	SendTextKind sendKind = iota
	// sendImageKind — изображение.
	sendImageKind
	// sendFileKind — файл.
	sendFileKind
)

// Data содержит одну часть отчёта и её способ доставки.
type Data struct {
	// Data — байты содержимого.
	Data *bytes.Buffer
	// FileName — имя файла при доставке.
	FileName string

	// Type — способ доставки содержимого.
	Type sendKind
	// Format — формат артефакта.
	Format layout.Format
	// ScriptHashes разрешает встроенные скрипты при просмотре HTML.
	ScriptHashes []string `json:"-"`
	// RunID связывает артефакт графа с записью в журнале.
	RunID uuid.UUID `json:"-"`
	// ArtifactID identifies the published result used for delivery.
	ArtifactID uuid.UUID `json:"-"`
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

// Read читает содержимое части отчёта.
func (d Data) Read(p []byte) (n int, err error) {
	return d.Data.Read(p)
}

// Name возвращает имя файла части отчёта.
func (d Data) Name() string {
	return d.FileName
}
