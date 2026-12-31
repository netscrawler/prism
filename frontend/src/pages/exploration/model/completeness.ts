import type { GetExplorationResultResponse as Snapshot } from '../../../shared/api';

const labels = {
  complete: 'Результат полный',
  truncated: 'Результат усечён',
  unknown: 'Полнота неизвестна',
};

export function resultSummary({ completeness, rows, row_limit }: Snapshot) {
  const limit = row_limit === undefined ? '' : ' · Лимит ' + row_limit;
  return labels[completeness ?? 'unknown'] + ' · Получено ' + rows.length + limit;
}

export function exportSuffix(...sources: Snapshot[]) {
  if (sources.some((source) => source.completeness === 'truncated')) return '-truncated';
  return sources.every((source) => source.completeness === 'complete') ? '' : '-unknown';
}
