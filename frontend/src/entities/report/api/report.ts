import { readError } from './readError';
import { getReport, type ReportOutputViewer } from '../../../shared/api';

function invalid(): never {
  throw new Error('Не удалось прочитать описание отчёта.');
}

function output(node_id: unknown, title: unknown, formats: unknown): ReportOutputViewer {
  if (
    typeof node_id !== 'string' ||
    !/^[a-z0-9_]{1,64}$/.test(node_id) ||
    typeof title !== 'string' ||
    !Array.isArray(formats) ||
    !formats.length ||
    !formats.every(
      (value) =>
        typeof value === 'string' && ['html', 'pdf', 'png', 'text', 'xlsx', 'csv'].includes(value),
    )
  )
    invalid();
  return { node_id, title, formats, dashboard: formats.includes('html') };
}

export async function readReport(id: string, full: boolean, signal: AbortSignal) {
  const { data, error, response } = await getReport({ path: { id }, signal });
  if (!data) throw readError({ error, response });
  if (typeof data.id !== 'string' || data.id.toLowerCase() !== id.toLowerCase()) invalid();
  const hasDsl = 'dsl' in data;
  if (full !== hasDsl || (hasDsl && !data.dsl)) invalid();

  const { title, name } = hasDsl ? data.dsl : data;
  if (typeof title !== 'string' || typeof name !== 'string') invalid();
  if (!hasDsl) {
    if (!Array.isArray(data.outputs)) invalid();
    const outputs = data.outputs.map((item) => output(item?.node_id, item?.title, item?.formats));
    return { title, name, active: true, archived: false, outputs };
  }
  const { active = false, nodes } = data.dsl;
  if (typeof active !== 'boolean' || typeof data.archived !== 'boolean' || !Array.isArray(nodes))
    invalid();
  const outputs: ReportOutputViewer[] = [];
  for (const node of nodes) {
    if (typeof node?.component !== 'string') invalid();
    if (node.component === 'snk.report') {
      outputs.push(output(node.id, node.properties?.title || title, node.properties?.formats));
    }
  }
  return { title, name, active, archived: data.archived, outputs };
}

export function selectOutput(outputs: ReportOutputViewer[], node?: string, file?: string) {
  if (node !== undefined) return outputs.find((o) => o.node_id === node && o.dashboard);
  if (file !== undefined) return outputs.find((o) => o.node_id === file && !o.dashboard);
  return outputs.find((o) => o.dashboard) ?? outputs[0];
}
