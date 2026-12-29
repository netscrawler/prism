import { applyEdits, findNodeAtLocation, parseTree } from 'jsonc-parser';
import {
  createDataset,
  publishDataset,
  queryDataset,
  readError,
  type DatasetColumn,
  type DatasetDraft,
} from '../../../shared/api';
import { editGraph, graphText } from '../model/serialize';
import type { Panel } from '../model/grid';
import { type loadDraft, saveDraft } from './draft';

type Snapshot = Awaited<ReturnType<typeof loadDraft>>;

export async function extractPanel(
  base: Snapshot,
  panel: Panel,
  name: string,
  columns: DatasetColumn[],
) {
  const source = base.doc.definition.panels.find((p) => p.id === panel.id)?.source;
  if (source?.scope !== 'local') throw new Error('Выберите выход локального графа.');
  const { node, table } = source;
  const raw = graphText(base.raw, panel.id);
  const body: DatasetDraft = {
    name,
    definition: { schema_version: 2, nodes: JSON.parse(raw), outputs: [{ node, table, columns }] },
  };
  const text = JSON.stringify(body);
  const target = findNodeAtLocation(parseTree(text)!, ['definition', 'nodes'])!;
  const created = await createDataset({
    body,
    bodySerializer: () =>
      applyEdits(text, [{ offset: target.offset, length: target.length, content: raw }]),
  });
  if (!created.data) throw readError(created);
  const datasetId = created.data.id;
  const revision = created.response?.headers.get('ETag');

  return { datasetId, revision, name };
}

export type Extraction = Awaited<ReturnType<typeof extractPanel>> & { version?: number };

export async function publish({ datasetId, revision }: Extraction) {
  if (!revision) throw new Error('Не удалось определить ревизию набора.');
  const result = await publishDataset({
    path: { id: datasetId },
    headers: { 'If-Match': revision },
  });
  if (!result.data) throw readError(result);
  return result.data.version;
}

export async function replace(
  id: string,
  base: Snapshot,
  panel: Panel,
  datasetId: string,
  version: number,
) {
  const { node, table } = panel.source!;
  const replacement = [
    {
      id: node,
      component: 'src.dataset',
      output: table,
      properties: { dataset_id: datasetId, table, version },
    },
  ];
  const updated = editGraph(base.doc, base.raw, panel.id, JSON.stringify(replacement));
  // Публикация проверяет описание, а выполнение сверяет фактические колонки с ним.
  const check = await queryDataset({ path: { id: datasetId }, body: { version, table } });
  if (!check.data) throw readError(check);
  if (check.data.version !== version || check.data.table !== table)
    throw new Error('Получена другая таблица или версия набора.');
  await saveDraft(id, { ...base, raw: updated.raw }, updated.doc);
}
