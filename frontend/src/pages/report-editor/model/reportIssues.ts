import { atPointer, luaOutputConflict, parseSource } from '../../../entities/report-draft';
import { fieldLabel, type FieldError } from '../../../shared/api';
import { limitHint, type Schema } from './schema';
import {
  identifierKey,
  orderedFills,
  subtotals,
  windowOperations,
  type ReportValues,
} from './components';

export const reportNameHint =
  'Введите техническое имя длиной 1–64 символа. Допустимы A–Z, a–z, цифры 0–9, точка, дефис и подчёркивание. Например, sales_2026. Русское название укажите в поле «Заголовок».';

export function reportIssues(
  text: string,
  fields?: FieldError[],
  properties?: Record<string, Schema>,
) {
  if (!fields?.length) return [];
  const { nodes, parameters }: ReportValues = JSON.parse(text);
  return fields.map((field) => {
    const label = fieldLabel(field, nodes, parameters);
    let message = field.message ?? 'Проверьте значение.';
    const path = (field.path ?? '').replace(/^\/dsl(?=\/)/, '');
    const pattern = /^\/nodes\/(\d+)\/properties\/(pattern|replacement)$/.exec(path);
    if (pattern) {
      const component = nodes?.[Number(pattern[1])]?.component;
      if (pattern[2] === 'replacement' && component === 'xf.regex')
        message =
          'Введите до 1024 символов без нулевого символа. Используйте \\0 для совпадения, \\1–\\9 для существующих групп и \\\\ для обратной косой черты.';
      if (pattern[2] === 'pattern' && component?.startsWith('xf.regex'))
        message = 'Проверьте синтаксис RE2. Введите от 1 до 1024 символов без нулевого символа.';
      if (pattern[2] === 'pattern' && component === 'xf.format')
        message =
          'Укажите шаблон до 4096 байт без нулевого символа. Допустима одна подстановка с шириной и точностью до 1024.';
    }
    if (path.endsWith('/properties/group_index') && field.code === 'invalid_schema')
      message = 'Введите 0 или номер существующей группы от 1 до 9.';
    if (path.endsWith('/properties/group_names') && field.code === 'invalid_schema')
      message =
        'Укажите разные непустые имена через запятую, до 1024 символов без нулевого символа. Имён не может быть больше, чем групп.';
    const parts = /^\/nodes\/(\d+)\/properties\/(delimiter|output_columns)$/.exec(path);
    if (
      parts &&
      nodes?.[Number(parts[1])]?.component === 'xf.text.tocolumns' &&
      (field.code === 'invalid_schema' || field.code === 'required_field')
    )
      message =
        parts[2] === 'delimiter'
          ? 'Введите от 1 до 1024 символов без нулевого символа.'
          : 'Укажите разные непустые имена через запятую, до 1024 символов без нулевого символа.';
    if (field.code === 'format_empty') {
      const match = /^\/nodes\/(\d+)\/properties\/formats\/(\d+)$/.exec(path);
      const formats = match && nodes?.[Number(match[1])]?.properties?.formats;
      const format = match && Array.isArray(formats) && formats[Number(match[2])];
      if (typeof format === 'string')
        message = `Формат ${format.toUpperCase()} не поддерживает ни одного блока отчёта.`;
    }
    if (
      path.endsWith('/properties/quantile') &&
      (field.code === 'invalid_schema' || field.code === 'required_field')
    )
      message = 'Введите число от 0 до 1 включительно.';
    if (
      path.endsWith('/properties/gap') &&
      (field.code === 'invalid_schema' || field.code === 'required_field')
    )
      message = 'Введите число больше нуля.';
    const keys = /^\/nodes\/(\d+)\/properties\/group_by$/.exec(path);
    if (
      keys &&
      (field.code === 'invalid_schema' || field.code === 'required_field') &&
      subtotals.has(nodes?.[Number(keys[1])]?.component ?? '')
    )
      message = 'Укажите от 1 до 6 разных ключей группировки.';
    const order = /^\/nodes\/(\d+)\/properties\/(order_by|count|offset|buckets)$/.exec(path);
    if (order && (field.code === 'invalid_schema' || field.code === 'required_field')) {
      const component = nodes?.[Number(order[1])]?.component;
      if (
        order[2] === 'order_by' &&
        (component === 'xf.sort' ||
          component === 'xf.rank.filter' ||
          component === 'xf.cumulative' ||
          Object.hasOwn(windowOperations, component ?? '') ||
          orderedFills.has(component ?? ''))
      )
        message = 'Добавьте хотя бы один ключ сортировки.';
      if (order[2] === 'offset') message = 'Введите целое число от 0 до 100 000.';
      if (order[2] === 'buckets') message = 'Введите целое число от 1 до 100 000.';
      if (order[2] === 'count' && component === 'xf.dt.bin')
        message = 'Введите целое число от 1 до 100 000 000.';
      if (order[2] === 'count' && component === 'xf.text.repeat')
        message = 'Введите целое число от 0 до 1 048 576.';
      if (order[2] === 'count' && component === 'xf.rank.filter')
        message = 'Введите целое число от 1 до 2 147 483 647.';
    }
    if (properties) message = limitHint(properties, path) ?? message;
    if (field.code === 'invalid_schema' && path === '/name') message = reportNameHint;
    if ((label === 'Документ' || field.code === 'unknown_field') && !message.includes('JSON'))
      message += ' Проверьте поле в JSON.';
    return {
      path: field.path ?? field.field ?? '',
      field: field.field,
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
  function tableSourceChanged(node: string, side: string) {
    const name = atPointer(after, side)?.value;
    function declares(root: typeof before, id: string) {
      const parent = atPointer(root, '/nodes')?.children?.find(
        (input) => atPointer(input, '/id')?.value === id,
      );
      if (!parent) return;
      if (atPointer(parent, '/component')?.value === 'xf.lua')
        return atPointer(parent, '/properties/outputs')?.children?.some(
          (output) => atPointer(output, '/name')?.value === name,
        );
      return (atPointer(parent, '/output')?.value ?? id) === name;
    }
    return atPointer(after, node + '/inputs')?.children?.some(
      ({ value }) => declares(before, value) !== declares(after, value),
    );
  }
  return issues.filter(({ path, field, code }) => {
    const pointer = path?.replace(/^\/dsl(?=\/|$)/, '') ?? (field ? '/' + field : '');
    if (!pointer || !unchanged(pointer)) return false;
    // После перестановки одинаковое значение может принадлежать другому объекту.
    const owner = /^\/(nodes|parameters)\/(\d+)(?=\/|$)/.exec(pointer);
    if (!owner) return true;
    if (owner[1] === 'parameters') {
      const dependencies = ['name', 'type'];
      if (code === 'parameter_options_conflict' || code === 'param_enum') dependencies.push('enum');
      if (code === 'param_pattern') dependencies.push('pattern');
      if (code === 'param_range') dependencies.push('minimum', 'maximum');
      return dependencies.every((key) => unchanged(owner[0] + '/' + key));
    }
    if (
      pointer === owner[0] + '/properties/order_by' &&
      !unchanged(owner[0] + '/properties/columns')
    )
      return false;
    const column = /^(.*\/properties\/aggregations\/\d+)\/column$/.exec(pointer);
    if (column && !unchanged(column[1] + '/func')) return false;
    const props = owner[0] + '/properties/';
    if (pointer === props + 'group_index' && !unchanged(props + 'group_names')) return false;
    if (
      (pointer === props + 'group_index' ||
        pointer === props + 'group_names' ||
        pointer === props + 'replacement') &&
      !unchanged(props + 'pattern')
    )
      return false;
    const lookup = /\/properties\/lookups\/(\d+)\/table$/.exec(pointer);
    if (pointer === props + 'lookups' && !unchanged(owner[0] + '/inputs')) return false;
    const selection = /\/properties\/tables(?:\/(\d+))?$/.exec(pointer);
    if (lookup || selection || pointer === props + 'main_table') {
      if (!unchanged(owner[0] + '/inputs')) return false;
      if (code === 'unknown_table' && tableSourceChanged(owner[0], pointer)) return false;
      if (code === 'duplicate_reference') {
        const previous = lookup ? [props + 'main_table'] : [];
        const list = props + (lookup ? 'lookups' : 'tables');
        const index = Number(lookup?.[1] ?? selection?.[1]);
        const items = atPointer(after, list)?.children ?? [];
        for (let i = 0; i < items.length && i <= index; i++) {
          previous.push(list + '/' + i + (lookup ? '/table' : ''));
        }
        if (previous.some((side) => !unchanged(side) || tableSourceChanged(owner[0], side)))
          return false;
      }
    }
    if (/\/properties\/fields\/\d+\/table$/.test(pointer) && code === 'unknown_table') {
      const name = atPointer(after, pointer)?.value;
      if (
        name === atPointer(after, props + 'main_table')?.value ||
        atPointer(after, props + 'lookups')?.children?.some(
          (item) => atPointer(item, '/table')?.value === name,
        )
      )
        return false;
    }
    if (/\/properties\/(left|right)_table$/.test(pointer)) {
      if (!unchanged(owner[0] + '/inputs')) return false;
      if (
        (code === 'unknown_table' || code === 'duplicate_reference') &&
        tableSourceChanged(owner[0], pointer)
      )
        return false;
      const left = owner[0] + '/properties/left_table';
      if (
        code === 'duplicate_reference' &&
        (!unchanged(left) || tableSourceChanged(owner[0], left))
      )
        return false;
    }
    const duplicate =
      /^(.*\/properties\/(?:columns|order_by|group_by|(?:lookups\/\d+\/)?keys|fields))\/(\d+)(\/(?:left|right|name))?$/.exec(
        pointer,
      );
    if (code === 'duplicate_reference' && duplicate) {
      function comparable(value: unknown) {
        return duplicate?.[3] === '/name' && typeof value === 'string'
          ? identifierKey(value)
          : value;
      }
      const item = atPointer(after, pointer);
      const list = atPointer(after, duplicate[1]!);
      if (
        !item ||
        !list?.children?.some(
          (other, index) =>
            index < Number(duplicate[2]) &&
            comparable(atPointer(other, duplicate[3] ?? '')?.value) === comparable(item.value),
        )
      )
        return false;
    }
    if (code === 'format_empty' && !unchanged(owner[0] + '/properties/layout')) return false;
    if (code === 'duplicate_output_name') {
      const node = atPointer(after, owner[0]);
      if (!node || luaOutputConflict(node, Number(owner[2]))?.path !== pointer) return false;
    }
    const block = /^(.+\/blocks\/\d+)\//.exec(pointer);
    if (block && (!unchanged(block[1] + '/id') || !unchanged(block[1] + '/type'))) return false;
    return unchanged(owner[0] + '/id') && unchanged(owner[0] + '/component');
  });
}
