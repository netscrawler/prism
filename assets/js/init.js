(() => {
    'use strict';

    const pad = (value) => String(value).padStart(2, '0');

    function excelPattern(code) {
        let prefix = '';
        let mask = '';
        let suffix = '';
        let percent = false;

        for (const [part, quoted, escaped] of code.matchAll(/"([^"]*)"|\\(.)|%|[^"\\%]+/gsu)) {
            if (part === '%') {
                percent = true;
                suffix += '%';
            } else if (quoted === undefined && escaped === undefined) {
                mask += part;
            } else if (mask === '') {
                prefix += quoted ?? escaped;
            } else {
                suffix += quoted ?? escaped;
            }
        }

        return { prefix, mask, suffix, percent };
    }

    function numberFormatter(mask, percent) {
        const [digits, scaling] = mask.match(/^(#,##0(?:\.0+)?)(,*)$/).slice(1);
        const decimals = (digits.split('.')[1] || '').length;
        const shift = (percent ? 2 : 0) - 3 * scaling.length;

        return (value) => {
            const [coefficient, exponent = '0'] = String(Math.abs(value)).split('e');
            const [integer, fractional = ''] = coefficient.split('.');
            let significant = (integer + fractional).replace(/^0+/, '') || '0';
            let power = Number(exponent) - fractional.length + shift + decimals;

            // Excel отбрасывает цифры после пятнадцатой до масштабирования и округления.
            if (significant.length > 15) {
                power += significant.length - 15;
                significant = significant.slice(0, 15);
            }

            let units = BigInt(significant);
            if (power < 0) {
                const divisor = 10n ** BigInt(-power);
                units = (units + divisor / 2n) / divisor;
            } else {
                units *= 10n ** BigInt(power);
            }

            const text = String(units).padStart(decimals + 1, '0');
            const boundary = text.length - decimals;
            const grouped = text.slice(0, boundary).replace(/\B(?=(\d{3})+(?!\d))/g, '\u00a0');
            return decimals ? `${grouped},${text.slice(boundary)}` : grouped;
        };
    }

    function calendarFormatter(mask, { time_zone: timeZone = 'Europe/Moscow', time_offset_seconds: offset = 0 }) {
        const calendarOptions = {
            calendar: 'gregory',
            year: 'numeric',
            month: '2-digit',
            day: '2-digit',
            hour: '2-digit',
            minute: '2-digit',
            hourCycle: 'h23',
        };
        let calendar;
        let shift = 0;
        try {
            calendar = new Intl.DateTimeFormat('en-GB', { ...calendarOptions, timeZone });
        } catch (error) {
            if (!(error instanceof RangeError)) throw error;

            calendar = new Intl.DateTimeFormat('en-GB', { ...calendarOptions, timeZone: 'UTC' });
            shift = offset * 1000;
        }
        const monthNames = new Intl.DateTimeFormat('ru', { month: 'long', timeZone: 'UTC' });
        const dayAndMonth = new Intl.DateTimeFormat('ru', { day: 'numeric', month: 'long', timeZone: 'UTC' });

        return (value) => {
            const local = typeof value === 'string' &&
                value.match(/^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2})(?::\d{2})?)?$/);
            const instant = typeof value === 'number' ? value : Date.parse(value);
            if (!Number.isFinite(instant)) return null;

            let year, month, day, hour, minute;
            if (local) {
                [, year, month, day, hour = '00', minute = '00'] = local;
            } else {
                ({ year, month, day, hour, minute } = Object.fromEntries(
                    calendar.formatToParts(instant + shift).map(({ type, value }) => [type, value]),
                ));
            }

            year = year.padStart(4, '0');
            const date = `${day}.${month}.${year}`;
            const time = `${hour}:${minute}`;
            switch (mask) {
                case 'dd.mm.yyyy': return date;
                case 'dd.mm.yyyy hh:mm': return `${date} ${time}`;
                case 'hh:mm': return time;
                case 'd mmmm yyyy': return `${dayAndMonth.format(Date.UTC(2000, Number(month) - 1, Number(day)))} ${year}`;
                case 'mmmm yyyy': {
                    const name = monthNames.format(Date.UTC(2000, Number(month) - 1, 1));
                    return `${name[0].toLocaleUpperCase('ru')}${name.slice(1)} ${year}`;
                }
                default: return null;
            }
        };
    }

    function valueFormatter(spec, clock) {
        const { prefix, mask, suffix, percent } = excelPattern(spec?.code || '');
        const wrap = (text, negative = false) => `${negative ? '-' : ''}${prefix}${text}${suffix}`;
        const calendarPrefix = '[$-419]';
        let render = String;

        if (mask.startsWith(calendarPrefix)) {
            const formatDate = calendarFormatter(mask.slice(calendarPrefix.length), clock);
            render = (value) => {
                const text = formatDate(value);
                return text === null ? String(value) : wrap(text);
            };
        } else if (mask === '[h]:mm:ss') {
            render = (value) => {
                if (!Number.isFinite(value)) return String(value);
                const seconds = (BigInt(Math.trunc(Math.abs(value))) + 500000000n) / 1000000000n;
                const time = `${seconds / 3600n}:${pad(seconds / 60n % 60n)}:${pad(seconds % 60n)}`;
                return wrap(time, value < 0 && seconds !== 0n);
            };
        } else if (mask === '@') {
            render = (value) => wrap(String(value));
        } else if (mask.startsWith('#,##0')) {
            const formatNumber = numberFormatter(mask, percent);
            render = (value) => Number.isFinite(value) ? wrap(formatNumber(value), value < 0) : String(value);
        }

        return (value) => value == null || Number.isNaN(value) ? spec?.null_text ?? '' : render(value);
    }

    const list = (value) => value == null ? [] : Array.isArray(value) ? value : [value];

    function installGeometry(series) {
        if (series.type === 'scatter' && series.bubble_size_max > 0) {
            const max = series.bubble_size_max;
            series.symbolSize = (values) => 4 + 30 * Math.sqrt(Math.max(0, values[2] || 0) / max);
            delete series.bubble_size_max;
        }

        if (series.type === 'custom' && series.heatmap_cell_ms > 0) {
            const interval = series.heatmap_cell_ms;
            delete series.heatmap_cell_ms;
            series.renderItem = (params, api) => {
                const coordinates = [api.value(0), api.value(1)];
                const [x, y] = api.coord(coordinates);
                const [width, height] = api.size([interval, 1], coordinates);
                const shape = echarts.graphic.clipRectByRect({
                    x: x - width / 2, y: y - height / 2, width, height,
                }, params.coordSys);
                return shape && { type: 'rect', shape, style: { fill: api.visual('color') } };
            };
        }
    }

    function installFormatters(option) {
        const clock = option.fmt ?? {};
        delete option.fmt;
        option.animation = false;
        option.useUTC = true;
        option.tooltip = { ...option.tooltip, renderMode: 'richText' };

        for (const axis of [...list(option.xAxis), ...list(option.yAxis)]) {
            if (!axis.fmt) continue;
            const format = valueFormatter(axis.fmt, clock);
            delete axis.fmt;
            axis.axisLabel = { ...axis.axisLabel, formatter: format };
            axis.axisPointer ??= {};
            axis.axisPointer.label = { ...axis.axisPointer.label, formatter: ({ value }) => format(value) };
        }

        for (const series of option.series) {
            installGeometry(series);
            if (!series.fmt) continue;
            const formats = list(series.fmt).map((spec) => valueFormatter(spec, clock));
            const format = (value) => Array.isArray(value)
                ? value.map((item, index) => (formats[index] || formats[0])(item))
                : formats[0](value);
            const dimensions = series.encode?.tooltip;
            const withName = ['pie', 'funnel', 'treemap', 'sankey'].includes(series.type);
            delete series.fmt;
            series.tooltip = { ...series.tooltip, valueFormatter: format };
            series.label = { ...series.label, formatter: ({ name, value }) => {
                const displayed = Array.isArray(value) && dimensions ? dimensions.map((index) => value[index]) : value;
                const text = list(format(displayed)).join('  ');
                return withName && name ? [name, text].filter(Boolean).join(': ') : text;
            } };
            if (series.type === 'gauge') {
                series.axisLabel = { ...series.axisLabel, formatter: format };
                series.detail = { ...series.detail, formatter: format };
            }
            if (series.type === 'sankey') {
                series.tooltip.formatter = ({ name, data, dataType, value }) => {
                    const title = dataType === 'edge' ? `${data.source_name} → ${data.target_name}` : name;
                    return `${title}\n${format(value)}`;
                };
            }
        }

        for (const scale of list(option.visualMap)) {
            if (!scale.fmt) continue;
            const format = valueFormatter(scale.fmt, clock);
            delete scale.fmt;
            scale.formatter = (start, end) => end == null ? format(start) : `${format(start)} – ${format(end)}`;
        }
    }

    function chartValues(option, append) {
        for (const series of option.series) {
            const format = series.tooltip.valueFormatter;
            const name = series.name;
            const indices = series.row_indices;
            if (series.type === 'radar') {
                series.data[0].value.forEach((value, i) => {
                    if (value != null) append(name, [option.radar.indicator[i].name, format(value)], indices?.[i]);
                });
            } else if (series.type === 'sankey') {
                for (const edge of series.links) {
                    append(name, [edge.source_name + ' → ' + edge.target_name, format(edge.value)], edge.row_index);
                }
            } else if (series.encode) {
                const domain = series.encode.x === 0 ? option.xAxis : option.yAxis;
                const heatmap = series.type === 'heatmap' || series.type === 'custom';
                series.data.forEach((point, i) => {
                    const [x, y, size] = point;
                    if (y == null) return;
                    const label = domain.data ? domain.data[x] : domain.axisLabel.formatter(x);
                    if (heatmap) append(name, [label, option.yAxis.data[y], format(size)], indices?.[i]);
                    else if (series.type === 'scatter') {
                        const values = format(series.encode.tooltip.map(index => point[index]));
                        append(name, domain.data ? [label, ...values] : values, indices?.[i]);
                    } else append(name, [label, format(y)], indices?.[i]);
                });
            } else {
                const slices = series.type === 'pie' || series.type === 'funnel';
                const visit = (item, path) => {
                    const labels = item.name ? [...path, item.name] : path;
                    if (item.value != null) append(name, [...labels, format(item.value)], item.row_index, slices ? item.name : undefined);
                    for (const child of item.children ?? []) visit(child, labels);
                };
                for (const item of series.data) visit(item, []);
            }
        }
    }

    function installValues(canvas, chart, option) {
        const details = canvas.parentElement?.querySelector('details');
        if (!details) return;
        const legend = details.querySelector('[role="group"]');
        const body = details.querySelector('tbody');
        const clickable = window.parent !== window && canvas.closest('[data-clickable]');
        const controls = new Map();

        function refresh() {
            if (!details.open) return;
            const model = option.legend?.show && chart.getModel().getComponent('legend');
            for (const [name, button] of controls) {
                button.setAttribute('aria-pressed', model.isSelected(name));
            }
            body.replaceChildren();
            chartValues(option, (series, values, index, key) => {
                if (controls.has(series) && !model.isSelected(series)) return;
                if (controls.has(key) && !model.isSelected(key)) return;
                const row = body.insertRow();
                const cell = row.insertCell();
                const text = [series, ...values].filter(Boolean).join(' · ');
                if (clickable && Number.isSafeInteger(index) && index >= 0) {
                    row.dataset.rowIndex = index;
                    const button = document.createElement('button');
                    button.type = 'button';
                    button.textContent = text;
                    cell.append(button);
                } else cell.textContent = text;
            });
        }

        if (option.legend?.show) {
            for (const item of chart.getModel().getComponent('legend').getData()) {
                const name = item.get('name');
                if (name == null || controls.has(name)) continue;
                const button = document.createElement('button');
                button.type = 'button';
                button.textContent = name.trim() || 'Без названия';
                button.addEventListener('click', () => chart.dispatchAction({ type: 'legendToggleSelect', name }));
                controls.set(name, button);
                legend.append(button);
            }
            chart.on('legendselectchanged', refresh);
        }
        legend.hidden = !controls.size;
        details.addEventListener('toggle', refresh);
        refresh();
    }

    const charts = Array.from(document.querySelectorAll('[data-chart]'), (block) => ({
        canvas: block.querySelector('[data-chart-canvas]'),
        source: block.querySelector('script[type="application/json"]'),
    }));

    function updateReady() {
        if (charts.every(({ canvas, ready }) => !canvas.clientWidth || !canvas.clientHeight || ready)) {
            document.body.dataset.chartsReady = '1';
        } else {
            delete document.body.dataset.chartsReady;
        }
    }

    function renderVisible() {
        for (const item of charts) {
            const { canvas, source, chart } = item;
            const width = canvas.clientWidth;
            const height = canvas.clientHeight;
            if (!width || !height || (item.width === width && item.height === height)) continue;

            item.width = width;
            item.height = height;
            item.ready = false;
            if (chart) {
                chart.resize({ width, height });
                continue;
            }

            const option = JSON.parse(source.textContent);
            installFormatters(option);
            item.chart = echarts.init(canvas, null, { renderer: 'svg', width, height });
            item.chart.on('finished', () => {
                item.ready = true;
                updateReady();
            });
            item.chart.setOption(option);
            installValues(canvas, item.chart, option);
        }
        updateReady();
    }

    const observer = new ResizeObserver(renderVisible);
    for (const { canvas } of charts) observer.observe(canvas);
    document.addEventListener('change', renderVisible);
    renderVisible();
})();
