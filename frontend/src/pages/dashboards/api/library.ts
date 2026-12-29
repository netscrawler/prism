import { findNodeAtLocation } from 'jsonc-parser';
import { parseSource } from '../../../entities/report-draft';
import {
  createLibraryPanel,
  getLibraryPanel,
  readError,
  saveLibraryPanel,
  type LibraryPanel,
  type LibraryPanelWrite,
} from '../../../shared/api';
import type { Panel } from '../model/grid';

export function content({ title, visualization, source, nodes, static: value }: Panel) {
  return {
    title,
    static: value,
    visualization,
    nodes,
    source: source?.scope === 'local' ? { ...source, scope: 'local' as const } : undefined,
  };
}

export async function readPanel(id: string, signal: AbortSignal) {
  const result = await getLibraryPanel({ path: { id }, signal, parseAs: 'stream' });
  if (!result.response?.ok) throw readError(result);
  const etag = result.response.headers.get('ETag');
  if (!etag) throw new Error('Не удалось определить ревизию панели.');
  const raw = await result.response.text();
  const node = findNodeAtLocation(parseSource(raw), ['panel', 'nodes']);
  const panel: LibraryPanel = JSON.parse(raw);
  return { ...panel, etag, graph: node && raw.slice(node.offset, node.offset + node.length) };
}

export type Snapshot = Awaited<ReturnType<typeof readPanel>>;

export function serializePanel(body: LibraryPanelWrite, graph?: string) {
  const raw = JSON.stringify(body);
  if (!graph) return raw;
  const node = findNodeAtLocation(parseSource(raw), ['panel', 'nodes'])!;
  return raw.slice(0, node.offset) + graph + raw.slice(node.offset + node.length);
}

export async function writePanel(body: LibraryPanelWrite, graph?: string, current?: Snapshot) {
  const options = { body, bodySerializer: () => serializePanel(body, graph) };
  if (current) {
    const result = await saveLibraryPanel({
      ...options,
      path: { id: current.id },
      headers: { 'If-Match': current.etag },
    });
    if (!result.response?.ok) throw readError(result);
    return;
  }
  const result = await createLibraryPanel(options);
  if (!result.data) throw readError(result);
  return result.data.id;
}
