import type {
  DashboardDraft,
  DashboardVisualization,
  ExecuteExplorationResponse as Table,
  LibraryPanelContent,
} from '../../../shared/api';
import { charts, checkChartTransfer } from './charts';
import { transferGraph, type TransferRequest } from './transfer';

type View = NonNullable<LibraryPanelContent['visualization']>;

function binding(view: DashboardVisualization, [x = '', y = '', third = '']: string[]): View {
  const { kind } = view;
  switch (kind) {
    case 'line':
    case 'pie':
    case 'doughnut':
    case 'scatter':
      return { kind, x, y };
    case 'bubble':
      return { kind, x, y, size: third };
    case 'heatmap':
      return { kind, x, y, value: third };
    case 'map':
      throw new Error('Для карты в дашборде нужна отдельная колонка подписи. Выберите другой вид.');
    case 'bar':
    case 'area':
      return { kind, x, series: [{ field: y }] };
    case 'combo':
      return {
        kind,
        x,
        series: [
          { field: y, as: 'bar' },
          { field: third, as: 'line' },
        ],
      };
    case 'kpi':
    case 'stat':
    case 'sparkline':
    case 'gauge':
    case 'bar_gauge':
      return { kind, y: x };
    case 'histogram':
      return { kind, y: x, bins: view.samples.length };
    default:
      throw new Error('Выберите вид графика, доступный в дашборде.');
  }
}

function views(
  data: Table,
  saved: unknown,
  index?: number,
): { title: string; visualization: View }[] {
  if (saved === undefined && (index === undefined || index === 0))
    return [{ title: 'Таблица', visualization: { kind: 'table' } }];
  if (
    !saved ||
    typeof saved !== 'object' ||
    !('items' in saved) ||
    !Array.isArray(saved.items) ||
    !saved.items.length
  )
    throw new Error('Настройте графики заново.');
  const choices = charts(data);
  const items = index === undefined ? saved.items : [saved.items[index]];
  return items.map((item) => {
    const choice = choices.find((c) => c.kind === item?.kind);
    const names: unknown = item?.names;
    if (
      !choice ||
      !Array.isArray(names) ||
      names.includes('') ||
      data.columns.some((c) => names.includes(c.name) && c.type === 'duration')
    )
      throw new Error('Проверьте поля и типы колонок графика.');
    const view = choice.render(names);
    if (!view) throw new Error('Проверьте поля и типы колонок графика.');
    checkChartTransfer(data, view, item.calculation);
    if (!('value' in view) && data.rows.length * (view.kind === 'combo' ? 2 : 1) > 5000)
      throw new Error('Ограничьте выборку до 5000 точек.');
    return {
      title: choice.title,
      visualization: binding(view, names),
    };
  });
}

export function convertBoard(
  steps: TransferRequest[],
  data: Table,
  name: string,
  saved: unknown,
  index?: number,
): DashboardDraft {
  const { nodes } = transferGraph(steps, 'dashboard');
  const last = nodes.at(-1)!;
  const source = { scope: 'shared' as const, node: last.id, table: last.output };
  const panels = views(data, saved, index).map((view, i) => ({
    ...view,
    id: 'panel_' + (i + 1),
    source,
  }));
  return {
    name,
    definition: {
      schema_version: 2,
      nodes,
      panels,
      items: panels.map(({ id }) => ({ panel: id })),
    },
  };
}

export function convertPanel(
  steps: TransferRequest[],
  data: Table,
  name: string,
  saved: unknown,
  index: number,
): LibraryPanelContent {
  const { nodes } = transferGraph(steps, 'dashboard');
  const last = nodes.at(-1)!;
  return {
    title: name,
    nodes,
    source: { scope: 'local', node: last.id, table: last.output },
    visualization: views(data, saved, index)[0]!.visualization,
  };
}

export function appendPanel(doc: DashboardDraft, panel: LibraryPanelContent): DashboardDraft {
  const def = doc.definition;
  const used = new Set(def.panels.map((p) => p.id));
  let i = 1;
  while (used.has('panel_' + i)) i++;
  const id = 'panel_' + i;
  return {
    ...doc,
    definition: {
      ...def,
      panels: [...def.panels, { id, ...panel }],
      items: [...(def.items ?? []), { panel: id }],
      variables: def.variables?.map((v) =>
        v.scope === 'dashboard' ? { ...v, exclude: [...(v.exclude ?? []), id] } : v,
      ),
    },
  };
}
