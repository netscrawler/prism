(links) => {
    'use strict';

    function anchor(url, label, style) {
        const link = document.createElement('a');
        link.href = url;
        link.setAttribute('aria-label', label || url);
        link.style.cssText = style;
        return link;
    }

    function pointLink(canvas, url, position) {
        if (!url || !position) return;
        const [x, y] = position;
        if (!Number.isFinite(x) || !Number.isFinite(y) ||
            x < 0 || y < 0 || x > canvas.clientWidth || y > canvas.clientHeight) return;

        canvas.append(anchor(url, '', `position:absolute;left:${x}px;top:${y}px;width:8px;
            height:8px;transform:translate(-50%,-50%);`));
    }

    function graphicCenter(graphic) {
        if (!graphic || graphic.ignore || graphic.invisible) return;
        const bounds = graphic.getBoundingRect().clone();
        bounds.applyTransform(graphic.getComputedTransform());
        return [bounds.x + bounds.width / 2, bounds.y + bounds.height / 2];
    }

    function chartPoint(chart, series, data, index) {
        const layout = data.getItemLayout(index);
        if (series.subType === 'pie' && layout) {
            const angle = (layout.startAngle + layout.endAngle) / 2;
            const radius = (layout.r + layout.r0) / 2;
            return [layout.cx + radius * Math.cos(angle), layout.cy + radius * Math.sin(angle)];
        }

        const graphic = graphicCenter(data.getItemGraphicEl(index));
        if (graphic) return graphic;

        // Ряд без символов сохраняет координаты данных, даже если у точки нет SVG-элемента.
        const raw = data.getRawDataItem(index);
        const encode = series.option.encode;
        if (Array.isArray(raw) && encode?.x != null && encode?.y != null) {
            const x = raw[encode.x];
            const y = raw[encode.y];
            if (x != null && y != null) return chart.convertToPixel({ seriesIndex: series.seriesIndex }, [x, y]);
        }
    }

    function chartLinks(canvas, urls) {
        const chart = window.echarts?.getInstanceByDom(canvas);
        if (!chart) return;
        canvas.style.position = 'relative';

        chart.getModel().eachSeries((series) => {
            if (series.subType === 'radar') {
                const values = series.option.data[0]?.value;
                series.option.row_indices?.forEach((row, axis) => {
                    if (values?.[axis] != null) {
                        pointLink(canvas, urls[row], series.coordinateSystem.dataToPoint(values[axis], axis));
                    }
                });
                return;
            }

            const data = series.getData(series.subType === 'sankey' ? 'edge' : undefined);
            for (let index = 0; index < data.count(); index++) {
                const row = data.getRawDataItem(index)?.row_index ??
                    series.option.row_indices?.[data.getRawIndex(index)];
                if (Number.isSafeInteger(row) && urls[row]) {
                    pointLink(canvas, urls[row], chartPoint(chart, series, data, index));
                }
            }
        });
    }

    for (const block of document.querySelectorAll('article.page [data-block-id]')) {
        const id = block.dataset.blockId;
        if (!Object.hasOwn(links, id)) continue;
        const urls = links[id];

        for (const row of block.querySelectorAll('tr[data-row-index]')) {
            const url = urls[Number(row.dataset.rowIndex)];
            if (!url) continue;

            for (const cell of row.cells) {
                cell.append(anchor(url, cell.textContent, 'position:absolute;inset:0;'));
            }
        }

        const canvas = block.querySelector('[data-chart-canvas]');
        if (canvas) chartLinks(canvas, urls);
    }
}
