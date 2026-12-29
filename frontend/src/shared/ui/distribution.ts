import type { DashboardVisualization } from '../api';

export type DistributionView = Extract<DashboardVisualization, { samples: unknown }>;

export function distribution({ kind, samples }: DistributionView, color: (name: string) => string) {
  const axisLabel = {
    color: color('--third'),
    fontSize: 11,
    hideOverlap: true,
    width: 86,
    overflow: 'truncate',
  };
  const lineStyle = { color: color('--rule') };
  const numeric = { type: 'value', scale: true, axisLabel, splitLine: { lineStyle } };
  const category = (data: string[]) => ({
    type: 'category',
    data,
    axisLabel,
    axisLine: { lineStyle },
  });
  const sky = color('--sky');
  const base = {
    grid: { top: 16, bottom: 8, left: 16, right: 24, containLabel: true },
    color: [sky],
    xAxis: numeric,
    yAxis: numeric,
  };

  if (kind === 'histogram') {
    const intervals = samples.map(
      ([lo, hi], i) => '[' + lo + ', ' + hi + (i === samples.length - 1 ? ']' : ')'),
    );
    return {
      ...base,
      xAxis: category(intervals),
      yAxis: { ...numeric, scale: false, minInterval: 1 },
      series: [{ type: 'bar', barCategoryGap: '1%', data: samples.map((row) => row[2]) }],
    };
  }
  if (kind === 'boxplot') {
    return {
      ...base,
      xAxis: category(samples.map((row) => String(row[0]))),
      series: [
        {
          type: 'boxplot',
          data: samples.map((row) => row.slice(1).map(Number)),
          itemStyle: { borderColor: sky, color: color('--bg2') },
        },
      ],
    };
  }

  const scatter = () => ({ type: 'scatter', data: samples.map((row) => row.map(Number)) });
  if (kind === 'scatter') return { ...base, series: [scatter()] };

  let min = Infinity;
  let max = -Infinity;
  for (const row of samples) {
    const value = Number(row[2]);
    min = Math.min(min, value);
    max = Math.max(max, value);
  }
  const visualMap = { show: false, dimension: 2, min, max };
  if (kind === 'bubble') {
    return {
      ...base,
      visualMap: { ...visualMap, inRange: { symbolSize: [6, 28] } },
      series: [scatter()],
    };
  }

  const labels = (index: number) => [...new Set(samples.map((row) => String(row[index])))];
  return {
    ...base,
    xAxis: category(labels(0)),
    yAxis: category(labels(1)),
    visualMap: { ...visualMap, inRange: { color: [color('--bg3'), sky] } },
    series: [
      {
        type: 'heatmap',
        data: samples.map(([x, y, value]) => [x, y, Number(value)]),
        itemStyle: { borderWidth: 1, borderColor: color('--third') },
      },
    ],
  };
}
