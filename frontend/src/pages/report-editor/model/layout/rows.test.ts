import { expect, it, vi } from 'vitest';
import { free, layout } from './rows';
vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const first = { tab: 0, row: 0, block: 0 };
const second = { tab: 0, row: 1, block: 0 };
const table = '{"id":"table","type":"table","w":7,"table":"data","limit":9007199254740993}';
const other = '{"id":"metric","type":"metric","w":6,"scale":1e200000}';
const report = (body: string) =>
  '{"nodes":[{"component":"snk.report","properties":{"layout":{"page":{"orientation":"portrait"},' +
  body +
  '}}},{"component":"snk.report","properties":{"title":"B"}}]}';
const original = report('"rows":[{"blocks":[' + table + ']},{"blocks":[' + other + ']}]');
const read = (text: string) => layout(text, 0);

it('@E02 № 029 проверяет вместимость до переноса и учитывает освобождённое место при перестановке', () => {
  const model = read(original);
  expect(model.place(first, second)).toMatchObject({ available: 5, below: true, next: second });
  expect(model.move(second, first)).toBe(original);
  const formatted = original.replaceAll('{"blocks":', '{ "blocks": ');
  expect(read(formatted).move(second, first)).toBe(formatted);
  expect(model.rows![1]!.blocks[0]!.w).toBe(6);
  const full = read(read(model.resize(second, 5)).move(second, first));
  expect(free(full.rows![0]!)).toBe(0);
  expect(full.rows).toHaveLength(1);
  for (const w of [0, 6, 13, 1.2, NaN]) expect(() => full.resize(first, w)).toThrow();
  expect(read(full.duplicate(first)).rows![1]!.blocks[0]!.w).toBe(5);
  const next = full.move(first, { ...first, block: 1 });
  expect(read(next).rows![0]!.blocks.map((b) => b.id)).toEqual(['table', 'metric']);
  expect(next).toContain(table);
  expect(next).toContain('1e200000');
});
it.each(['heading', 'divider'])(
  '@E02 № 029 %s можно сузить и поставить рядом с другим блоком',
  (type) => {
    const source = '{"nodes":[{"component":"snk.report"}]}';
    const empty = read(source);
    const full = read(empty.addBlock({ tab: 0 }, type));
    expect(full.rows![0]!.blocks[0]!.w).toBe(12);
    expect(read(full.resize(first, 11)).rows![0]!.blocks[0]!.w).toBe(11);
    expect(read(full.addBlock(first, 'text')).rows).toHaveLength(2);
    const alongside = read(read(original).addBlock(first, type));
    expect(alongside.rows![0]!.blocks.map((b) => b.w)).toEqual([7, 5]);
  },
);
it.each(['table', 'chart', 'metric', 'text', 'heading', 'divider'])(
  '%s меняет оба размера, сохраняя исходные поля, пресет и соседей',
  (type) => {
    const preset = type === 'chart' ? ',"height":"s"' : '';
    const raw = report(
      `"rows":[{"blocks":[{"id":"a","type":"${type}","w":7${preset}},${other.replace('"w":6', '"w":5')}] }]`,
    );
    function resized(text: string) {
      const { rows, tabs } = read(text);
      return (rows ?? tabs![0]!.rows)[0]!.blocks[0]!;
    }
    const min = type === 'chart' ? 160 : 24;
    for (const model of [read(raw), read(read(raw).convert())]) {
      const result = model.resize(first, 5, min);
      expect(result).toContain('1e200000');
      const changed = read(result);
      expect(resized(result)).toMatchObject({ w: 5, height_px: min });
      expect(resized(changed.resize(first, 6)).height_px).toBe(min);
      expect(resized(changed.resize(first, 7, 480)).height_px).toBe(480);
      const auto = changed.resize(first, 5, null);
      expect(auto).not.toContain('height_px');
      if (type === 'chart') expect(auto).toContain('"height":"s"');
      for (const h of [min - 1, 481, 240.5, NaN])
        expect(() => changed.resize(first, 5, h)).toThrow();
      expect(() => changed.resize(first, 8, 320)).toThrow();
    }
  },
);
it('сохраняет порядок при объединении и выдаёт новые ID вложенным копиям', () => {
  const tabs = read(read(original).convert());
  expect(tabs.rows).toBeUndefined();
  const two = read(tabs.addTab());
  const moved = read(two.move({ tab: 0, row: 0 }, { tab: 1, row: 0 }));
  const copied = read(
    read(read(moved.duplicate({ tab: 1 })).duplicate({ tab: 2, row: 0 })).duplicate(first),
  );
  const ids = copied.tabs!.flatMap((t) => [
    t.id,
    ...t.rows.flatMap((r) => r.blocks.map((b) => b.id)),
  ]);
  expect(new Set(ids).size).toBe(ids.length);
  expect(() => copied.setTab(0, 'id', copied.tabs![1]!.id)).toThrow();
  const merged = copied.convert();
  expect(merged.match(/1e200000/g)).toHaveLength(2);
  expect(merged.match(/9007199254740993/g)).toHaveLength(3);
  expect(read(merged).rows!.map((r) => r.blocks[0]!.type)).toEqual([
    'metric',
    'table',
    'table',
    'table',
  ]);
  expect(read(merged).tabs).toBeUndefined();
  expect(read(tabs.remove({ tab: 0 })).rows).toEqual([]);
});
it('меняет только страницу выбранного выхода', () => {
  const next = read(read(original).setPage('orientation', 'landscape')).setPage(
    'footer',
    '${period}',
  );
  expect(read(next).page).toEqual({ orientation: 'landscape', footer: '${period}' });
  expect(next).toContain(table);
  expect(next).toContain(other);
  expect(next).toContain('"properties":{"title":"B"}');
});
it.each(['"tabs":[],"rows":[]', '"rows":[null]', '"rows":[{"blocks":[{}]}]', '"tabs":null'])(
  'защищает некорректный макет %s',
  (body) => {
    expect(() => read(report(body))).toThrow(/JSON/);
  },
);
it('допускает одинаковый ID вкладки и блока, но выделяет разные ID всем копиям', () => {
  const id = 'Отдел'.repeat(64);
  const tabs = [
    { id, title: 'Отчёт', rows: [{ blocks: [{ id, type: 'text', w: 6, text: 'подпись' }] }] },
  ];
  const model = read(report('"tabs":' + JSON.stringify(tabs)));
  const duplicate = model.duplicate({ tab: 0 });
  expect(model.duplicate({ tab: 0 })).toBe(duplicate);
  const copy = read(duplicate).tabs![1]!;
  expect(new Set([id, copy.id, copy.rows[0]!.blocks[0]!.id]).size).toBe(3);
});
it('переносит блок между вкладками и позволяет удалить его независимо от строки', () => {
  const tabs = read(read(original).convert());
  const two = read(tabs.addTab());
  const target = { tab: 1, row: 0, block: 0 };
  const next = two.move(first, target);
  expect(next).toContain(table);
  const moved = read(next);
  expect(moved.tabs![0]!.rows).toHaveLength(1);
  expect(moved.tabs![1]!.rows[0]!.blocks[0]!.id).toBe('table');
  expect(read(moved.remove(target)).tabs![1]!.rows).toHaveLength(0);
  expect(read(moved.remove({ tab: 1, row: 0 })).tabs![1]!.rows).toHaveLength(0);
});

it.each([false, true])('меняет свойства и порядок без округления исходника, вкладки %s', (tabs) => {
  const source = original
    .replace('{"nodes"', '{"x-ui":{"number":1e200000},"nodes"')
    .replace(
      '"limit"',
      '"conditional":[{"scale":{"min":9007199254740993}},{"when":"true"}],"limit"',
    );
  const before = tabs ? read(source).convert() : source;
  const edit = read(before).editBlock(first);
  const moved = edit.move(['conditional'], 1, 0);
  expect(moved).toContain('"conditional":[{"when":"true"},{"scale":{"min":9007199254740993}}]');
  const next = read(moved)
    .editBlock(first)
    .patch(['conditional', 0], { bold: false, italic: undefined });
  const zero = read(next).editBlock(first).set(['limit'], 0);
  expect(zero).toContain('"bold": false');
  expect(zero).toContain('"limit":0');
  expect(zero).not.toContain('italic');
  expect(zero).toContain('"x-ui":{"number":1e200000}');
  expect(zero).toContain('"properties":{"title":"B"}');
  const removed = read(zero).editBlock(first).set(['conditional', 1], undefined);
  expect(JSON.parse(removed)).toBeDefined();
  expect(removed).not.toContain('"min"');
});

it('меняет только форматы выбранного выхода и сохраняет числа в блоках', () => {
  const next = read(original).setFormats(['html', 'csv']);
  expect(read(next).formats).toEqual(['html', 'csv']);
  expect(next).toContain(table);
  expect(next).toContain(other);
  expect(JSON.parse(next).nodes[1].properties).toEqual({ title: 'B' });
});

it('отделяет данные выборки от настроек выхода без округления чисел', () => {
  const draft = original
    .replace('"nodes":', '"parameters":[{"default":9007199254740993}],"nodes":')
    .replace('"component":"snk.report"', '"inputs":["data"],"component":"snk.report"')
    .replace(
      '"component":"snk.report","properties":{"title":"B"}',
      '"id":"data","component":"xf.sql","inputs":["source"]},' +
        '{"id":"other","component":"src.http"},' +
        '{"id":"source","component":"src.postgres","connection":"db","properties":{"query":"select 1"}',
    );
  const model = read(draft);
  expect(model.sample.layout).toContain(table);
  const key = model.sample.key;
  const sized = model.resize(first, 4, 240);
  expect(read(sized).sample.key).toBe(key);
  expect(sized).toContain('9007199254740993');
  expect(read(model.convert()).sample.key).toBe(key);
  expect(read(draft.replace('{', '{"x-ui":{"graph":{}},')).sample.key).toBe(key);
  expect(read(draft.replace('src.http', 'src.jira')).sample.key).toBe(key);
  expect(read(draft.replace('"query":', ' "query": ')).sample.key).toBe(key);
  expect(read(draft.replace('select 1', 'select  1')).sample.key).not.toBe(key);
  expect(read(draft.replace('select 1', 'select 2')).sample.key).not.toBe(key);
  expect(read(draft.replace('"db"', '"db2"')).sample.key).not.toBe(key);
  expect(read(draft.replace('9007199254740993', '9007199254740992')).sample.key).not.toBe(key);
  expect(read(draft.replace('["data"]', '[]')).sample.key).not.toBe(key);
});

it('при переименовании отчёта сохраняет выборку и учитывает заголовок выхода', () => {
  const renamed = original.replace('{', '{"name":"Sales","title":"Продажи",');
  const ownTitle = renamed.replace('"layout":', '"title":"Регионы","layout":');
  const { key } = read(original).sample;
  expect(read(renamed).sample).toMatchObject({ key, title: 'Продажи' });
  expect(read(ownTitle).sample).toMatchObject({ key, title: 'Регионы' });
  expect(read(original).sample.title).toBe('Предпросмотр');
});

it('@E02 № 141 при 4 + 4 + 4 максимум равен 4, соседям остаётся 0', () => {
  const blocks = ['a', 'b', 'c'].map((id) => ({ id, type: 'metric', w: 4 }));
  const model = read(report('"rows":[{"blocks":' + JSON.stringify(blocks) + '}]'));
  expect(() => model.resize(first, 8)).toThrow(/Максимум.*4/);
  expect(model.place(first)).toMatchObject({ available: 0, below: true, next: second });
  expect(model.place(first, 'copy')).toMatchObject({ available: 0, below: true, next: second });
  for (const changed of [model.addBlock(first, 'text'), model.duplicate(first)]) {
    expect(read(changed).rows![0]!.blocks).toEqual(blocks);
    expect(read(changed).rows![1]!.blocks).toHaveLength(1);
  }
  expect(model.place({ ...first, block: 2 }, first)).toMatchObject({ available: 4, below: false });
});

it('@E02 № 029 перенос последнего блока выше цели сохраняет выбор и точные числа', () => {
  const model = read(read(original).resize(first, 6));
  expect(model.place(second, first).next).toEqual(first);
  const moved = model.move(first, second);
  expect(moved).toContain('9007199254740993');
  expect(moved).toContain('1e200000');
  expect(read(moved).rows![0]!.blocks.map((b) => b.id)).toEqual(['table', 'metric']);
  const below = read(original).move(first, second);
  expect(read(below).rows!.map((r) => r.blocks[0]!.id)).toEqual(['metric', 'table']);
});

it('@E02 № 033 смена типа сохраняет общие поля и сообщает о потерях', () => {
  const model = read(
    report(
      '"rows":[{"blocks":[{"id":"a","type":"chart","w":6,"height_px":200,"table":"data","kind":"bar","title":"A","series":[],"on_click":{"type":"url"}}]}]',
    ),
  );
  const next = model.changeType(first, 'text');
  expect(next.lost).toEqual(['table', 'kind', 'title', 'series', 'on_click']);
  expect(read(next.text).rows![0]!.blocks[0]).toEqual({
    id: 'a',
    type: 'text',
    w: 6,
    height_px: 200,
    text: 'Текст',
  });
  expect(read(model.changeType(first, 'table').text).rows![0]!.blocks[0]).toMatchObject({
    table: 'data',
    title: 'A',
    on_click: { type: 'url' },
  });
  const short = read(read(next.text).resize(first, 6, 48));
  expect(short.changeType(first, 'chart').lost).toEqual(['height_px', 'text']);
  expect(read(short.changeType(first, 'heading').text).rows![0]!.blocks[0]).toMatchObject({
    height_px: 48,
    text: 'Текст',
  });
});

it('@E02 № 139 названия копий вкладок различимы', () => {
  const model = read(report('"tabs":[{"id":"totals","title":"Итоги","rows":[]}]'));
  const copy = read(model.duplicate({ tab: 0 }));
  expect(copy.tabs![1]!.id).toBe('totals_2');
  const more = read(copy.duplicate({ tab: 0 }));
  expect(new Set(more.tabs!.map((t) => t.title)).size).toBe(3);
});

it('@E03 №146 недоступная таблица мини-графика на другой вкладке блокирует выборку', () => {
  const model = read(
    report(
      '"tabs":[{"id":"a","title":"A","rows":[]},{"id":"b","title":"B","rows":[{"blocks":[{"id":"sales","type":"metric","w":6,"table":"data","spark":{"table":"trend"}}]}]}]',
    ),
  );
  expect(model.inputHint(['data'])).toContain('мини-графика');
  expect(model.inputHint(['data', 'trend'])).toBeUndefined();
});
