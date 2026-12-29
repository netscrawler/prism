import { applyEdits, findNodeAtLocation as at, parseTree, type Edit } from 'jsonc-parser';
import { parseSource } from '../../../entities/report-draft';
import type { DashboardDraft, DashboardNodes } from '../../../shared/api';

// В графах и переменных могут быть числа точнее Number. Берём эти поля из исходного JSON.
export function serializeLayout(
  doc: DashboardDraft,
  raw: string,
  edit?: { panel: string; text: string },
) {
  const text = JSON.stringify(doc);
  const source = at(parseTree(raw)!, ['definition'])!;
  const target = at(parseTree(text)!, ['definition'])!;
  const edits: Edit[] = [];
  function preserve(path: (string | number)[], original = path, panel?: string) {
    const node = at(source, original);
    const dest = at(target, path);
    if (!dest) return;
    if (edit && edit.panel === panel) {
      edits.push({ offset: dest.offset, length: dest.length, content: edit.text });
      return;
    }
    if (!node) return;
    const content = raw.slice(node.offset, node.offset + node.length);
    if (
      panel === undefined &&
      JSON.stringify(JSON.parse(content)) !== JSON.stringify(doc.definition.variables)
    )
      return;
    edits.push({ offset: dest.offset, length: dest.length, content });
  }
  preserve(['nodes'], ['nodes'], '');
  preserve(['variables']);
  const panels = at(source, ['panels'])?.children ?? [];
  const indices = new Map(panels.map((panel, i) => [at(panel, ['id'])?.value, i]));
  doc.definition.panels.forEach((panel, i) => {
    const index = indices.get(panel.id);
    if (panel.nodes) preserve(['panels', i, 'nodes'], ['panels', index ?? -1, 'nodes'], panel.id);
  });
  return applyEdits(text, edits);
}

export function graphText(raw: string, panel: string) {
  const definition = at(parseTree(raw)!, ['definition'])!;
  const owner = panel
    ? at(definition, ['panels'])?.children?.find((p) => at(p, ['id'])?.value === panel)
    : definition;
  const node = owner && at(owner, ['nodes']);
  return node ? raw.slice(node.offset, node.offset + node.length) : '[]';
}

export function editGraph(doc: DashboardDraft, raw: string, panel: string, text: string) {
  const root = parseSource(text);
  if (root.type !== 'array' || root.children?.some((n) => n.type !== 'object'))
    throw new Error('Укажите массив узлов в формате JSON.');
  const nodes: DashboardNodes = JSON.parse(text);
  const definition = { ...doc.definition };
  if (panel)
    definition.panels = definition.panels.map((p) => (p.id === panel ? { ...p, nodes } : p));
  else definition.nodes = nodes;
  const next = { ...doc, definition };
  return { doc: next, raw: serializeLayout(next, raw, { panel, text }) };
}

export function outputs(nodes: DashboardNodes = []): { node: string; table: string }[] {
  return nodes.flatMap((item) => {
    if (!item || typeof item !== 'object' || !('id' in item) || typeof item.id !== 'string')
      return [];
    const node = item.id;
    if ('component' in item && item.component === 'qa.assert') return [];
    if ('component' in item && item.component === 'xf.lua') {
      const props = 'properties' in item && item.properties;
      if (props && typeof props === 'object' && 'outputs' in props && Array.isArray(props.outputs))
        return props.outputs.flatMap((o) =>
          typeof o?.name === 'string' && o.name ? [{ node, table: o.name }] : [],
        );
      return [];
    }
    return [
      { node, table: 'output' in item && typeof item.output === 'string' ? item.output : node },
    ];
  });
}
