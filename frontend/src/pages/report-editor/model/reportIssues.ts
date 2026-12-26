import { atPointer, parseSource } from '../../../entities/report-draft';
import { fieldLabel, type FieldError } from '../../../shared/api';
import type { ReportValues } from './components';

export function reportIssues(text: string, fields?: FieldError[]) {
  if (!fields?.length) return [];
  const { nodes, parameters }: ReportValues = JSON.parse(text);
  return fields.map((field) => {
    const label = fieldLabel(field, nodes, parameters);
    let message = field.message ?? 'Проверьте значение.';
    if ((label === 'Документ' || field.code === 'unknown_field') && !message.includes('JSON'))
      message += ' Проверьте поле в JSON.';
    return {
      path: field.path ?? field.field ?? '',
      label,
      message,
    };
  });
}

// Только ошибки значений запуска привязаны к форме параметров. /dsl/params относится к документу.
export function isInputError({ path }: FieldError) {
  return path === '/period' || path?.startsWith('/params/');
}

export function unchangedIssues(original: string, current: string, issues: FieldError[]) {
  const before = parseSource(original);
  const after = parseSource(current);
  function unchanged(path: string) {
    const a = atPointer(before, path);
    const b = atPointer(after, path);
    if (!a || !b) return a === b;
    return (
      original.slice(a.offset, a.offset + a.length) === current.slice(b.offset, b.offset + b.length)
    );
  }
  return issues.filter(({ path, field, code }) => {
    const pointer = path?.replace(/^\/dsl(?=\/|$)/, '') ?? (field ? '/' + field : '');
    if (!pointer || !unchanged(pointer)) return false;
    // После перестановки одинаковое значение может принадлежать другому объекту.
    const owner = /^\/(nodes|parameters)\/\d+(?=\/|$)/.exec(pointer);
    if (!owner) return true;
    if (owner[1] === 'parameters') {
      const dependencies = ['name', 'type'];
      if (code === 'parameter_options_conflict' || code === 'param_enum') dependencies.push('enum');
      if (code === 'param_pattern') dependencies.push('pattern');
      if (code === 'param_range') dependencies.push('minimum', 'maximum');
      return dependencies.every((key) => unchanged(owner[0] + '/' + key));
    }
    const block = /^(.+\/blocks\/\d+)\//.exec(pointer);
    if (block && (!unchanged(block[1] + '/id') || !unchanged(block[1] + '/type'))) return false;
    return unchanged(owner[0] + '/id') && unchanged(owner[0] + '/component');
  });
}
