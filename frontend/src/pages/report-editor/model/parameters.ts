import { removeArrayItem } from './removeArrayItem';
import {
  applyEdits,
  findNodeAtLocation as at,
  modify,
  type JSONPath,
  type Node,
} from 'jsonc-parser';
import { applyEdit, parseSource } from '../../../entities/report-draft';
import { validateParameter } from '../../../features/report-parameters';
import type { ReportParameterViewer } from '../../../shared/api';

export type Kind = ReportParameterViewer['type'];
export const kinds: Record<Kind, string> = {
  string: 'Строка',
  integer: 'Целое число',
  number: 'Число',
  boolean: 'Логический',
  date: 'Дата',
  datetime: 'Дата и время',
};

export function value(node: Node, path: JSONPath): string {
  return at(node, path)?.value ?? '';
}

function entries(node: Node, path: JSONPath) {
  return at(node, path)?.children ?? [];
}

function filters(root: Node) {
  const links = new Map<string, string[]>();
  for (const node of entries(root, ['nodes'])) {
    if (value(node, ['component']) !== 'snk.report') continue;
    const layout = at(node, ['properties', 'layout']);
    if (!layout) continue;
    for (const tab of [layout, ...entries(layout, ['tabs'])]) {
      for (const row of entries(tab, ['rows'])) {
        for (const block of entries(row, ['blocks'])) {
          const click = at(block, ['on_click']);
          if (!click || value(click, ['action']) !== 'filter') continue;
          const name = value(click, ['param']);
          const path = [node, tab, block]
            .map((n) => value(n, ['id']))
            .filter(Boolean)
            .join(' / ');
          links.set(name, [...(links.get(name) ?? []), path]);
        }
      }
    }
  }
  return links;
}

function scalarType(type: Kind) {
  if (type === 'integer' || type === 'number') return 'number';
  return type === 'boolean' ? 'boolean' : 'string';
}

export function parameters(text: string) {
  const root = parseSource(text);
  const items = entries(root, ['parameters']);
  const names = items.map((p) => value(p, ['name']));
  const links = filters(root);
  const raw = (node: Node) => text.slice(node.offset, node.offset + node.length);
  const display = (node: Node) => (node.type === 'string' ? String(node.value) : raw(node));
  function set(index: number, path: JSONPath, next: unknown) {
    const target = ['parameters', index, ...path];
    const last = target.at(-1);
    if (next === undefined && typeof last === 'number') {
      return applyEdits(text, [removeArrayItem(entries(root, target.slice(0, -1)), last)]);
    }
    return applyEdits(text, modify(text, target, next, {}));
  }
  function previousSource(index: number, key: string, past: string[]) {
    let name = names[index]!;
    if (names.indexOf(name) !== names.lastIndexOf(name)) return;
    let position = index;
    const type = value(items[index]!, ['type']);
    for (let i = past.length - 1; i >= 0; i--) {
      const previous = past[i]!;
      const rows = entries(parseSource(previous), ['parameters']);
      const before = rows.map((row) => value(row, ['name']));
      const match = before.indexOf(name);
      if (match >= 0) position = match;
      else {
        // Отличаем переименование от замены параметра через JSON.
        if (!rows[position]) return;
        const renamed = applyEdits(
          previous,
          modify(previous, ['parameters', position, 'name'], name, {}),
        );
        if (renamed !== (past[i + 1] ?? text)) return;
        name = before[position]!;
      }
      const row = rows[position]!;
      if (before.indexOf(name) !== before.lastIndexOf(name) || value(row, ['type']) !== type)
        return;
      const source = at(row, [key]);
      if (source) {
        const fallback = at(row, ['default']);
        return {
          source: previous.slice(source.offset, source.offset + source.length),
          fallback: fallback && previous.slice(fallback.offset, fallback.offset + fallback.length),
        };
      }
    }
  }

  function changeSource(
    index: number,
    mode: string,
    initial: string | number | boolean,
    past: string[] = [],
  ) {
    const item = items[index]!;
    let next = text;
    for (const [key, selected, empty] of [
      ['enum', 'enum', [initial]],
      ['options_from', 'node', { node: '', field: '' }],
    ] as const) {
      const present = !!at(item, [key]);
      if (present !== (mode === selected)) {
        next = applyEdits(
          next,
          modify(next, ['parameters', index, key], present ? undefined : empty, {}),
        );
        const saved = !present && previousSource(index, key, past);
        if (saved) {
          next = applyEdit(next, '/parameters/' + index + '/' + key, saved.source);
          if (key === 'enum' && saved.fallback !== undefined) {
            if (!at(item, ['default']))
              next = applyEdits(next, modify(next, ['parameters', index, 'default'], null, {}));
            next = applyEdit(next, '/parameters/' + index + '/default', saved.fallback);
          }
        }
      }
    }
    return next;
  }

  function changeType(index: number, type: Kind) {
    const item = items[index]!;
    if (value(item, ['type']) === type) return text;
    let next = set(index, ['type'], type);
    const field = { name: names[index]!, type, required: false, has_options: false };
    for (const key of ['default', 'minimum', 'maximum', 'pattern', 'enum']) {
      const node = at(item, [key]);
      if (!node) continue;
      if (key === 'pattern' && type === 'string') continue;
      if (
        (key === 'default' ||
          (['minimum', 'maximum'].includes(key) && !['boolean', 'string'].includes(type))) &&
        node.type === scalarType(type) &&
        !validateParameter(field, display(node))
      )
        continue;
      next = applyEdits(next, modify(next, ['parameters', index, key], undefined, {}));
    }
    return next;
  }
  function scalar(index: number, path: JSONPath, type: Kind, input: string) {
    // Незавершённое число хранится строкой до ввода корректного JSON-числа.
    if (
      (type === 'integer' || type === 'number') &&
      (path[0] !== 'enum' || /^-?\d{1,19}$/.test(input)) &&
      /^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?$/.test(input)
    ) {
      const source = at(items[index]!, path) ? text : set(index, path, 0);
      return applyEdit(source, '/parameters/' + index + '/' + path.join('/'), input);
    }
    return set(index, path, input);
  }
  function move(from: number, to: number) {
    const a = items[from]!,
      b = items[to]!;
    return applyEdits(text, [
      { offset: a.offset, length: a.length, content: raw(b) },
      { offset: b.offset, length: b.length, content: raw(a) },
    ]);
  }

  function columns(id: string, table: string) {
    const source = entries(root, ['nodes']).find((n) => value(n, ['id']) === id);
    const output =
      source &&
      entries(source, ['properties', 'outputs']).find((n) => value(n, ['name']) === table);
    return output
      ? entries(output, ['columns'])
          .map((n) => value(n, ['name']))
          .filter(Boolean)
      : [];
  }

  function declaration(item: Node) {
    const name = value(item, ['name']);
    const type = value(item, ['type']) as Kind;
    const options = at(item, ['enum'])?.children;
    const errors: string[] = [];
    if (!/^[a-z][a-z0-9_]{0,63}$/.test(name)) errors.push('Формат имени [a-z][a-z0-9_]{0,63}.');
    if (['period_from', 'period_to'].includes(name))
      errors.push('Имя зарезервировано для периода.');
    if (names.indexOf(name) !== names.lastIndexOf(name)) errors.push('Имя повторяется.');
    if (!Object.hasOwn(kinds, type)) errors.push('Выберите тип параметра.');
    const ordered = ['integer', 'number', 'date', 'datetime'].includes(type);
    const enumerable = type === 'string' || type === 'integer';
    if (options && !enumerable) errors.push('Список доступен только для строк и целых чисел.');
    if (options && at(item, ['options_from']))
      errors.push('Список несовместим с вариантами из узла.');
    if (type !== 'string' && at(item, ['pattern']))
      errors.push('Шаблон доступен только для строк.');
    if (!ordered && (at(item, ['minimum']) || at(item, ['maximum'])))
      errors.push('Границы доступны только для чисел и дат.');

    const field: ReportParameterViewer = {
      name,
      type,
      required: false,
      has_options: !!at(item, ['options_from']),
    };
    function check(node: Node, label: string) {
      const input = display(node);
      const error = validateParameter(field, input);
      if (error || scalarType(type) !== node.type)
        errors.push(label + '. ' + (error ?? 'Неверный тип значения.'));
      else return input;
    }
    if (options && enumerable) {
      for (const [i, n] of options.entries()) check(n, 'Вариант ' + (i + 1));
    }
    if (ordered) {
      const min = at(item, ['minimum']),
        max = at(item, ['maximum']);
      if (min) field.minimum = check(min, 'Минимум');
      if (max) field.maximum = check(max, 'Максимум');
    }
    if (options && enumerable) field.enum = options.map(display);
    const fallback = at(item, ['default']);
    if (fallback) field.default = check(fallback, 'Умолчание');
    field.title = value(item, ['title']);
    field.description = value(item, ['description']);
    field.required = at(item, ['required'])?.value === true;
    return {
      name,
      type,
      options,
      field,
      errors,
      ordered,
      enumerable,
      dependencies: links.get(name),
      fallback,
    };
  }

  return {
    items,
    previewInputs() {
      const fields: ReportParameterViewer[] = [];
      for (const item of items) {
        const { field, errors } = declaration(item);
        if (errors.length) return;
        fields.push(field);
      }
      return {
        fields,
        presets:
          at(root, ['uses_period'])?.value === false
            ? undefined
            : ['today', 'yesterday', 'week', 'month'],
        defaultPeriod: value(root, ['default_period']) || 'today',
      };
    },
    set,
    scalar,
    move,
    changeSource,
    changeType,
    display,
    columns,
    declaration,
    add: () => set(-1, [], { name: '', type: 'string' }),
    remove: (index: number) => set(index, [], undefined),
  };
}
