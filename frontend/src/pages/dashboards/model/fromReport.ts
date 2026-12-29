import { findNodeAtLocation } from 'jsonc-parser';
import { parseSource } from '../../../entities/report-draft';
import type { DashboardItems } from '../../../shared/api';
import type { Definition, Panel } from './grid';
import { editGraph, outputs } from './serialize';

type Block = {
  id: string;
  type: string;
  w: number;
  height_px?: number;
  title?: string;
  table: string;
  text: string;
  field: string;
  label: string;
  kind: string;
  x: string;
  y: string;
  size: string;
  value: string;
  parent?: string;
  source: string;
  target: string;
  min: number;
  max: number;
  series?: { field: string; as: 'bar' | 'line' }[];
};
type Row = { blocks: Block[] };
type ReportNode = {
  id: string;
  component: string;
  inputs?: string[];
  properties: { layout: { rows?: Row[]; tabs?: { id: string; rows: Row[] }[] } };
};

function chart(block: Block, warnings: Set<string>): Panel['visualization'] {
  const { kind, x, y, value, series, label } = block;
  switch (kind) {
    case 'pie':
    case 'doughnut':
      return { kind, x: label, y: value };
    case 'scatter':
      return { kind, x, y };
    case 'bubble':
      return { kind, x, y, size: block.size };
    case 'heatmap':
      return { kind, x, y, value };
    case 'treemap':
      if (block.parent) return { kind, x: block.parent, y: label, value };
      break;
    case 'sankey':
      return { kind, x: block.source, y: block.target, value };
    case 'gauge':
      return { kind, y: value, min: block.min, max: block.max };
    case 'line':
    case 'combo':
    case 'bar':
    case 'area':
      if (!series || series.length > 20) break;
      if (kind === 'line' && series.length === 1) return { kind, x, y: series[0]!.field };
      if (kind === 'line' || kind === 'combo')
        return {
          kind: 'combo',
          x,
          series: series.map(({ field, as }) => ({ field, as: kind === 'line' ? 'line' : as })),
        };
      return { kind, x, series: series.map(({ field }) => ({ field })) };
  }
  warnings.add(
    'Панель «' + block.id + '» будет таблицей. Настройки графика ' + kind + ' не поддерживаются.',
  );
  return { kind: 'table' };
}

function identifier(id: string, used: Set<string>, prefix: string) {
  let index = used.size + 1;
  let next = id;
  while (!/^[a-z0-9_]{1,64}$/.test(next) || used.has(next)) next = prefix + index++;
  used.add(next);
  return next;
}

function panelContent(
  block: Block,
  inputs: Map<string, string>,
  warnings: Set<string>,
): Omit<Panel, 'id'> {
  const { type, table } = block;
  if (type === 'divider') return { static: { kind: 'divider' } };
  if (type === 'text' || type === 'heading') {
    if (type === 'heading') warnings.add('Заголовки станут текстовыми панелями.');
    if (block.text.includes('{')) warnings.add('Подстановки в тексте останутся обычным текстом.');
    return { static: { kind: 'text', content: block.text } };
  }
  const node = inputs.get(table);
  if (!node)
    throw new Error(
      'Для таблицы «' + table + '» нет объявленного выхода. Проверьте входы узла отчёта.',
    );
  const source = { scope: 'shared' as const, node, table };
  if (type === 'metric') {
    warnings.add(
      'В показателях сохранится основное значение без формата, сравнения и мини-графика.',
    );
    return { source, title: block.label, visualization: { kind: 'stat', y: block.field } };
  }
  if (type === 'chart')
    warnings.add(
      'Проверьте серии графиков. Оформление, пороги и разбиение по колонке не переносятся.',
    );
  else warnings.add('Таблицы покажут все колонки без группировок, сортировки и оформления отчёта.');
  return {
    source,
    title: block.title,
    visualization: type === 'chart' ? chart(block, warnings) : { kind: 'table' },
  };
}

export function fromReport(text: string) {
  const rawNodes = findNodeAtLocation(parseSource(text), ['nodes'])?.children ?? [];
  const report = JSON.parse(text);
  const nodes: ReportNode[] = report.nodes;
  const sinks = nodes.filter((node) => node.component === 'snk.report');
  const graph = nodes.flatMap((node, i) => {
    if (node.component === 'snk.report') return [];
    const { offset, length } = rawNodes[i]!;
    return text.slice(offset, offset + length);
  });
  const definition: Definition = { schema_version: 2, panels: [] };
  const warnings = new Set<string>(['Оформление страницы и действия по клику не переносятся.']);
  if (report.parameters?.length || report.uses_period !== false)
    warnings.add('Параметры и период отчёта не перенесены. Проверьте их использование в запросах.');
  const panelIDs = new Set<string>();
  const tabIDs = new Set<string>();
  const tables = outputs(nodes);
  for (const sink of sinks) {
    const { rows, tabs } = sink.properties.layout;
    const inputs = new Map(
      tables
        .filter(({ node }) => sink.inputs?.includes(node))
        .map(({ node, table }) => [table, node]),
    );
    for (const tab of tabs ?? [{ id: sink.id, rows: rows! }]) {
      const items: DashboardItems = [];
      if (tabs || sinks.length > 1) {
        const id = identifier(tab.id, tabIDs, 'tab');
        (definition.tabs ??= []).push({ id, items });
        warnings.add('Названия вкладок заменены их идентификаторами.');
      } else definition.items = items;
      let y = 0;
      for (const row of tab.rows) {
        if (y > 999) throw new Error('В макете слишком много строк для сетки дашборда.');
        let x = 0;
        let height = 0;
        for (const block of row.blocks) {
          const { type, w } = block;
          const id = identifier(block.id, panelIDs, 'panel');
          // В сетке 66 пикселей на строку и 10 на промежуток.
          const h = block.height_px
            ? Math.ceil((block.height_px + 10) / 76)
            : type === 'divider'
              ? 1
              : 4;
          definition.panels.push({
            id,
            layout: { x, y, w, h },
            ...panelContent(block, inputs, warnings),
          });
          items.push({ panel: id });
          height = Math.max(height, h);
          x += w;
        }
        y += height;
      }
    }
  }
  if (!definition.panels.length) throw new Error('В отчёте нет блоков макета для переноса.');
  // Узлы содержат числа точнее Number, поэтому берём исходные фрагменты DSL.
  const draft = { name: report.title || report.name, definition };
  const { raw } = editGraph(draft, JSON.stringify(draft), '', '[' + graph.join(',') + ']');
  return { raw, warnings: [...warnings] };
}
