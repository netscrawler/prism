import type { EditorDictionaries } from '../../../shared/api';
import type { ReportValues } from './components';
import { layout } from './layout/rows';

export function outputs(
  text: string,
  nodes: NonNullable<ReportValues['nodes']>,
  supported: EditorDictionaries['block_formats'],
) {
  return nodes.flatMap(({ component, id }, index) => {
    if (component !== 'snk.report') return [];
    const { formats, tabs, rows } = layout(text, index);
    const all = tabs?.flatMap((t) => t.rows) ?? rows ?? [];
    if (!Array.isArray(formats) || formats.some((f) => typeof f !== 'string'))
      throw new Error('Проверьте форматы выхода в JSON.');
    const blocks = all.flatMap((row) => row.blocks);
    const blocked =
      !formats.length ||
      formats.some((format) => !blocks.some((block) => supported?.[block.type]?.includes(format)));
    return [{ id, rows: all, formats, blocked }];
  });
}
