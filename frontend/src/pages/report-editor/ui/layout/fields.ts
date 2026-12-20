import { unsupported, type ReportValues } from '../../model/components';
import type { EditorDictionaries } from '../../../../shared/api';
import type { Schema } from '../../model/schema';
type Path = (string | number)[];
export type BlockProps = {
  block: Record<string, unknown>;
  tables: string[];
  report: ReportValues;
  fieldTypes: Map<string, Map<string, string>>;
  fieldsByTable: Map<string, string[]>;
  hints: string[];
  readOnly: boolean;
  dictionaries: EditorDictionaries;
  defs: Record<string, Schema>;
  set: (path: Path, value: unknown, typing?: boolean) => void;
  move: (path: Path, from: number, to: number) => void;
  patch: (path: Path, changes: Record<string, unknown>) => void;
};

export function validFields(block: Record<string, unknown>, defs: Record<string, Schema>) {
  if (block.type === 'chart') {
    const chart = defs.block?.oneOf?.find((item) => item.then?.properties?.kind)?.then;
    return (
      !!chart &&
      (block.kind === undefined ||
        chart.properties?.kind?.enum?.includes(String(block.kind)) === true) &&
      !unsupported(block, chart, 'block', defs)
    );
  }
  const schema = defs.block?.oneOf?.find(
    (item) => item.then?.properties?.type?.const === block.type,
  )?.then;
  if (!schema || unsupported(block, schema, 'block', defs)) return false;
  // Черновик может не содержать обязательных полей. Для шкалы нужны сами точки цвета.
  return !(block.conditional as { scale?: { stops?: string[] } }[] | undefined)?.some(
    (rule) => rule.scale && ![2, 3].includes(rule.scale.stops?.length ?? 0),
  );
}
