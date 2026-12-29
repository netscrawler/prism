import { expect, it, vi } from 'vitest';
import { mappedValues, filterValues, externalLink, exploration } from './click';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

it('передаёт только назначенные поля без округления и не читает прототип', () => {
  const row = { id: '9007199254740993', amount: 0, hidden: 'нет', empty: null };
  expect(mappedValues({ code: 'id', sum: 'amount' }, row)).toEqual({
    code: '9007199254740993',
    sum: '0',
  });
  expect(mappedValues({ code: 'y' }, { y: 9007199254740992 })).toBeUndefined();
  for (const field of ['constructor', 'missing', 'empty'])
    expect(mappedValues({ code: field }, row)).toBeUndefined();
});

it('учитывает тип фильтра получателя и отклоняет несовместимые значения', () => {
  const fields = [
    { id: 'price', type: 'range', scope: 'dashboard' },
    { id: 'day', type: 'period', scope: 'dashboard' },
    { id: 'n', type: 'number', scope: 'dashboard' },
    { id: 'flag', type: 'toggle', scope: 'dashboard' },
    { id: 'region', type: 'multi', scope: 'dashboard' },
  ] as const;
  expect(filterValues([...fields], { n: '0', flag: 'false', region: 'Запад' })).toEqual({
    n: 0,
    flag: false,
    region: ['Запад'],
  });
  expect(filterValues([...fields], { price: '7', day: '2026-03-01' })).toEqual({
    price: [7, 7],
    day: ['2026-03-01', '2026-03-01'],
  });
  for (const n of ['', '0x10', '9007199254740993', 'NaN'])
    expect(filterValues([...fields], { n })).toBeUndefined();
  expect(filterValues([...fields], { flag: 'нет' })).toBeUndefined();
});

it('открывает только абсолютные HTTP(S) ссылки без учётных данных', () => {
  expect(externalLink('https://example.org/a')).toBe('https://example.org/a');
  for (const url of [
    '//example.org',
    'javascript:alert(1)',
    'https://user@example.org',
    'https:///example.org',
    'https://a\\b',
  ])
    expect(externalLink(url)).toBeUndefined();
});

it('ссылается на повтор опубликованной панели без данных строки', () => {
  const repeat = { id: 'region', value: 'Юг' };
  expect(exploration('board', 2, 'sales', { n: 1 }, repeat)).toEqual({
    dashboard_id: 'board',
    version: 2,
    panel_id: 'sales',
    filters: { n: 1 },
    repeat,
  });
});
