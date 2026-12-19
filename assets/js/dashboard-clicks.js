(() => {
    'use strict';

    if (window.parent === window) return;

    const clickable = '[data-clickable][data-block-id]';

    for (const row of document.querySelectorAll('.report-table tr[data-row-index]')) {
        const button = document.createElement('button');
        button.type = 'button';
        button.setAttribute('aria-label', [
            'Выбрать строку ' + (Number(row.dataset.rowIndex) + 1),
            ...Array.from(row.cells, cell => cell.textContent.trim()).filter(Boolean),
        ].join(', '));
        row.cells[0].append(button);
    }

    function sendClick(block, rowIndex) {
        if (Number.isSafeInteger(rowIndex) && rowIndex >= 0) {
            window.parent.postMessage({
                type: 'on_click',
                block_id: block.dataset.blockId,
                row_index: rowIndex,
            }, '*');
        }
    }

    document.addEventListener('click', (event) => {
        if (!(event.target instanceof Element)) return;
        const row = event.target.closest('tr[data-row-index]');
        const block = row?.closest(clickable);
        if (block) sendClick(block, Number(row.dataset.rowIndex));
    });

    function radarRow(series, { value, event }) {
        // ECharts сообщает индекс контура, общий для всех его вершин.
        if (!Array.isArray(value) || !event) return;
        let closest;
        let distance = 8;
        for (const [axis, measure] of value.entries()) {
            if (measure == null) continue;
            const [x, y] = series.coordinateSystem.dataToPoint(measure, axis);
            const candidate = Math.hypot(x - event.offsetX, y - event.offsetY);
            if (candidate < distance) {
                closest = series.option.row_indices[axis];
                distance = candidate;
            } else if (candidate === distance) {
                closest = undefined;
            }
        }
        return closest;
    }

    function bindChart(canvas) {
        const chart = window.echarts?.getInstanceByDom(canvas);
        if (!chart) return false;

        const block = canvas.closest(clickable);
        chart.on('click', 'series', (point) => {
            let rowIndex = point.data?.row_index;
            if (rowIndex == null) {
                const series = chart.getModel().getSeriesByIndex(point.seriesIndex);
                if (!series?.option.row_indices) return;
                rowIndex = series.subType === 'radar'
                    ? radarRow(series, point)
                    : series.option.row_indices[point.dataIndex];
            }
            sendClick(block, rowIndex);
        });
        return true;
    }

    const observer = new ResizeObserver((entries) => {
        for (const { target } of entries) {
            if (bindChart(target)) observer.unobserve(target);
        }
    });
    for (const canvas of document.querySelectorAll(`${clickable} [data-chart-canvas]`)) {
        if (!bindChart(canvas)) observer.observe(canvas);
    }
})();
