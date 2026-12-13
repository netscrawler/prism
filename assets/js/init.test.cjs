const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { join } = require('node:path');
const { test } = require('node:test');
const { runInNewContext } = require('node:vm');

const source = readFileSync(join(__dirname, 'init.js'), 'utf8');

function render(options, widths = options.map(() => 600)) {
    const body = { dataset: {} };
    const callbacks = {};
    const charts = [];
    const canvases = widths.map((clientWidth) => ({ clientWidth, clientHeight: 300 }));
    const blocks = options.map((option, index) => ({
        querySelector(selector) {
            return selector === '[data-chart-canvas]'
                ? canvases[index]
                : { textContent: JSON.stringify(option) };
        },
    }));

    runInNewContext(source, {
        document: {
            querySelectorAll: () => blocks,
            addEventListener(event, callback) { callbacks[event] = callback; },
            body,
        },
        ResizeObserver: class {
            constructor(callback) { callbacks.resize = callback; }
            observe() {}
        },
        echarts: {
            graphic: { clipRectByRect: (shape) => shape },
            init(canvas, theme, option) {
                const chart = {
                    renderer: option.renderer,
                    resize({ width }) { this.width = width; },
                    on(event, callback) { this[event] = callback; },
                    setOption(config) { this.option = config; },
                };
                charts.push(chart);
                return chart;
            },
        },
    });
    return { body, charts, canvases, callbacks };
}

test('formats chart labels and tooltip values with the report number patterns', () => {
    const percent = { code: '#,##0" "%', null_text: '—' };
    const { charts: [{ option, renderer }] } = render([{
        fmt: { time_zone: 'Europe/Moscow' },
        tooltip: { renderMode: 'html' },
        xAxis: { fmt: { code: '[$-419]dd.mm.yyyy hh:mm' } },
        yAxis: { fmt: percent },
        series: [
            { type: 'bar', fmt: percent, encode: { tooltip: [1] } },
            { type: 'gauge', fmt: { code: '"Доля: "#,##0" "%' } },
            { type: 'scatter', fmt: [null, { code: '#,##0.000000000' }] },
            { type: 'line', fmt: { code: '#,##0.0," "%" роста"' } },
            { type: 'line', fmt: { code: '[h]:mm:ss' } },
            { type: 'pie', fmt: percent },
        ],
    }]);

    assert.equal(renderer, 'svg');
    assert.equal(option.animation, false);
    assert.equal(option.tooltip.renderMode, 'richText');
    assert.equal(option.yAxis.axisLabel.formatter(0.25), '25 %');
    assert.equal(option.yAxis.axisPointer.label.formatter({ value: 0.25 }), '25 %');
    assert.equal(option.series[0].tooltip.valueFormatter(null), '—');
    assert.equal(option.series[0].label.formatter({ value: [99, 0.25] }), '25 %');
    assert.equal(option.series[1].detail.formatter(-0.125), '-Доля: 13 %');
    assert.equal(option.series[2].tooltip.valueFormatter(['x', 1234567.890123456]).join(' '), 'x 1\u00a0234\u00a0567,890123450');
    assert.equal(option.series[3].tooltip.valueFormatter(125), '12,5 % роста');
    assert.equal(option.series[4].tooltip.valueFormatter(176462500000000), '49:01:03');
    assert.equal(option.series[5].label.formatter({ name: 'План', value: 0.25 }), 'План: 25 %');
    assert.equal(option.xAxis.axisLabel.formatter(Date.UTC(2026, 0, 1, 21, 30)), '02.01.2026 00:30');
});

test('handles fixed time zones and installs system chart geometry', () => {
    const { charts: [{ option }] } = render([{
        fmt: { time_zone: 'report', time_offset_seconds: 7200 },
        xAxis: { fmt: { code: '[$-419]dd.mm.yyyy hh:mm' } },
        series: [
            { type: 'scatter', bubble_size_max: 100 },
            { type: 'custom', heatmap_cell_ms: 86400000 },
            { type: 'sankey', tooltip: {}, fmt: { code: '#,##0" "%' } },
        ],
    }]);

    assert.equal(option.xAxis.axisLabel.formatter(Date.UTC(2026, 0, 1, 21, 30)), '01.01.2026 23:30');
    assert(option.series[0].symbolSize([0, 0, 25]) < option.series[0].symbolSize([0, 0, 100]));
    const rectangle = option.series[1].renderItem({ coordSys: {} }, {
        value: (index) => [1700000000000, 1][index],
        coord: () => [60, 80],
        size: ([interval, bands]) => interval === 86400000 && bands === 1 ? [40, 20] : [0, 0],
        visual: () => 'blue',
    });
    assert.equal(JSON.stringify(rectangle), JSON.stringify({
        type: 'rect', shape: { x: 40, y: 70, width: 40, height: 20 }, style: { fill: 'blue' },
    }));
    assert.equal(option.series[2].tooltip.formatter({
        dataType: 'edge', data: { source_name: 'Первый', target_name: 'Второй' }, value: 0.25,
    }), 'Первый → Второй\n25 %');
});

test('reports readiness when visible charts finish and resizes newly visible tabs', () => {
    const { body, charts, canvases, callbacks } = render([{ series: [] }, { series: [] }], [600, 0]);
    assert.equal(charts.length, 1);
    assert.equal(body.dataset.chartsReady, undefined);
    charts[0].finished();
    assert.equal(body.dataset.chartsReady, '1');

    canvases[0].clientWidth = 0;
    canvases[1].clientWidth = 600;
    callbacks.change();
    assert.equal(charts.length, 2);
    assert.equal(body.dataset.chartsReady, undefined);
    charts[1].finished();
    assert.equal(body.dataset.chartsReady, '1');

    canvases[1].clientWidth = 400;
    callbacks.resize();
    assert.equal(charts[1].width, 400);
    assert.equal(body.dataset.chartsReady, undefined);
    charts[1].finished();
    assert.equal(body.dataset.chartsReady, '1');
});
