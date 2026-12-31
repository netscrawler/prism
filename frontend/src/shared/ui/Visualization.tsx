import { useComputedColorScheme, VisuallyHidden } from '@mantine/core';
import { useMediaQuery } from '@mantine/hooks';
import { Clock, Server } from 'lucide-react';
import { useEffect, useEffectEvent, useRef, useState } from 'react';
import * as echarts from '../../../../assets/js/echarts.min.js';
import type { DashboardAction, DashboardResult, DashboardVisualization } from '../api';
import { chartCategories } from './chartCategories';
import { hatch, marker } from './chartMarks';
import { distribution, type DistributionView } from './distribution';
import { GeoPanel, geoTitles } from './GeoPanel';
import { alerts, format, Indicator } from './Indicator';
import { TimePanel, timeLabels } from './TimePanel';
import styles from './Visualization.module.css';

type Props = {
  view: DashboardVisualization;
  calculation?: 'rows' | 'sum';
  data?: DashboardResult['panels'][string]['data'];
  actions?: DashboardAction[];
  onAction?: (action: DashboardAction, row: Record<string, string | number | null>) => void;
};

export function Visualization({ view, data, calculation, actions, onAction }: Props) {
  if ('intervals' in view)
    return view.intervals.length ? <TimePanel view={view} /> : <p role="status">Нет данных</p>;
  if ('samples' in view) {
    if (!view.samples.length) return <p role="status">Нет данных</p>;
    const { kind, columns, samples } = view;
    if (kind === 'map' || kind === 'geo_points' || kind === 'geo_regions') {
      return (
        <>
          <GeoPanel kind={kind} samples={samples} />
          <Values
            columns={kind === 'map' ? ['№', ...columns] : columns}
            rows={kind === 'map' ? samples.map((row, i) => [i + 1, ...row]) : samples}
            numeric={kind === 'geo_regions' ? [false, true] : [true, true, true]}
          />
        </>
      );
    }
    return <Distribution view={view} />;
  }
  if ('points' in view || 'series' in view) {
    const points = 'points' in view ? view.points : view.series[0]?.points;
    return points?.length ? (
      <Chart view={view} calculation={calculation} actions={actions} onAction={onAction} />
    ) : (
      <p role="status">Нет данных</p>
    );
  }
  if (!('rows' in view)) return <Indicator view={view} />;
  if (!view.rows.length) return <p role="status">Нет данных</p>;
  if (
    view.kind === 'logs' ||
    view.kind === 'json' ||
    view.kind === 'events' ||
    view.kind === 'service_status'
  ) {
    const { kind, rows, limit_note } = view;
    function record([first, second, message]: string[]) {
      if (kind === 'json') return <code>{first}</code>;
      if (kind === 'logs')
        return (
          <code>
            <span>{first}</span> <strong>{second}</strong> {message}
          </code>
        );
      const Icon = kind === 'events' ? Clock : Server;
      return (
        <>
          <Icon size={15} aria-hidden />
          <span>{first}</span>
          <span>{second}</span>
        </>
      );
    }
    return (
      <>
        <ul className={styles.records} data-kind={kind}>
          {rows.map((row, i) => (
            <li key={i}>{record(row)}</li>
          ))}
        </ul>
        {limit_note && <p>{limit_note}</p>}
      </>
    );
  }
  const selectedRow = (i: number) => {
    return Object.fromEntries(
      view.columns.map((name, j) => {
        const text = view.rows[i]![j]!;
        if (view.kind === 'pivot')
          return [name, j === 0 ? text : text === '—' ? null : text.replace(',', '.')];
        if (!data) return [name, text];
        const raw = data.rows[i]?.[j];
        if (raw == null) return [name, null];
        return [name, data.columns[j]?.type === 'date' ? String(raw).slice(0, 10) : String(raw)];
      }),
    );
  };
  const ambiguous = !!actions?.length && new Set(view.columns).size !== view.columns.length;
  const bindings = view.columns.map((name) => actions?.find((a) => a.column === name));
  const numeric =
    view.kind === 'pivot'
      ? view.columns.map((_, i) => i > 0)
      : data?.columns.map(({ type }) => type === 'integer' || type === 'number');
  return (
    <>
      {view.kind === 'conditional_table' && (
        <ul className={styles.legend} aria-label="Пороги">
          {view.warning !== undefined && <li>Предупреждение от {format(view.warning)}</li>}
          {view.critical !== undefined && <li>Критический порог от {format(view.critical)}</li>}
        </ul>
      )}
      {ambiguous && <p role="alert">Действия недоступны. Названия столбцов повторяются.</p>}
      <Values
        columns={view.columns}
        rows={view.rows}
        numeric={numeric}
        table={view}
        activate={(i, j) => {
          const action = bindings[j];
          if (!action || !onAction || ambiguous) return;
          return () => onAction(action, selectedRow(i));
        }}
      />
      {'limit_note' in view && view.limit_note && <p>{view.limit_note}</p>}
    </>
  );
}

function Values({
  columns,
  rows,
  numeric,
  table,
  activate,
}: {
  activate?: (row: number, column: number) => (() => void) | undefined;
  table?: Extract<DashboardVisualization, { rows: unknown }>;
  columns: string[];
  rows: (number | string)[][];
  numeric?: boolean[];
}) {
  const pivot = table?.kind === 'pivot';
  return (
    <div className={styles.scroll} tabIndex={0} data-table={table ? true : undefined}>
      <table className={pivot ? styles.pivot : undefined}>
        <thead>
          <tr>
            {columns.map((title, i) => (
              <th key={i} scope="col" className={numeric?.[i] ? styles.numeric : undefined}>
                {title}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, i) => (
            <tr key={i}>
              {row.map((cell, j) => {
                const click = activate?.(i, j);
                const value = click ? (
                  <button type="button" onClick={click}>
                    {String(cell).trim() ? cell : 'Пусто'}
                  </button>
                ) : (
                  cell
                );
                if (pivot && j === 0)
                  return (
                    <th key={j} scope="row">
                      {value}
                    </th>
                  );
                const status =
                  table?.kind === 'conditional_table' && table.column === j
                    ? table.statuses[i]
                    : undefined;
                const alert =
                  status === 'critical' || status === 'warning' ? alerts[status] : undefined;
                return (
                  <td
                    key={j}
                    className={numeric?.[j] || status ? styles.numeric : undefined}
                    style={alert && { color: alert.color }}
                  >
                    {alert && (
                      <span className={styles.alert}>
                        <alert.Icon size={13} aria-hidden />
                        {alert.text}
                      </span>
                    )}
                    {value}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

type ChartView = Extract<DashboardVisualization, { points: unknown } | { series: unknown }>;

const titles = {
  ...geoTitles,
  scatter: 'Точечная диаграмма',
  bubble: 'Пузырьковая диаграмма',
  heatmap: 'Тепловая карта',
  histogram: 'Гистограмма',
  boxplot: 'Ящик с усами',
  treemap: 'Иерархическая карта',
  sankey: 'Диаграмма Санкея',
  waterfall: 'Каскадная диаграмма',
  line: 'Линейный график',
  bar: 'Столбчатый график',
  area: 'График с областями',
  combo: 'Комбинированный график',
  pie: 'Круговая диаграмма',
  doughnut: 'Кольцевая диаграмма',
};

const marks = { bar: 'Столбцы', area: 'Область', line: 'Линия', pie: 'Сектор' };
const palette = ['--good', '--warn', '--sky', '--bad', '--aqua', '--orange'];

function usePlot(
  view: ChartView | DistributionView,
  options: (color: (name: string) => string) => object,
  select?: (series: number, index: number) => void,
  calculation?: Props['calculation'],
) {
  const click = useEffectEvent(
    ({ seriesIndex, dataIndex }: { seriesIndex: number; dataIndex: number }) =>
      select?.(seriesIndex, dataIndex),
  );
  const ref = useRef<HTMLDivElement>(null);
  const colorScheme = useComputedColorScheme('dark');
  const forced = useMediaQuery('(forced-colors: active)');
  const darkCanvas = useMediaQuery('(forced-colors: active) and (prefers-color-scheme: dark)');
  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    // Vite собирает UMD как CommonJS, dev-сервер загружает его напрямую.
    const chart = (window.echarts ?? echarts).init(element);
    chart.on('click', click);
    // Mantine меняет атрибут темы после эффектов дочерних элементов.
    const frame = requestAnimationFrame(() => {
      const style = getComputedStyle(element);
      function color(name: string) {
        if (!forced) return style.getPropertyValue(name).trim();
        return name.startsWith('--bg') || name === '--ink' ? style.backgroundColor : style.color;
      }

      chart.setOption({
        animation: false,
        textStyle: { fontFamily: style.fontFamily },
        ...options(color),
      });
    });
    const observer = new ResizeObserver(() => chart.resize());
    observer.observe(element);
    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
      chart.dispose();
    };
  }, [view, colorScheme, forced, darkCanvas, calculation]);

  return { ref, colorScheme, forced };
}

function Distribution({ view }: { view: DistributionView }) {
  const { ref, forced } = usePlot(view, (color) => distribution(view, color, forced));
  const title = view.columns.join(', ');
  const weighted = view.kind === 'treemap' || view.kind === 'sankey';
  const categories =
    weighted || view.kind === 'heatmap'
      ? 2
      : Number(view.kind === 'boxplot' || view.kind === 'waterfall');
  const rounded =
    view.kind !== 'histogram' &&
    view.samples.some((row) =>
      row.some(
        (value, i) =>
          i >= categories && typeof value === 'string' && String(Number(value)) !== value,
      ),
    );
  return (
    <>
      {weighted && !view.samples.some((row) => Number(row[2]) > 0) ? (
        <p role="status">Нет положительных значений</p>
      ) : (
        <div
          className={styles.plot}
          ref={ref}
          role="img"
          aria-label={titles[view.kind] + ' «' + title + '»'}
        />
      )}
      <details className={styles.values}>
        <summary>
          {rounded && 'На графике числа округлены. '}Значения графика «{title}»
        </summary>
        {view.kind === 'histogram' && <p>Верхняя граница включена только в последний интервал.</p>}
        <Values
          columns={view.columns}
          rows={view.samples}
          numeric={view.columns.map((_, i) => i >= categories)}
        />
      </details>
    </>
  );
}

function ContrastMark({ index, as }: { index: number; as: keyof typeof marks }) {
  if (as === 'bar' || as === 'pie') {
    const { angle, width, gap } = hatch(index);
    return (
      <b
        aria-hidden
        className={styles.hatch}
        style={{
          background: `repeating-linear-gradient(${angle}deg, CanvasText 0 ${width}px, Canvas ${width}px ${width + gap}px)`,
        }}
      />
    );
  }
  const { path, dash } = marker(index);
  return (
    <svg aria-hidden width="26" height="12" fill="currentColor">
      <path d="M0 6h26" stroke="currentColor" strokeDasharray={dash.join(' ')} strokeWidth="2" />
      <path d={path} />
    </svg>
  );
}

function Chart({
  view,
  actions,
  calculation,
  onAction,
}: Pick<Props, 'actions' | 'onAction' | 'calculation'> & { view: ChartView }) {
  const [local, setLocal] = useState<'rows' | 'sum'>('rows');
  const mode = calculation ?? local;
  const source = 'series' in view ? view.series : [{ ...view, as: 'line' as const }];
  const byLabel = calculation !== undefined || view.kind === 'pie' || view.kind === 'doughnut';
  const { series, repeated, overflow } = chartCategories(
    source,
    mode,
    view.time_zone ? 'time' : byLabel ? 'x' : 'position',
  );
  const points = series[0]!.points;
  const slices =
    view.kind === 'pie' || view.kind === 'doughnut'
      ? points.filter(({ y }) => y !== null && y > 0)
      : undefined;
  const labels = series.map(({ label }) => label);
  const fallback = actions?.find((action) => !action.series && !action.column);
  const bindings = labels.map(
    (label) => actions?.find((action) => action.series === label) ?? fallback,
  );
  function activate(i: number, point?: (typeof points)[number]) {
    const action = bindings[i];
    if (!action || !onAction || !point || point.absent) return;
    return () => {
      let x = point.x;
      if (date_only) x = x.replace(/^(\d{2})\.(\d{2})\.(\d{4})$/, '$3-$2-$1');
      else if (time_zone) x = new Date(point.position).toISOString();
      const fields: Record<string, string | number | null> = { series: labels[i]!, x, y: point.y };
      if (action.kind === 'details') {
        point.parts?.forEach((value, index) => {
          fields['Строка ' + (index + 1)] = value;
        });
        if (point.caption && point.caption !== x) fields['Наблюдение'] = point.caption;
      }
      onAction(action, fields);
    };
  }
  const title = labels.join(', ');
  const legend = slices
    ? slices.map(({ x, caption }) => ({ label: caption ?? x, as: 'pie' as const }))
    : series;
  const { time_zone, time_offset_seconds, date_only } = view;

  function paint(index: number, resolve = (name: string) => `var(${name})`) {
    if (forced) return resolve('--fg');
    const token = view.kind === 'line' ? '--sky' : palette[index];
    return token
      ? resolve(token)
      : `hsl(${(index * 137.5) % 360}, 65%, ${colorScheme === 'dark' ? 65 : 37}%)`;
  }

  function options(color: (name: string) => string) {
    function fill(i: number) {
      if (!forced) return { color: paint(i, color) };
      const { angle, width, gap } = hatch(i);
      return {
        color: color('--bg1'),
        borderColor: color('--fg'),
        borderWidth: 1,
        decal: {
          color: color('--fg'),
          rotation: (angle * Math.PI) / 180,
          dashArrayX: [1, 0],
          dashArrayY: [width, gap],
        },
      };
    }

    const tooltip = {
      confine: true,
      formatter: ({ seriesIndex, dataIndex }: { seriesIndex: number; dataIndex: number }) => {
        const point = (slices ?? series[seriesIndex]!.points)[dataIndex]!;
        const text = document.createElement('span');
        text.textContent = [point.caption ?? point.x, labels[seriesIndex], point.y ?? '—'].join(
          ' · ',
        );
        return text;
      },
    };
    if (slices) {
      return {
        tooltip,
        series: [
          {
            type: 'pie',
            radius: view.kind === 'pie' ? '90%' : ['54%', '90%'],
            label: numbered
              ? {
                  color: color('--fg'),
                  formatter: ({ dataIndex }: { dataIndex: number }) => String(dataIndex + 1),
                }
              : { show: false },
            labelLine: { lineStyle: { color: color('--fg') } },
            data: slices.map(({ x, y, caption }, i) => ({
              name: caption ?? x,
              value: y,
              itemStyle: fill(i),
            })),
          },
        ],
      };
    }

    const axisLabel = { color: color('--third'), fontSize: 11, hideOverlap: true };
    const labelWidth = 90;
    const bars = series.some(({ as }) => as === 'bar');
    const inset = bars && (!time_zone || points.length <= 2) ? 12 : labelWidth / 2;
    const categories: string[] = [];
    let single = false;
    let customValues: number[] | undefined;
    let formatter: ((value: number) => string) | undefined;
    let minInterval = date_only ? 86400000 : 60000;
    if (time_zone) {
      let min = Infinity,
        max = -Infinity;
      for (const row of series) {
        for (const { position } of row.points) {
          min = Math.min(min, position);
          max = Math.max(max, position);
        }
      }
      const precision: Intl.DateTimeFormatOptions = {};
      if (!date_only && (min % 60000 || max % 60000)) {
        precision.second = '2-digit';
        minInterval = 1000;
        if (min % 1000 || max % 1000) {
          precision.fractionalSecondDigits = 3;
          minInterval = 1;
        }
      }
      let date = timeLabels(time_zone, time_offset_seconds, date_only, precision);
      if (!date_only && min < max && date(min) === date(max)) {
        date = timeLabels(time_zone, time_offset_seconds, false, {
          ...precision,
          timeZoneName: 'shortOffset',
        });
      }
      const label = (value: number) => date(value).replace(', ', '\n');
      // Для одной точки ECharts сам добавляет соседние дни.
      single = min === max;
      if (single) categories.push(label(min));
      else if (min < max) {
        // ECharts расширяет временную шкалу за края столбцов.
        if (bars) customValues = [min, max];
        const first = label(min),
          last = label(max);
        formatter = (value) => {
          // Оставляем место под ось Y и крайние подписи после изменения ширины.
          const width = (ref.current?.clientWidth ?? 0) - 2 * inset - 50;
          const distance = Math.min(value - min, max - value);
          if (distance > 0 && distance * width < 70 * (max - min)) return '';
          const text = label(value);
          if (value !== min && value !== max && (text === first || text === last)) return '';
          return text;
        };
      }
    } else {
      for (const point of points) categories[point.position] = point.caption ?? point.x;
    }
    return {
      tooltip,
      useUTC: true,
      grid: {
        top: 16,
        bottom: 8,
        left: inset,
        right: inset,
        containLabel: true,
      },
      xAxis: {
        type: formatter ? 'time' : 'category',
        minInterval,
        boundaryGap: bars,
        data: formatter ? undefined : categories,
        axisLabel: {
          ...axisLabel,
          formatter,
          customValues,
          ...(formatter && { showMinLabel: true, showMaxLabel: true }),
          width: labelWidth,
          overflow: 'truncate',
        },
        axisLine: { lineStyle: { color: color('--rule') } },
      },
      yAxis: {
        type: 'value',
        axisLabel: {
          ...axisLabel,
          ...(time_zone && {
            formatter: new Intl.NumberFormat('ru', { maximumSignificantDigits: 15 }).format,
          }),
        },
        splitLine: { lineStyle: { color: color('--rule') } },
      },
      series: series.map(({ label, as, points }, i) => ({
        name: label,
        type: as === 'bar' ? 'bar' : 'line',
        areaStyle: as === 'area' ? { opacity: 0.22 } : undefined,
        data: points.map(({ position, y }) => [single ? 0 : position, y]),
        color: paint(i, color),
        itemStyle: as === 'bar' ? fill(i) : undefined,
        ...(forced &&
          as !== 'bar' &&
          view.kind !== 'line' && {
            symbol: 'path://' + marker(i).path,
            symbolSize: 8,
            lineStyle: { type: marker(i).dash },
          }),
      })),
    };
  }

  const { ref, colorScheme, forced } = usePlot(
    view,
    options,
    (i, index) => {
      activate(i, (slices ?? series[i]?.points)?.[index])?.();
    },
    mode,
  );
  const numbered = forced && slices && slices.length > 20;

  const controls = repeated && calculation === undefined && (
    <label className={styles.calculation}>
      Расчёт
      <select value={mode} onChange={(e) => setLocal(e.target.value === 'sum' ? 'sum' : 'rows')}>
        <option value="rows">Отдельные строки</option>
        <option value="sum">Сумма по категории</option>
      </select>
    </label>
  );
  if (overflow)
    return (
      <>
        {controls}
        <p role="status">Сумма слишком велика. Выберите отдельные строки.</p>
      </>
    );
  return (
    <>
      {controls}
      {slices?.length === 0 ? (
        <p role="status">Нет положительных значений</p>
      ) : (
        <>
          <div
            className={styles.plot}
            ref={ref}
            role="img"
            aria-label={titles[view.kind] + ' «' + title + '»'}
          />
          {view.kind !== 'line' && (
            <ul className={styles.legend} aria-label="Серии графика">
              {legend.map(({ label, as }, i) => (
                <li key={i}>
                  {forced ? (
                    <ContrastMark index={i} as={as} />
                  ) : (
                    <b className={styles[as]} style={{ backgroundColor: paint(i) }} />
                  )}
                  <VisuallyHidden>{marks[as]}</VisuallyHidden>
                  <span>
                    {numbered && `${i + 1}. `}
                    {label}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      <details className={styles.values}>
        <summary>Значения графика «{title}»</summary>
        <Values
          columns={['Точка', ...labels]}
          activate={(i, j) => activate(j - 1, series[j - 1]?.points[i])}
          rows={points.map(({ x, caption }, i) => [
            caption ?? x,
            ...series.map((row) => String(row.points[i]?.y ?? '—')),
          ])}
          numeric={[false, ...labels.map(() => true)]}
        />
      </details>
    </>
  );
}
