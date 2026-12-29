import { useComputedColorScheme } from '@mantine/core';
import { useEffect, useRef } from 'react';
import * as echarts from '../../../../assets/js/echarts.min.js';
import type { DashboardResult, DashboardVisualization } from '../api';
import { Indicator } from './Indicator';
import styles from './Visualization.module.css';

type Props = {
  view: DashboardVisualization;
  data?: DashboardResult['panels'][string]['data'];
};

export function Visualization({ view, data }: Props) {
  if (view.kind === 'line') {
    return view.points.length ? <Line view={view} /> : <p role="status">Нет данных</p>;
  }
  if (view.kind !== 'table') return <Indicator view={view} />;
  if (!view.rows.length) return <p role="status">Нет данных</p>;
  const numeric = data?.columns.map(({ type }) => type === 'integer' || type === 'number');
  return (
    <>
      <Values columns={view.columns} rows={view.rows} numeric={numeric} />
      {view.limit_note && <p>{view.limit_note}</p>}
    </>
  );
}

function Values({
  columns,
  rows,
  numeric,
}: {
  columns: string[];
  rows: string[][];
  numeric?: boolean[];
}) {
  return (
    <div className={styles.scroll}>
      <table>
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
              {row.map((cell, j) => (
                <td key={j} className={numeric?.[j] ? styles.numeric : undefined}>
                  {cell}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

type LineView = Extract<DashboardVisualization, { kind: 'line' }>;

function timeLabels(zone: string, offset = 0, dateOnly = false) {
  const options: Intl.DateTimeFormatOptions = {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    ...(!dateOnly && ({ hour: '2-digit', minute: '2-digit' } as const)),
  };
  try {
    return new Intl.DateTimeFormat('ru', { ...options, timeZone: zone }).format;
  } catch {
    const utc = new Intl.DateTimeFormat('ru', { ...options, timeZone: 'UTC' });
    return (ms: number) => utc.format(ms + offset * 1000);
  }
}

function Line({ view }: { view: LineView }) {
  const ref = useRef<HTMLDivElement>(null);
  const colorScheme = useComputedColorScheme('dark');
  const { points, label, time_zone, time_offset_seconds, date_only } = view;
  useEffect(() => {
    const element = ref.current!;
    // Vite собирает UMD как CommonJS, dev-сервер загружает его напрямую.
    const chart = (window.echarts ?? echarts).init(element);
    // Mantine меняет атрибут темы после эффектов дочерних элементов.
    const frame = requestAnimationFrame(draw);
    function draw() {
      const style = getComputedStyle(element);
      const color = (name: string) => style.getPropertyValue(name).trim();

      const axisLabel = { color: color('--third'), fontSize: 11, hideOverlap: true };
      const labelWidth = time_zone && !date_only ? 126 : 90;
      const categories: string[] = [];
      if (!time_zone) for (const point of points) categories[point.position] = point.x;
      const formatter = time_zone
        ? timeLabels(time_zone, time_offset_seconds, date_only)
        : undefined;
      chart.setOption({
        useUTC: true,
        animation: false,
        textStyle: { fontFamily: style.fontFamily },
        grid: {
          top: 16,
          bottom: 8,
          left: labelWidth / 2,
          right: labelWidth / 2,
          containLabel: true,
        },
        xAxis: {
          type: time_zone ? 'time' : 'category',
          boundaryGap: false,
          data: time_zone ? undefined : categories,
          axisLabel: { ...axisLabel, formatter, width: labelWidth, overflow: 'truncate' },
          axisLine: { lineStyle: { color: color('--rule') } },
        },
        yAxis: { type: 'value', axisLabel, splitLine: { lineStyle: { color: color('--rule') } } },
        series: [
          {
            type: 'line',
            data: points.map(({ position, y }) => [position, y]),
            color: color('--sky'),
          },
        ],
      });
    }
    const observer = new ResizeObserver(() => chart.resize());
    observer.observe(element);
    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
      chart.dispose();
    };
  }, [points, colorScheme, time_zone, time_offset_seconds, date_only]);

  return (
    <>
      <div
        className={styles.plot}
        ref={ref}
        role="img"
        aria-label={'Линейный график «' + label + '»'}
      />
      <details className={styles.values}>
        <summary>Значения графика «{label}»</summary>
        <Values
          columns={['Точка', label]}
          rows={points.map(({ x, y }) => [x, y === null ? '—' : String(y)])}
          numeric={[false, true]}
        />
      </details>
    </>
  );
}
