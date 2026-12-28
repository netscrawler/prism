import { expect, test } from 'vitest';
import { inputCompletion } from './inputCompletion';

const context = {
  tables: ['src_http', 'more', 'empty'],
  fieldsByTable: new Map([
    ['src_http', ['id', 'сумма', 'end', 'a"b', 'select']],
    ['more', ['id', 'price']],
  ]),
  params: ['region', 'period_from'],
};

function choices(text: string, language: 'sql' | 'lua' = 'sql') {
  const query = text.replace('|', '');
  const result = inputCompletion(language, context, query, text.indexOf('|'));
  return (
    result?.items.map(
      ({ insert }) => query.slice(0, result.from) + insert + query.slice(result.to),
    ) ?? []
  );
}

test('@D09 №052 SQL uses direct inputs, aliases and corresponding fields only', () => {
  expect(choices('SELECT * FROM |')).toContain('SELECT * FROM src_http');
  expect(choices('SELECT * FROM more m JOIN sr|')).toEqual(['SELECT * FROM more m JOIN src_http']);
  expect(choices('SELECT i| FROM src_http AS s JOIN more m')).toEqual([
    'SELECT s.id FROM src_http AS s JOIN more m',
    'SELECT m.id FROM src_http AS s JOIN more m',
  ]);
  expect(choices('SELECT s.se| FROM src_http AS s')).toEqual([
    'SELECT s."select" FROM src_http AS s',
  ]);
  expect(choices('select more.p|')).toEqual(['select more.price']);
  expect(choices('select empty.|')).toEqual([]);
  expect(choices('select _params.re|')).toEqual(['select _params.region']);
  expect(choices("select 'FROM more s', s.|")).toEqual([]);
  expect(choices("select 'src_http.|'")).toEqual([]);
  expect(choices('select -- src_http.|')).toEqual([]);
  expect(choices('select /* src_http.| */')).toEqual([]);
});

test('@D09 №052 UTF-16 replacement respects quoted identifiers', () => {
  expect(choices('SELECT \'🌲\', "я"."су|мм" FROM "src_http" AS "я"')).toEqual([
    'SELECT \'🌲\', "я"."сумма" FROM "src_http" AS "я"',
  ]);
  expect(choices('select src_http."су| FROM src_http')).toEqual([
    'select src_http."сумма" FROM src_http',
  ]);
  expect(choices('select src_http.|"id"')).toContain('select src_http."id"');
  expect(choices('select src_http."a|""b"')).toEqual(['select src_http."a""b"']);
  expect(choices('select src_http."a|')).toEqual(['select src_http."a""b"']);
});

test('@D09 №051 Lua completes records and params with legal field syntax', () => {
  const lua = (text: string) => choices(text, 'lua');
  expect(lua('return inputs.s|')).toEqual(['return inputs.src_http']);
  expect(lua('inputs.src_http.|')).toEqual(['inputs.src_http.records']);
  expect(lua('inputs.src_http.records[1].en|')).toEqual(['inputs.src_http.records[1]["end"]']);
  expect(lua('inputs["src_http"].records[i].су|')).toEqual([
    'inputs["src_http"].records[i]["сумма"]',
  ]);
  expect(lua("inputs['more'].records[1].pr|")).toEqual(["inputs['more'].records[1].price"]);
  expect(lua('params.pe|')).toEqual(['params.period_from']);
  expect(lua('inputs.more.records[1].en|')).toEqual([]);
  expect(lua('inputs.old.|')).toEqual([]);
  expect(lua('-- inputs.|')).toEqual([]);
  expect(lua('return "inputs.|"')).toEqual([]);
});

test('@D09 №052 SQL preserves clauses after unfinished quotes and replaces the whole next word', () => {
  expect(choices('select more."p| FROM "more"')).toEqual(['select more."price" FROM "more"']);
  expect(choices('select more."p| FROM "-more"')).toEqual(['select more."price" FROM "-more"']);
  expect(choices('select more.|price from more')).toContain('select more.id from more');
});

test('@D09 №052 SQL resolves aliases and duplicate fields in comma-separated inputs', () => {
  expect(choices('select i| from src_http x, more y')).toEqual([
    'select x.id from src_http x, more y',
    'select y.id from src_http x, more y',
  ]);
  expect(choices('select y.| from src_http x, more y')).toContain(
    'select y.price from src_http x, more y',
  );
  expect(choices('select * from src_http x, m|')).toEqual(['select * from src_http x, more']);
});
