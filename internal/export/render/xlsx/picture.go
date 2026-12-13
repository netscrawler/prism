package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"

	"support_bot/internal/export/document"

	"github.com/xuri/excelize/v2"
)

func (w *reportWriter) writeChartPicture(
	block document.Block,
	row int,
	span columnSpan,
) error {
	image := w.chartImages[block.ID]
	if len(image) == 0 {
		return errors.New("xlsx chart image is missing")
	}

	config, err := png.DecodeConfig(bytes.NewReader(image))
	if err != nil {
		return fmt.Errorf("decode xlsx chart image size: %w", err)
	}

	anchor, size, err := chartPlacement(row, span, w.grid, block.Chart.Height)
	if err != nil {
		return err
	}

	scale := min(
		float64(size.Width)/float64(config.Width),
		float64(size.Height)/float64(config.Height),
	)

	return w.book.AddPictureFromBytes(w.sheet, anchor, &excelize.Picture{
		Extension: ".png",
		File:      image,
		Format: &excelize.GraphicOptions{
			ScaleX:  scale,
			ScaleY:  scale,
			AltText: block.Title,
		},
	})
}
