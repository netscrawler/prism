import { applyEdits, findNodeAtLocation as at, parseTree, type Edit } from 'jsonc-parser';
import type { DashboardDraft } from '../../../shared/api';

// В графах и переменных могут быть числа точнее Number. Берём эти поля из исходного JSON.
export function serializeLayout(doc: DashboardDraft, raw: string) {
  const text = JSON.stringify(doc);
  const source = at(parseTree(raw)!, ['definition'])!;
  const target = at(parseTree(text)!, ['definition'])!;
  const edits: Edit[] = [];
  function preserve(path: (string | number)[], original = path) {
    const node = at(source, original);
    const dest = at(target, path);
    if (node && dest)
      edits.push({
        offset: dest.offset,
        length: dest.length,
        content: raw.slice(node.offset, node.offset + node.length),
      });
  }
  preserve(['nodes']);
  preserve(['variables']);
  const panels = at(source, ['panels'])?.children ?? [];
  const indices = new Map(panels.map((panel, i) => [at(panel, ['id'])?.value, i]));
  doc.definition.panels.forEach((panel, i) => {
    const index = indices.get(panel.id);
    if (panel.nodes && index !== undefined)
      preserve(['panels', i, 'nodes'], ['panels', index, 'nodes']);
  });
  return applyEdits(text, edits);
}
