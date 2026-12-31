import { expect, it } from 'vitest';
import { applyEdit, dirty, formatJson, inspect, locate, newBase, reducer } from './Document';

it('показывает вложенность без пересериализации чисел и строк', () => {
  const raw = String.raw`{"x-ui":{"x":[1e200000,9007199254740993,-0,"  \u0000  "]}}`;
  const view = formatJson(raw);
  expect(view.text).toBe(String.raw`{
  "x-ui": {
    "x": [
      1e200000,
      9007199254740993,
      -0,
      "  \u0000  "
    ]
  }
}`);
  expect(formatJson(view.text).text).toBe(view.text);
  expect(view.position(raw.indexOf('9007') + 2)).toBe(view.text.indexOf('9007') + 2);
});

it('переносит обе границы выделения без соседних отступов и учитывает CRLF', () => {
  const raw = '{\r\n"x":123}';
  const view = formatJson(raw);
  expect(
    view.text.slice(view.position(raw.indexOf('1')), view.position(raw.indexOf('}'), true)),
  ).toBe('123');
});

it('оставляет незаконченный ввод и курсор на месте', () => {
  for (const raw of ['{"a":{"b":1}', '{"a":1,}', '{"a":/* x */1}', '['.repeat(10000)]) {
    const view = formatJson(raw);
    expect(view.text).toBe(raw);
    expect(view.position(4)).toBe(4);
  }
});

const source = String.raw`{"schema_version":2, "title" : "до","nodes":[{"id":"002","properties":{"a/b~": "  x\n"}},{"id":"1"}],"x-ui":{"huge":1e200000,"zero":"\u0000","exact":9007199254740993,"vals":[null,false,0]}}`;

it('заменяет только заголовок и сохраняет непрозрачный текст', () => {
  expect(applyEdit(source, '/title', '"после"')).toBe(source.replace('"до"', '"после"'));
  expect(inspect(source)).toEqual({ name: '', title: 'до', nodeCount: 2, active: false });
  expect(inspect(applyEdit(source, '/name', '"Sales"')).name).toBe('Sales');
  expect(locate(source, '/name')).toBeUndefined();
});

it('различает ключи и индексы, раскрывает ~0 и ~1 и находит исходный текст', () => {
  const path = '/nodes/0/properties/a~1b~0';
  const range = locate(source, '/dsl' + path)!;
  const code = source.slice(range.offset, range.offset + range.length);
  expect(code).toBe('"  x\\n"');
  expect(applyEdit(source, path, '"x"')).toBe(source.replace(code, '"x"'));
  expect(locate('{"0":{"~1":1}}', '/0/~01')).toEqual({ offset: 11, length: 1 });
  expect(locate(source, '/nodes/00')).toBeUndefined();
  expect(locate(source, '/dslx/title')).toBeUndefined();
  expect(locate(source, '/dsl')).toEqual({ offset: 0, length: source.length });
});

it('переставляет исходные срезы массива без пересериализации элементов', () => {
  const [second, first] = [1, 0].map((index) => {
    const range = locate(source, '/nodes/' + index)!;
    return source.slice(range.offset, range.offset + range.length);
  });
  const swapped = applyEdit(source, '/nodes', `[${second},${first}]`);
  expect(swapped).toBe(source.replace(`${first},${second}`, `${second},${first}`));
});

it('указывает координаты, отвергает повторы и непредставимую структуру', () => {
  expect(() => inspect('{\r\n"key":}')).toThrow(/строка 2, столбец 7/i);
  expect(() => inspect(String.raw`{"x-ui":[{"a":1,"\u0061":2}]}`)).toThrow(/повтор/i);
  for (const bad of [
    '[]',
    '{"nodes":{}}',
    '{"nodes":[null]}',
    '{"a":1,}',
    '{/* x */}',
    '{"name":1}',
  ])
    expect(() => inspect(bad)).toThrow();
  expect(inspect('{"nodes":[]}').nodeCount).toBe(0);
});

it('не меняет схему до применения, отменяет и повторяет одну правку, сбрасывает историю', () => {
  const base = newBase();
  const initial = reducer(null, { type: 'open', base, owner: 'editor' })!;
  expect(dirty(initial)).toBe(false);
  const broken = reducer(initial, { type: 'buffer', text: '{' })!;
  expect(dirty(broken)).toBe(true);
  expect(broken.text).toBe(base.text);
  const applied = reducer(broken, { type: 'commit', text: source })!;
  expect(applied.buffer).toBe(source);
  expect(applied.past).toEqual([base.text]);
  const back = reducer(applied, { type: 'undo' })!;
  expect(dirty(back)).toBe(false);
  const forward = reducer(back, { type: 'redo' })!;
  expect(forward.text).toBe(source);
  expect(forward.edit).toBeGreaterThan(applied.edit);
  expect(reducer(back, { type: 'commit', text: '{}' })?.future).toEqual([]);
  const reset = reducer(forward, { type: 'reset' })!;
  expect(reset).toEqual({ ...initial, edit: forward.edit + 1 });
  expect(reducer(reset, { type: 'clear' })).toBeNull();
  expect(reducer(null, { type: 'commit', text: source })).toBeNull();
});

it('отменяет ввод за один фокус и защищает незавершённый буфер', () => {
  const base = newBase();
  const initial = reducer(null, { type: 'open', base, owner: 'editor' })!;
  const group = 'title-0';
  const first = reducer(initial, {
    type: 'commit',
    text: applyEdit(base.text, '/title', '"а"'),
    group,
  });
  const second = reducer(first, {
    type: 'commit',
    text: applyEdit(base.text, '/title', '"аб"'),
    group,
  });
  expect(reducer(second, { type: 'undo' })?.text).toBe(base.text);
  const restored = reducer(second, { type: 'commit', text: base.text, group });
  expect(restored?.past).toEqual([]);
  const pending = reducer(second, { type: 'buffer', text: 'bad' });
  expect(reducer(pending, { type: 'undo' })).toBe(pending);
  const archived = reducer(second, {
    type: 'open',
    base: { ...base, archived: true },
    owner: 'other',
  })!;
  expect(archived.past).toEqual([]);
  expect(reducer(archived, { type: 'commit', text: source })).toBe(archived);
});

it('принимает только ответ своего документа и сохраняет поздний ввод до сброса', () => {
  const snapshot = reducer(null, { type: 'open', base: newBase(), owner: 'a' })!;
  const base = { id: '42', text: source, etag: '"2"' };
  const action = { type: 'saved', snapshot, base } as const;
  const newer = reducer(reducer(snapshot, { type: 'commit', text: '{}' }), {
    type: 'buffer',
    text: '{',
  })!;
  const saved = reducer(newer, action)!;
  expect(saved).toMatchObject({ base, text: '{}', buffer: '{' });
  expect(dirty(saved)).toBe(true);
  expect(reducer(saved, { type: 'reset' })?.text).toBe(source);
  expect(reducer(snapshot, action)?.buffer).toBe(source);
  expect(reducer(saved, action)).toBe(saved);
  const reopened = reducer(null, { type: 'open', base: newBase(), owner: 'a' });
  expect(reducer(reopened, action)).toBe(reopened);
  expect(reducer(null, action)).toBeNull();
});

it('отмена после создания не восстанавливает прежнее имя', () => {
  const initial = reducer(null, { type: 'open', base: newBase(), owner: 'a' });
  const snapshot = reducer(initial, { type: 'commit', text: source })!;
  const saved = reducer(snapshot, { type: 'saved', snapshot, base: { id: '42', text: source } });
  expect(reducer(saved, { type: 'undo' })).toBe(saved);
});

it('переносит смену доступа только на исходную ревизию, сохраняя ввод и историю', () => {
  const before = { id: '42', text: source, version: '5', revision: '7', etag: '"report:42:7"' };
  const after = { ...before, revision: '8', etag: '"report:42:8"' };
  const initial = reducer(null, { type: 'open', base: before, owner: 'editor' });
  const changed = reducer(initial, { type: 'commit', text: '{}' });
  const draft = reducer(changed, { type: 'buffer', text: '{' })!;
  const action = { type: 'access' as const, before, after, owner: 'editor' };
  expect(reducer(draft, action)).toEqual({ ...draft, base: after });
  for (const mismatch of [{ id: '13' }, { revision: '6' }, { version: '4' }, { etag: '"other"' }]) {
    expect(reducer(draft, { ...action, before: { ...before, ...mismatch } })).toBe(draft);
  }
  expect(reducer(draft, { ...action, owner: 'other' })).toBe(draft);
  expect(reducer(draft, { ...action, after: { ...after, version: '6' } })).toBe(draft);
});

it('держит временную область вне текста и истории до записи или явного сброса', () => {
  const base = newBase();
  const initial = reducer(null, { type: 'open', base, owner: 'editor' });
  const id = crypto.randomUUID();
  const draft = reducer(initial, { type: 'connectionDraft', id })!;
  const inserted = reducer(draft, { type: 'commit', text: source });
  const undone = reducer(inserted, { type: 'undo' })!;
  expect(undone.connectionDraft).toBe(id);
  expect(dirty(undone)).toBe(true);
  expect([undone.text, ...undone.past, ...undone.future].join('')).not.toContain(id);
  expect(reducer(undone, { type: 'reset' })?.connectionDraft).toBeUndefined();
  expect(
    reducer(undone, { type: 'saved', snapshot: undone, base: { ...base, id: '42' } })
      ?.connectionDraft,
  ).toBeUndefined();
});

it('@D04 № 145 новый отчёт выключен и не требует настройки рассылки', () => {
  expect(JSON.parse(newBase().text)).toEqual({
    schema_version: 2,
    name: '',
    title: '',
    active: false,
    evaluation: 'true',
    nodes: [],
  });
});

it('@D05 № 131 для перехода находит ближайшего предка по сегментам', () => {
  const pointer = '/dsl/nodes/0/properties/a~1b~0/missing/field';
  expect(locate(source, pointer, true)).toEqual(locate(source, '/nodes/0/properties/a~1b~0'));
  expect(locate(source, pointer)).toBeUndefined();
});

it('@D05 № 132 передаёт позицию синтаксической ошибки независимо от сообщения', () => {
  expect(() => inspect('{\r\n"имя":')).toThrowError(
    expect.objectContaining({ line: 2, column: 7 }),
  );
});

it('история буфера живёт до применения, сброса или замены черновика', () => {
  const base = newBase();
  const draft = reducer(null, { type: 'open', base, owner: 'one' })!;
  const snapshot = { value: '{', start: 1, end: 1, direction: 'none' } as const;
  const history = { past: [snapshot], future: [] };
  const pending = reducer(draft, { type: 'buffer', text: '', history })!;
  expect(pending.bufferHistory).toEqual(history);
  const undone = reducer(pending, {
    type: 'buffer',
    text: base.text,
    history: { past: [], future: [snapshot] },
  })!;
  expect(dirty(undone)).toBe(false);
  expect(undone.bufferHistory?.future).toEqual([snapshot]);
  expect(reducer(pending, { type: 'buffer', text: base.text })?.bufferHistory).toBeUndefined();
  expect(reducer(pending, { type: 'commit', text: '{}' })?.bufferHistory).toBeUndefined();
  expect(reducer(pending, { type: 'reset' })?.bufferHistory).toBeUndefined();
  expect(reducer(pending, { type: 'open', base, owner: 'two' })?.bufferHistory).toBeUndefined();
});
