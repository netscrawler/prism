import {
  createScanner,
  SyntaxKind,
  applyEdits,
  findNodeAtLocation as at,
  modify,
  type Node,
} from 'jsonc-parser';
import { parseSource } from '../../../../entities/report-draft';

export type Place = { tab: number; row?: number; block?: number };
export type Page = { orientation: string; title?: string; header?: string; footer?: string };
export type Block = Record<string, unknown> & {
  id: string;
  type: string;
  w: number;
  height_px?: number;
  table?: string;
  title?: string;
  text?: string;
  label?: string;
};
export type Row = { blocks: Block[] };
export type Tab = { id: string; title: string; rows: Row[] };

export const blockTypes: Record<string, string> = {
  table: 'Таблица',
  chart: 'График',
  metric: 'Метрика',
  text: 'Текст',
  heading: 'Заголовок',
  divider: 'Разделитель',
};
function needsTable(type: string) {
  return ['chart', 'table', 'metric'].includes(type);
}

export function tableIssue(block: Record<string, unknown>, tables: string[]) {
  if (!needsTable(String(block.type))) return;
  if (!tables.length) return 'Подключите вход на вкладке «Схема».';
  if (!block.table) return 'Выберите таблицу.';
  if (!tables.includes(String(block.table)))
    return 'Выберите таблицу вместо недоступной «' + String(block.table) + '».';
}

export const maxHeight = 480;
export const minHeight = (type: string) => (type === 'chart' ? 160 : 24);

function checkHeight(type: string, value?: number) {
  const min = minHeight(type);
  if (value !== undefined && (!Number.isInteger(value) || value < min || value > maxHeight))
    throw new Error(`Высота должна быть целым числом от ${min} до ${maxHeight} пикс.`);
}

export function free(row: Row) {
  return 12 - row.blocks.reduce((sum, b) => sum + b.w, 0);
}
function fits(w: number, available: number) {
  if (!Number.isInteger(w) || w < 1 || w > 12)
    throw new Error('Ширина должна быть целым числом от 1 до 12.');
  if (w > available) throw new Error('Максимум колонок для этого блока — ' + available + '.');
}
function check(ok: unknown): asserts ok {
  if (!ok) throw new Error('Проверьте структуру макета в JSON.');
}
function fields(item: object, keys: string[]) {
  return (
    !!item &&
    typeof item === 'object' &&
    !Array.isArray(item) &&
    Object.keys(item).every((k) => keys.includes(k))
  );
}

// Ключ повторяет входы ветки. Пробелы вне строк и оформление не влияют на данные.
function sampleKey(root: Node, text: string, index: number) {
  const nodes = at(root, ['nodes'])!.children!;
  const output = nodes[index]!;
  const inputs = at(output, ['inputs']);
  const branch = new Set(inputs?.children?.map((n) => n.value));
  const sources = new Map(nodes.map((n) => [at(n, ['id'])?.value, n]));
  for (const id of branch) {
    const source = sources.get(id);
    if (!source) continue;
    for (const input of at(source, ['inputs'])?.children ?? []) branch.add(input.value);
  }
  const settings = ['schema_version', 'uses_period', 'default_period', 'parameters'];
  const parts = [
    ...settings.map((name) => at(root, [name])),
    inputs,
    ...nodes.filter((n) => branch.has(at(n, ['id'])?.value)),
  ];
  const raw = (n: Node) => text.slice(n.offset, n.offset + n.length);
  const data = '[' + parts.map((n) => n && raw(n)).join(',') + ']';
  const scanner = createScanner(data, true);
  let key = '';
  while (scanner.scan() !== SyntaxKind.EOF)
    key += data.slice(scanner.getTokenOffset(), scanner.getPosition());
  return key;
}

export function layout(text: string, index: number) {
  const path = ['nodes', index, 'properties', 'layout'];
  let root = parseSource(text);
  const node = at(root, ['nodes', index]);
  const props = node && at(node, ['properties']);
  check(
    node && at(node, ['component'])?.value === 'snk.report' && (!props || props.type === 'object'),
  );
  if (!at(root, path)) {
    text = applyEdits(
      text,
      modify(text, path, { page: { orientation: 'portrait' }, rows: [] }, {}),
    );
    root = parseSource(text);
  }
  const formats = props && at(props, ['formats']);
  const source = at(root, path)!;
  const raw = (n: Node) => text.slice(n.offset, n.offset + n.length);
  const value: { page: Page; tabs?: Tab[]; rows?: Row[] } = JSON.parse(raw(source));
  check(fields(value, ['page', 'rows', 'tabs']));
  const { page, tabs, rows } = value;
  check(
    fields(page, ['orientation', 'title', 'header', 'footer']) &&
      ['portrait', 'landscape'].includes(page.orientation) &&
      Object.values(page).every((v) => typeof v === 'string'),
  );
  check((tabs === undefined) !== (rows === undefined));
  const tabIDs = new Set<string>();
  const blockIDs = new Set<string>();
  function reserve(ids: Set<string>, id: string) {
    check(typeof id === 'string' && id.trim() && !ids.has(id));
    ids.add(id);
  }
  function validate(list: Row[]) {
    check(Array.isArray(list));
    for (const row of list) {
      check(fields(row, ['blocks']) && Array.isArray(row.blocks));
      for (const b of row.blocks) {
        check(
          b &&
            typeof b === 'object' &&
            !('rows' in b) &&
            !('blocks' in b) &&
            typeof b.type === 'string' &&
            Object.hasOwn(blockTypes, b.type) &&
            [b.title, b.label, b.text, b.table].every(
              (v) => v === undefined || typeof v === 'string',
            ),
        );
        reserve(blockIDs, b.id);
        fits(b.w, 12);
        checkHeight(b.type, b.height_px);
      }
      check(free(row) >= 0);
    }
  }
  if (tabs !== undefined) {
    check(Array.isArray(tabs));
    for (const t of tabs) {
      check(fields(t, ['id', 'title', 'rows']) && typeof t.title === 'string');
      reserve(tabIDs, t.id);
      validate(t.rows);
    }
  } else validate(rows!);

  function fresh(base: string, copies?: Set<string>) {
    let id = base;
    for (let n = 2; tabIDs.has(id) || blockIDs.has(id) || copies?.has(id); n++) id = base + '_' + n;
    copies?.add(id);
    return id;
  }
  function rowAt(p: Place) {
    const row = (tabs ? tabs[p.tab]?.rows : rows)?.[p.row!];
    check(row);
    return row;
  }
  // Все операции над массивами переносят исходные фрагменты, в том числе числа за пределами Number.
  function collection({ tab, row, block }: Place) {
    check((tabs || tab === 0) && (row !== undefined || block === undefined));
    const parent = tabs ? ['tabs', tab] : [];
    const list = at(
      source,
      row === undefined
        ? ['tabs']
        : block === undefined
          ? [...parent, 'rows']
          : [...parent, 'rows', row, 'blocks'],
    );
    const i = block ?? row ?? tab;
    check(
      list &&
        list.type === 'array' &&
        Number.isInteger(i) &&
        i >= 0 &&
        i <= (list.children?.length ?? 0),
    );
    return { list, i, items: (list.children ?? []).map(raw) };
  }
  function array(items: string[]) {
    return '[' + items.join(',') + ']';
  }
  function replace(n: Node, content: string) {
    return { offset: n.offset, length: n.length, content };
  }
  function insert(p: Place, item: string) {
    const { list, items, i } = collection(p);
    items.splice(i, 0, item);
    return applyEdits(text, [replace(list, array(items))]);
  }
  function place(target: Place, source?: Place | 'copy') {
    const { tab } = target;
    const list = tabs ? tabs[tab]?.rows : rows;
    check(list && (tabs || tab === 0));
    const row = target.row ?? Math.max(0, list.length - 1);
    check(Number.isInteger(row) && row >= 0 && row <= list.length);
    const line = list[row];
    const from = source === 'copy' ? undefined : source;
    const origin = source === 'copy' ? target : from;
    const item = origin && rowAt(origin).blocks[origin.block!];
    check(!source || item);
    const same = from?.tab === tab && from.row === row;
    const available = line ? free(line) + (same ? item!.w : 0) : 12;
    const below = (item?.w ?? 1) > available;
    const length = (line?.blocks.length ?? 0) - Number(same);
    const position = target.block === undefined ? length : target.block + Number(!from);
    const shift = from?.tab === tab && from.row! < row && rowAt(from).blocks.length === 1;
    const next = {
      tab,
      row: row + Number(below) - Number(shift),
      block: below ? 0 : Math.min(position, length),
    };
    return { next, available, below, row, same, newRow: below || !line };
  }
  function putBlock(plan: ReturnType<typeof place>, item: string, from?: Place) {
    const { next, row, same, newRow } = plan;
    const destination = collection({ tab: next.tab, row: 0 });
    const blocks = newRow ? [] : collection({ tab: next.tab, row, block: 0 }).items;
    const edits = [];
    const line = (items: string[]) => '{"blocks":' + array(items) + '}';
    if (from) {
      if (same) {
        if (from.block === next.block) return text;
        blocks.splice(from.block!, 1);
      } else {
        const origin = from.tab === next.tab ? destination : collection({ tab: from.tab, row: 0 });
        const { items, i } = collection(from);
        items.splice(i, 1);
        if (!items.length && newRow && origin === destination && from.row === next.row) return text;
        if (items.length) origin.items[from.row!] = line(items);
        else origin.items.splice(from.row!, 1);
        if (origin !== destination) edits.push(replace(origin.list, array(origin.items)));
      }
    }
    blocks.splice(next.block, 0, item);
    destination.items.splice(next.row, newRow ? 0 : 1, line(blocks));
    edits.push(replace(destination.list, array(destination.items)));
    return applyEdits(text, edits);
  }
  function initialText(type: string) {
    return type === 'text' || type === 'heading' ? blockTypes[type] : undefined;
  }
  function structure(key: 'rows' | 'tabs', content: string) {
    const page = raw(at(source, ['page'])!);
    return applyEdits(text, [replace(source, `{"page":${page},"${key}":${content}}`)]);
  }
  function tabSource(rows: string) {
    const title = 'Вкладка ' + ((tabs?.length ?? 0) + 1);
    return `{"id":"${fresh('tab')}","title":"${title}","rows":${rows}}`;
  }

  return {
    inputHint(tables: string[]) {
      for (const row of tabs?.flatMap((t) => t.rows) ?? rows!) {
        for (const block of row.blocks) {
          const issue = tableIssue(block, tables);
          if (issue) return 'Блок «' + block.id + '». ' + issue;
          const spark = block.spark as { table?: string } | undefined;
          if (
            block.type === 'metric' &&
            spark &&
            (!spark.table || spark.table === block.table || !tables.includes(spark.table))
          )
            return 'Блок «' + block.id + '». Выберите таблицу мини-графика.';
        }
      }
    },
    sample: {
      key: sampleKey(root, text, index),
      layout: raw(source),
      title: (props && at(props, ['title'])?.value) || at(root, ['title'])?.value || 'Предпросмотр',
    },
    page,
    formats: formats ? (JSON.parse(raw(formats)) as string[]) : [],
    setFormats(values: string[]) {
      return applyEdits(text, modify(text, ['nodes', index, 'properties', 'formats'], values, {}));
    },
    tabs,
    rows,
    convert() {
      if (rows) return structure('tabs', array([tabSource(raw(at(source, ['rows'])!))]));
      return structure('rows', array(tabs!.flatMap((_, tab) => collection({ tab, row: 0 }).items)));
    },
    setPage(key: keyof Page, value: string) {
      if (key === 'orientation' && !['portrait', 'landscape'].includes(value))
        throw new Error('Выберите ориентацию A4.');
      return applyEdits(text, modify(text, [...path, 'page', key], value, {}));
    },
    setTab(tab: number, key: 'id' | 'title', value: string) {
      const current = tabs?.[tab];
      check(current);
      if (key === 'id' && current.id !== value && (!value.trim() || tabIDs.has(value)))
        throw new Error('Укажите непустой уникальный ID вкладки.');
      return applyEdits(text, modify(text, [...path, 'tabs', tab, key], value, {}));
    },
    addTab() {
      check(tabs);
      return insert({ tab: tabs.length }, tabSource('[]'));
    },
    place,
    addBlock(p: Place, type: string, tables: string[] = []) {
      check(Object.hasOwn(blockTypes, type));
      const plan = place(p);
      const initial = type === 'heading' || type === 'divider' ? 12 : 6;
      const w = Math.min(initial, plan.available || 12);
      const table = needsTable(type) && tables.length === 1 ? tables[0] : undefined;
      return putBlock(
        plan,
        JSON.stringify({ id: fresh(type), type, w, table, text: initialText(type) }),
      );
    },
    changeType(p: Place, type: string) {
      check(Object.hasOwn(blockTypes, type));
      const block = rowAt(p).blocks[p.block!];
      check(block);
      const lost: string[] = [];
      if (block.type === type) return { text, lost };
      const keep = ['id', 'type', 'w'];
      if ((block.height_px ?? 0) >= minHeight(type)) keep.push('height_px');
      if (needsTable(type)) keep.push('table');
      if (type === 'chart' || type === 'table') keep.push('title', 'on_click');
      if (type === 'heading' || type === 'text') keep.push('text');
      const changes: Record<string, unknown> = Object.create(null);
      changes.type = type;
      for (const key of Object.keys(block)) {
        if (keep.includes(key)) continue;
        lost.push(key);
        changes[key] = undefined;
      }
      if (initialText(type) && block.text === undefined) changes.text = initialText(type);
      return { text: this.editBlock(p).patch([], changes), lost };
    },
    editBlock(p: Place) {
      const { list, i } = collection(p);
      const block = list.children?.[i];
      check(p.block !== undefined && block);
      type Path = (string | number)[];
      function changeList(key: Path, from: number, to?: number) {
        const node = at(block!, key);
        check(node?.type === 'array' && node.children);
        const items = node.children.map(raw);
        const [item] = items.splice(from, 1);
        check(item);
        if (to !== undefined) items.splice(to, 0, item);
        return applyEdits(text, [replace(node, array(items))]);
      }
      const update = (content: string) => applyEdits(text, [replace(block, content)]);
      return {
        set(key: Path, value: unknown) {
          const index = key.at(-1);
          // jsonc-parser оставляет последний символ при удалении последнего элемента массива.
          if (typeof index === 'number' && value === undefined)
            return changeList(key.slice(0, -1), index);
          const content = raw(block);
          return update(applyEdits(content, modify(content, key, value, {})));
        },
        patch(key: Path, changes: Record<string, unknown>) {
          let content = raw(block);
          for (const [name, value] of Object.entries(changes))
            content = applyEdits(content, modify(content, [...key, name], value, {}));
          return update(content);
        },
        move: changeList,
      };
    },
    resize(p: Place, w: number, height?: number | null) {
      const row = rowAt(p);
      const b = row.blocks[p.block!];
      check(b);
      fits(w, free(row) + b.w);
      const height_px = height === undefined ? b.height_px : (height ?? undefined);
      checkHeight(b.type, height_px);
      if (w === b.w && height_px === b.height_px) return text;
      return this.editBlock(p).patch([], { w, height_px });
    },
    move(from: Place, to: Place) {
      if (from.block !== undefined) {
        const { items, i } = collection(from);
        check(items[i]);
        return putBlock(place(to, from), items[i], from);
      }
      check(
        (from.row === undefined) === (to.row === undefined) &&
          (from.block === undefined) === (to.block === undefined),
      );
      const a = collection(from),
        b = collection(to);
      const [item] = a.items.splice(a.i, 1);
      check(item);
      const same = a.list === b.list;
      if (same && a.i === Math.min(b.i, a.items.length)) return text;
      const target = same ? a.items : b.items;
      target.splice(b.i, 0, item);
      const edits = [replace(a.list, array(a.items))];
      if (!same) edits.push(replace(b.list, array(b.items)));
      return applyEdits(text, edits);
    },
    duplicate(p: Place) {
      const { list, i, items } = collection(p);
      const original = list.children?.[i];
      check(original);
      const edits = [];
      if (p.row === undefined) {
        const title = at(original, ['title'])!;
        const base = title.value + ' (копия';
        let name = base + ')';
        for (let n = 2; tabs!.some((t) => t.title === name); n++) name = base + ' ' + n + ')';
        edits.push({
          ...replace(title, JSON.stringify(name)),
          offset: title.offset - original.offset,
        });
      }
      const copies = new Set<string>();
      for (const n of [original, ...(at(original, ['rows'])?.children ?? [])]) {
        for (const item of [n, ...(at(n, ['blocks'])?.children ?? [])]) {
          const id = at(item, ['id']);
          if (id)
            edits.push({
              ...replace(id, JSON.stringify(fresh(id.value, copies))),
              offset: id.offset - original.offset,
            });
        }
      }
      const copy = applyEdits(raw(original), edits);
      if (p.block !== undefined) return putBlock(place(p, 'copy'), copy);
      items.splice(i + 1, 0, copy);
      return applyEdits(text, [replace(list, array(items))]);
    },
    remove(p: Place): string {
      const { list, i, items } = collection(p);
      check(items.splice(i, 1).length);
      if (p.block !== undefined && !items.length) return this.remove({ tab: p.tab, row: p.row });
      if (p.row === undefined && !items.length) return structure('rows', '[]');
      return applyEdits(text, [replace(list, array(items))]);
    },
  };
}
