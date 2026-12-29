import { expect, it } from 'vitest';
import { changeSource } from './tabs';
import { formatSQL, splitSQL, suggestSQL } from './sql';

it('отделяет операторы и их параметры от строк, имён и комментариев', () => {
  const first = `select 'a;''@x', "n;", $tag$;@ignore$tag$, @a, @a /* ; /*inner*/ ; */`;
  expect(splitSQL(first + '; -- ;\nselect @b; -- конец', 'postgres')).toEqual([
    { sql: first, names: ['a'] },
    { sql: '-- ;\nselect @b', names: ['b'] },
  ]);
  expect(splitSQL("select E'a\\';';select $value", 'duckdb')).toHaveLength(2);
  expect(splitSQL('select $value, $$;$$', 'duckdb')[0]?.names).toEqual(['value']);
  expect(formatSQL("select @value, 'from x' from t where id = 1")).toBe(
    "SELECT @value, 'from x'\nFROM t\nWHERE id = 1",
  );
});

it('использует схему и псевдоним текущего оператора, тип и описание', () => {
  const table = {
    schema: 'sales',
    name: 'Orders',
    columns: [{ name: 'sum', type: 'numeric', description: 'Итог' }],
  };
  const query = 'select o.s from sales."Orders" as o';
  expect(suggestSQL(query, 10, 'postgres', [table])?.items).toEqual([
    { insert: '"sum"', label: 'sum · numeric · Итог' },
  ]);
  expect(suggestSQL(query, 10, 'postgres', [])?.items).toEqual([]);
  expect(suggestSQL('select * from ord', 17, 'postgres', [table])?.items[0]?.insert).toBe(
    '"sales"."Orders"',
  );
  expect(
    suggestSQL('select o from sales."Orders" o', 8, 'postgres', [table])?.items[0]?.insert,
  ).toBe('o');
  expect(suggestSQL('select strf', 11, 'duckdb', [])?.items[0]?.insert).toBe('strftime(');
});

it('связывает SQL с подключением, выбранным после ввода запроса', () => {
  const tab = changeSource(
    {
      id: 'a',
      state: { sqlStep: 'q' },
      steps: [{ id: 'q', mode: 'sql', execution: 'source', query: 'select 1' }],
    },
    { connection: 'sales' },
  );
  expect(tab.steps?.[0]?.sources).toEqual([tab.sources?.[0]?.id]);
});
