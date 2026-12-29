import { applyEdits, modify, findNodeAtLocation } from 'jsonc-parser';
import { parseSource } from '../../../entities/report-draft';
import type { DatasetDraft } from '../../../shared/api';

export type Definition = DatasetDraft['definition'];
export type Edit = [string[], unknown];

export function patch(text: string, ...edits: Edit[]) {
  for (const [path, value] of edits) text = applyEdits(text, modify(text, path, value, {}));
  return text;
}

function rowsNode(text: string, path: string[]) {
  return findNodeAtLocation(parseSource(text), path)!;
}
export function rowsText(text: string, path: string[]): string {
  const node = rowsNode(text, path);
  return node.type === 'string' ? node.value : text.slice(node.offset, node.offset + node.length);
}
export function replaceRows(text: string, path: string[], value: string) {
  // Незаконченный JSON остаётся строкой до исправления, в том числе при смене вкладки.
  try {
    if (parseSource(value).type === 'array') {
      const node = rowsNode(text, path);
      return text.slice(0, node.offset) + value + text.slice(node.offset + node.length);
    }
  } catch {
    /* Ввод продолжается. */
  }
  return patch(text, [path, value]);
}

function positive(value?: number) {
  return Number.isInteger(value) && value! > 0 && value! <= 2147483647;
}
export function refreshIssue(text: string): string {
  const { cache, materialization: m, retention }: Definition = JSON.parse(text);
  if (cache && !positive(cache.ttl_seconds)) return 'Укажите TTL от 1 до 2147483647 секунд.';
  const mode = cache ?? m;
  if (
    mode?.on_error === 'last_success' &&
    (!positive(mode.max_age_seconds) || mode.max_age_seconds! <= (cache?.ttl_seconds ?? 0))
  )
    return cache
      ? 'Предельный возраст должен превышать TTL и составлять не более 2147483647 секунд.'
      : 'Укажите предельный возраст от 1 до 2147483647 секунд.';
  if (retention && !Object.values(retention).every(positive))
    return 'Ограничения истории должны быть целыми числами от 1 до 2147483647.';
  if (!m) return '';
  if (m.dataset) {
    if (!m.dataset.dataset_id || !m.dataset.table) return 'Укажите набор и таблицу для комбинаций.';
    if (m.dataset.version !== undefined && !positive(m.dataset.version))
      return 'Укажите номер версии от 1 до 2147483647.';
  } else {
    const rows = m.dictionary?.rows ?? m.combinations;
    if (
      !Array.isArray(rows) ||
      !rows.length ||
      rows.some(
        (row) =>
          !row ||
          Array.isArray(row) ||
          typeof row !== 'object' ||
          Object.values(row).some(
            (value) => !['number', 'string', 'boolean'].includes(typeof value),
          ),
      )
    )
      return 'Укажите непустой массив объектов JSON со строками, числами или логическими значениями.';
  }
  const columns = m.dataset?.columns ?? m.dictionary?.columns;
  if (columns && !Object.keys(columns).length)
    return 'Сопоставьте хотя бы один параметр колонке источника.';
  for (const [table, config] of Object.entries(m.incremental ?? {})) {
    if (!config.cursor) return 'Выберите колонку позиции для ' + table + '.';
    if (config.mode === 'upsert' && !config.key) return 'Выберите ключ для ' + table + '.';
  }
  return '';
}
