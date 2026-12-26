import { expect, it } from 'vitest';
import { reviewReport } from './review';

it('@G03 № 143 показывает только изменённое поле блока Orders', () => {
  const base =
    '{"nodes":[{"id":"out","properties":{"layout":{"rows":[{"blocks":[{"id":"Orders","w":12,"type":"table"}]}]}}}]}';
  const review = reviewReport(base, base.replace('12', '6'), base.replace('table', 'chart'));
  expect(review.fields).toHaveLength(2);
  const width = review.fields.find(({ label }) => label.endsWith('w'))!;
  expect(width).toMatchObject({
    label: expect.stringMatching(/out.*Orders.*w/),
    before: '12',
    local: '6',
    server: '12',
  });
  expect(JSON.parse(review.merge(new Set([width.key])))).toEqual(
    JSON.parse(base.replace('12', '6').replace('table', 'chart')),
  );
});

it('@G03 № 143 не принимает форматирование и порядок ключей за правку', () => {
  const base = '{"x-ui":[{"x":true,"title":"A"}]}';
  expect(reviewReport(base, ' { "x-ui" : [{"title":"\\u0041","x": true}]}').fields).toEqual([]);
});

it('@G03 № 143 отличает null от отсутствия, сохраняет точные числа и неизвестные ключи', () => {
  const review = reviewReport(
    '{"x-ui":{"n":9007199254740993,"a":null}}',
    '{"x-ui":{"n":9007199254740992,"__proto__":null}}',
    '{"x-ui":{"n":9007199254740994,"a":null,"b":1e999}}',
  );
  expect(review.fields).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        before: '9007199254740993',
        local: '9007199254740992',
        server: '9007199254740994',
      }),
      expect.objectContaining({ before: 'null', local: undefined }),
      expect.objectContaining({ before: undefined, local: 'null' }),
    ]),
  );
  const result = review.merge(
    new Set(review.fields.filter((f) => f.before !== f.local).map((f) => f.key)),
  );
  expect(result).toContain('9007199254740992');
  expect(result).toContain('1e999');
  expect(result).toContain('"__proto__"');
  expect(result).not.toContain('"a"');
});

it.each([['b', 'a'], ['new', 'b'], ['b']])(
  '@G03 № 143 меняет состав и порядок узлов целиком (%s)',
  (...ids) => {
    const text = (names: string[]) => JSON.stringify({ nodes: names.map((id) => ({ id })) });
    const base = text(['a', 'b']);
    const server = base.replace('"a"', '"a","title":"A"');
    const review = reviewReport(base, text(ids), server);
    expect(review.fields).toHaveLength(1);
    const field = review.fields[0]!;
    expect(field.before?.split('\n')[0]).toMatch(/a.*b/);
    expect(field.local?.split('\n')[0]).toContain(ids[0]);
    expect(JSON.parse(review.merge(new Set()))).toEqual(JSON.parse(server));
    expect(JSON.parse(review.merge(new Set([field.key])))).toEqual(JSON.parse(text(ids)));
  },
);

it('@G03 № 148 объединяет независимые поля и показывает совпадающие и разные варианты', () => {
  const review = reviewReport(
    '{"active":false,"title":"A","x-ui":0}',
    '{"active":false,"title":"B","x-ui":1}',
    '{"active":true,"title":"C","x-ui":1}',
  );
  expect(review.fields).toHaveLength(3);
  const title = review.fields.find(({ label }) => label === 'title')!;
  expect(title).toMatchObject({ before: '"A"', local: '"B"', server: '"C"' });
  expect(JSON.parse(review.merge(new Set([title.key])))).toEqual({
    active: true,
    title: 'B',
    'x-ui': 1,
  });
});
