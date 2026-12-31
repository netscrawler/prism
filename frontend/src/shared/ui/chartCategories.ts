import type { DashboardChartPoints, DashboardVisualization } from '../api';

type Series = Extract<DashboardVisualization, { series: unknown }>['series'][number];
type Point = DashboardChartPoints[number] & {
  caption?: string;
  parts?: (number | null)[];
  absent?: boolean;
};
type Category = { x: string; cells: DashboardChartPoints[]; count: number };

export function chartCategories(
  series: Series[],
  calculation: 'rows' | 'sum',
  key: 'x' | 'position' | 'time' = 'position',
): {
  repeated: boolean;
  overflow?: boolean;
  series: (Omit<Series, 'points'> & { points: Point[] })[];
} {
  if (key === 'time') return { repeated: false, series };
  const groups = new Map<string | number, Category>();
  const axis: { category: Category; occurrence: number }[] = [];
  // Одинаковый X в разных сериях занимает одну позицию. Внутри серии важен номер повтора.
  series.forEach(({ points }, i) => {
    for (const point of points) {
      let category = groups.get(point[key]);
      if (!category) {
        category = { x: point.x, cells: [], count: 0 };
        groups.set(point[key], category);
      }
      const cell = (category.cells[i] ??= []);
      if (cell.length === category.count) {
        axis.push({ category, occurrence: category.count++ });
      }
      cell.push(point);
    }
  });
  if (axis.length === groups.size) return { repeated: false, series };
  const sum = calculation === 'sum';
  const visible = sum ? axis.filter((a) => a.occurrence === 0) : axis;
  const captions = visible.map(({ category: { x, count }, occurrence }) =>
    !sum && count > 1 ? x + ' · ' + (occurrence + 1) : x,
  );
  if (new Set(captions).size !== captions.length) {
    captions.forEach((text, i) => {
      captions[i] = i + 1 + ' · ' + text;
    });
  }
  let overflow = false;
  const rows = series.map((s, i) => ({
    ...s,
    points: visible.map(({ category, occurrence }, position): Point => {
      const { x, cells } = category;
      const cell = cells[i];
      const caption = captions[position]!;
      const point = cell?.[occurrence];
      if (!cell || !point) return { x, caption, position, y: null, absent: true };
      if (!sum || cell.length === 1) return { ...point, caption, position };
      const parts = cell.map((p) => p.y);
      let y: number | null = null;
      for (const value of parts) if (value !== null) y = (y ?? 0) + value;
      if (y !== null && !Number.isFinite(y)) {
        overflow = true;
        y = null;
      }
      return { x, caption, position, y, parts };
    }),
  }));
  return { repeated: true, series: rows, overflow };
}
