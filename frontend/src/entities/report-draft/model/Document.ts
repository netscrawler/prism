import type { ObjectActions } from '../../../shared/api';
import {
  findNodeAtLocation,
  format,
  parseTree,
  visit,
  type Node,
  type ParseError,
} from 'jsonc-parser';

export function formatJson(source: string) {
  let valid = true;
  function invalid() {
    valid = false;
  }
  try {
    visit(source, { onError: invalid }, { disallowComments: true });
  } catch (error) {
    // У глубоко вложенного ввода может закончиться стек обхода.
    if (!(error instanceof RangeError)) throw error;
    valid = false;
  }
  const edits = valid ? format(source, undefined, { insertSpaces: true, tabSize: 2 }) : [];
  let text = '';
  let start = 0;
  for (const edit of edits) {
    text += source.slice(start, edit.offset) + edit.content;
    start = edit.offset + edit.length;
  }
  text += source.slice(start);
  function position(offset: number, end = false) {
    let result = offset;
    for (const edit of edits) {
      if (edit.offset > offset || (end && edit.offset === offset)) break;
      result += edit.content.length - Math.min(edit.length, offset - edit.offset);
    }
    // textarea считает CRLF одним символом.
    return text.slice(0, result).replace(/\r\n/g, '\n').length;
  }
  return { text: text.replace(/\r\n?/g, '\n'), position };
}

export type Base = {
  actions?: ObjectActions;
  id?: string;
  text: string;
  version?: string;
  revision?: string;
  etag?: string;
  active?: boolean;
  archived?: boolean;
};
export function reportHeaders(id?: string, draft?: string): Record<string, string> {
  const headers: Record<string, string> = {};
  if (id) headers['X-Report-ID'] = id;
  if (draft) headers['X-Report-Draft'] = draft;
  return headers;
}

type BufferSnapshot = {
  value: string;
  start: number;
  end: number;
  direction: HTMLTextAreaElement['selectionDirection'];
};

export type Draft = {
  connectionDraft?: string;
  base: Base;
  text: string;
  buffer: string;
  bufferHistory?: { past: BufferSnapshot[]; future: BufferSnapshot[] };
  edit: number;
  past: string[];
  future: string[];
  owner: string;
  group?: string;
  transfer?: { etag?: string; choices: Map<string, string> };
};
export type Action =
  | { type: 'connectionDraft'; id: string }
  | { type: 'transfer'; value?: Draft['transfer'] }
  | { type: 'access'; before: Base; after: Base; owner: string }
  | { type: 'saved'; snapshot: Draft; base: Base }
  | { type: 'open'; base: Base; owner: string }
  | { type: 'clear' | 'undo' | 'redo' | 'reset' }
  | { type: 'buffer'; text: string; history?: Draft['bufferHistory'] }
  | { type: 'commit'; text: string; group?: string };

export function newBase(): Base {
  return {
    text: JSON.stringify(
      { schema_version: 2, name: '', title: '', active: false, evaluation: 'true', nodes: [] },
      null,
      2,
    ),
  };
}

export function dirty(d: Draft) {
  return !!d.connectionDraft || d.text !== d.base.text || d.buffer !== d.text;
}

function initialDraft(base: Base, owner: string, edit: number): Draft {
  return { base, owner, text: base.text, buffer: base.text, edit, past: [], future: [] };
}

export function reducer(state: Draft | null, action: Action): Draft | null {
  if (action.type === 'clear') return null;
  if (action.type === 'open') return initialDraft(action.base, action.owner, 0);
  if (!state || state.base.archived) return state;
  const { text, buffer, past, future, base } = state;
  const edit = state.edit + 1;
  switch (action.type) {
    case 'connectionDraft':
      return { ...state, connectionDraft: action.id };
    case 'transfer':
      return { ...state, transfer: action.value };
    case 'access': {
      const { before, after } = action;
      if (
        state.owner !== action.owner ||
        !base.id ||
        base.id !== before.id ||
        base.id !== after.id ||
        base.version !== before.version ||
        base.version !== after.version ||
        base.revision !== before.revision ||
        base.etag !== before.etag
      )
        return state;
      return {
        ...state,
        base: { ...base, actions: after.actions, revision: after.revision, etag: after.etag },
      };
    }
    case 'saved': {
      if (action.snapshot.base !== base || action.snapshot.owner !== state.owner) return state;
      const accepted = text === action.snapshot.text ? action.base.text : text;
      return {
        ...state,
        base: action.base,
        connectionDraft: undefined,
        past: base.id ? past : accepted === action.base.text ? [] : [action.base.text],
        future: base.id ? future : [],
        text: accepted,
        buffer: buffer === text ? accepted : buffer,
        bufferHistory: buffer === text && accepted !== text ? undefined : state.bufferHistory,
        edit,
        group: undefined,
      };
    }
    case 'buffer':
      return buffer === action.text
        ? state
        : { ...state, buffer: action.text, bufferHistory: action.history, group: undefined, edit };
    case 'commit': {
      const next = action.text;
      if (text === next)
        return buffer === next ? state : { ...state, buffer: next, bufferHistory: undefined, edit };
      const grouped = action.group !== undefined && state.group === action.group;
      const restored = grouped && past.at(-1) === next;
      return {
        ...state,
        text: next,
        buffer: next,
        bufferHistory: undefined,
        edit,
        past: restored ? past.slice(0, -1) : grouped ? past : [...past, text],
        future: [],
        group: restored ? undefined : action.group,
      };
    }
    case 'undo':
    case 'redo': {
      const undo = action.type === 'undo';
      const next = (undo ? past : future).at(-1);
      if (next === undefined || text !== buffer) return state;
      return {
        ...state,
        text: next,
        buffer: next,
        bufferHistory: undefined,
        edit,
        group: undefined,
        past: undo ? past.slice(0, -1) : [...past, text],
        future: undo ? [...future, text] : future.slice(0, -1),
      };
    }
    case 'reset':
      return initialDraft(base, state.owner, edit);
  }
}

function problem(text: string, offset: number, message: string): never {
  const lines = text.slice(0, offset).split(/\r\n?|\n/);
  const line = lines.length;
  const column = lines.at(-1)!.length + 1;
  throw Object.assign(new Error(`${message} Строка ${line}, столбец ${column}.`), { line, column });
}

export function parseSource(text: string): Node {
  const errors: ParseError[] = [];
  const root = parseTree(text, errors, { disallowComments: true });
  if (!root || errors.length) problem(text, errors[0]?.offset ?? 0, 'Ошибка синтаксиса JSON.');
  function check(node: Node) {
    if (node.type === 'object') {
      const seen = new Set<string>();
      for (const member of node.children ?? []) {
        const name = member.children?.[0]?.value;
        if (seen.has(name)) problem(text, member.offset, 'Повтор ключа в объекте.');
        seen.add(name);
      }
    }
    node.children?.forEach(check);
  }
  check(root);
  return root;
}

export function inspect(text: string) {
  return inspectNode(parseSource(text));
}

export function inspectNode(root: Node) {
  const name = findNodeAtLocation(root, ['name']);
  const title = findNodeAtLocation(root, ['title']);
  const active = findNodeAtLocation(root, ['active']);
  const nodes = findNodeAtLocation(root, ['nodes']);
  if (
    root.type !== 'object' ||
    (nodes && (nodes.type !== 'array' || nodes.children?.some((n) => n.type !== 'object')))
  )
    throw new Error('Ожидается объект отчёта с массивом объектов nodes.');
  if (
    (name && name.type !== 'string') ||
    (title && title.type !== 'string') ||
    (active && active.type !== 'boolean')
  )
    throw new Error('Поля name и title должны быть строками, active — логическим значением.');
  return {
    name: String(name?.value ?? ''),
    title: String(title?.value ?? ''),
    active: active?.value === true,
    nodeCount: nodes?.children?.length ?? 0,
  };
}

export function atPointer(root: Node, pointer: string, nearest = false) {
  if (pointer === '') return root;
  if (!pointer.startsWith('/') || /~(?![01])/.test(pointer)) return;
  let node = root;
  for (const part of pointer.slice(1).split('/')) {
    const key = part.replaceAll('~1', '/').replaceAll('~0', '~');
    const index = node.type === 'array' && /^(0|[1-9]\d*)$/.test(key);
    const child = findNodeAtLocation(node, [index ? Number(key) : key]);
    if (!child) return nearest ? node : undefined;
    node = child;
  }
  return node;
}

export function luaOutputConflict(node: Node, index: number) {
  if (findNodeAtLocation(node, ['component'])?.value !== 'xf.lua') return;
  const outputs = findNodeAtLocation(node, ['properties', 'outputs']);
  if (outputs?.type !== 'array') return;
  const seen = new Set<string>();
  for (const [i, output] of outputs.children!.entries()) {
    const name = findNodeAtLocation(output, ['name'])?.value;
    if (typeof name !== 'string' || !name) continue;
    if (seen.has(name))
      return {
        path: `/nodes/${index}/properties/outputs/${i}/name`,
        code: 'duplicate_output_name',
        message: `Таблица ${i + 1}. Имя «${name}» уже занято в этом узле.`,
      };
    seen.add(name);
  }
}

export function locate(text: string, pointer: string, nearest = false) {
  const node = atPointer(parseSource(text), pointer.replace(/^\/dsl(?=\/|$)/, ''), nearest);
  if (node) return { offset: node.offset, length: node.length };
}

export function applyEdit(text: string, pointer: string, replacement: string) {
  const root = parseSource(text);
  const node = atPointer(root, pointer);
  if (node) return text.slice(0, node.offset) + replacement + text.slice(node.offset + node.length);
  if (
    root.type === 'object' &&
    (pointer === '/name' || pointer === '/title' || pointer === '/active')
  ) {
    const end = root.offset + root.length - 1;
    return (
      text.slice(0, end) +
      (root.children?.length ? ',' : '') +
      JSON.stringify(pointer.slice(1)) +
      ':' +
      replacement +
      text.slice(end)
    );
  }
  throw new Error('Поле не найдено в документе.');
}
