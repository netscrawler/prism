import type { DashboardVisualization } from '../api';

export type DistributionView = Extract<DashboardVisualization, { samples: unknown }>;

export function distribution(
  { kind, samples }: DistributionView,
  color: (name: string) => string,
  forced = false,
) {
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

  if (kind === 'treemap' || kind === 'sankey') {
    const weights = samples.filter((row) => Number(row[2]) > 0);
    // ECharts вычисляет высоту потока и площадь ячейки через сумму весов.
    const maxWeight = Math.max(...weights.map((row) => Number(row[2])));
    const palette = [sky, color('--aqua'), color('--good'), color('--warn'), color('--orange')];
    if (kind === 'treemap') {
      const groups = new Map<string, { name: string; value: number }[]>();
      for (const [group, item, value] of weights) {
        const name = String(group);
        const children = groups.get(name) ?? [];
        children.push({ name: name + '\n' + item, value: Number(value) / maxWeight });
        groups.set(name, children);
      }
      return {
        color: palette,
        series: [
          {
            type: 'treemap',
            data: Array.from(groups, ([name, children]) => ({ name, children })),
            left: 12,
            right: 12,
            top: 8,
            bottom: 8,
            roam: false,
            nodeClick: false,
            breadcrumb: { show: false },
            visibleMin: 0,
            itemStyle: { borderColor: color('--bg1'), gapWidth: 2 },
            label: { color: color('--ink'), fontSize: 12 },
          },
        ],
      };
    }

    const nodes = new Map<string, number>();
    function node(name: string) {
      if (!nodes.has(name)) nodes.set(name, nodes.size);
      return nodes.get(name)!;
    }
    const links = weights.map(([from, to, value]) => ({
      source: node(String(from)),
      target: node(String(to)),
      value: Number(value) / maxWeight,
    }));
    return {
      color: palette,
      series: [
        {
          type: 'sankey',
          data: Array.from(nodes.keys(), (name) => ({ name })),
          links,
          left: 12,
          right: 96,
          top: 12,
          bottom: 12,
          draggable: false,
          nodeWidth: 12,
          nodeGap: Math.min(8, 80 / nodes.size),
          labelLayout: { hideOverlap: true },
          lineStyle: { color: 'source', opacity: forced ? 0.65 : 0.4 },
          label: {
            color: color('--fg'),
            fontSize: 12,
            width: 86,
            overflow: 'truncate',
            textBorderColor: color('--bg1'),
            textBorderWidth: 3,
          },
        },
      ],
    };
  }

  if (kind === 'waterfall') {
    const totals = samples.map((row) => Number(row[2]));
    // Крайние порядки величин ECharts округляет до нуля или бесконечности.
    const maxTotal = Math.max(...totals.map(Math.abs));
    const exponent = maxTotal ? Math.floor(Math.log10(maxTotal)) : 0;
    const power = exponent < -6 || exponent > 15 ? Math.max(-323, exponent) : 0;
    const scale = 10 ** power;
    const data = totals.map((total, i) => [i, (totals[i - 1] ?? 0) / scale, total / scale]);
    data.push([samples.length, 0, totals.at(-1)! / scale]);
    return {
      ...base,
      yAxis: {
        ...numeric,
        axisLabel: {
          ...axisLabel,
          formatter: power ? (n: number) => (n === 0 ? '0' : n + 'e' + power) : undefined,
        },
      },
      xAxis: category([...samples.map((row) => String(row[0])), 'Итого']),
      series: [
        {
          type: 'custom',
          data,
          encode: { x: 0, y: [1, 2] },
          renderItem(_: unknown, api: BarAPI) {
            const index = api.value(0);
            const [x, start] = api.coord([index, api.value(1)]);
            const [, end] = api.coord([index, api.value(2)]);
            const width = api.size([1, 0])[0] * 0.64;
            const fill = index === samples.length ? sky : color(end < start ? '--good' : '--bad');
            return {
              type: 'rect',
              shape: {
                x: x - width / 2,
                y: Math.min(start, end),
                width,
                height: Math.abs(start - end),
              },
              style: { fill },
            };
          },
        },
      ],
    };
  }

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

type BarAPI = {
  value(index: number): number;
  coord(data: number[]): [number, number];
  size(data: number[]): [number, number];
};
