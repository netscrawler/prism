import { useId } from 'react';
import { X } from 'lucide-react';
import {
  aggregates,
  arithmetic,
  comparisons,
  joinTypes,
  windowFunctions,
  type Aggregate,
  type Condition,
  type Operation,
  type Source,
} from '../model/builder';
import css from './Exploration.module.css';
import styles from './OperationFields.module.css';

export const operationNames: Record<Operation['kind'], string> = {
  columns: 'Колонки',
  join: 'Соединение (JOIN)',
  filter: 'Фильтр',
  calculate: 'Вычисление',
  group: 'Группировка',
  window: 'Оконная функция',
  subquery: 'Подзапрос',
  cte: 'CTE',
  sort: 'Сортировка',
  limit: 'Лимит',
};

function predicate(column: string): Condition {
  return { column, op: '=', value: '' };
}

const aggregateNames = {
  COUNT: 'Количество',
  SUM: 'Сумма',
  AVG: 'Среднее',
  MIN: 'Минимум',
  MAX: 'Максимум',
};

function count(): Aggregate {
  return { fn: 'COUNT', column: '', alias: aggregateNames.COUNT };
}

export function newOperation(
  kind: Operation['kind'],
  columns: string[],
  source: Source,
): Operation {
  const column = columns[0] ?? '';
  switch (kind) {
    case 'columns':
      return { kind, columns: [column] };
    case 'join':
      return {
        kind,
        type: 'INNER',
        source: source.kind === 'duckdb' ? { kind: 'duckdb', table: '' } : { ...source, table: '' },
        left: column,
        right: '',
        fields: [{ column: '', alias: '' }],
      };
    case 'window':
      return { kind, fn: 'ROW_NUMBER', partition: '', order: column, direction: 'ASC', alias: '' };
    case 'subquery':
    case 'cte':
      return { kind, alias: '' };
    case 'filter':
      return { kind, condition: { logic: 'AND', conditions: [predicate(column)] } };
    case 'calculate':
      return { kind, column, op: '+', operand: 'column', value: columns[1] ?? '', alias: '' };
    case 'group':
      return { kind, columns: [column], aggregates: [count()] };
    case 'sort':
      return { kind, column, direction: 'ASC' };
    case 'limit':
      return { kind, count: 100 };
  }
}

function choice<T extends string>(
  title: string,
  values: readonly T[],
  current: T,
  change: (next: T) => void,
  names?: Record<T, string>,
) {
  return (
    <label>
      {title}
      <select value={current} onChange={(e) => change(e.target.value as T)}>
        {values.map((item) => (
          <option key={item} value={item}>
            {names?.[item] ?? item}
          </option>
        ))}
      </select>
    </label>
  );
}

function remove(title: string, action: () => void) {
  return (
    <button type="button" aria-label={title} title={title} onClick={action}>
      <X size={15} aria-hidden />
    </button>
  );
}

type Table = { schema?: string; name: string; columns: { name: string }[] };

export function tableFields(
  source: Source,
  tables: Table[],
  change: (next: Source) => void,
  right = false,
) {
  const suffix = right ? ' справа' : '';
  const list = right ? 'join-tables' : 'builder-tables';
  if (source.kind === 'postgres')
    return (
      <>
        <label>
          Схема{suffix}
          <input
            value={source.schema}
            onChange={(e) => change({ ...source, schema: e.target.value })}
          />
        </label>
        <label>
          Таблица{suffix}
          <input
            list={list}
            value={source.table}
            onChange={(e) => change({ ...source, table: e.target.value })}
          />
        </label>
        <datalist id={list}>
          {tables.map((t) => (
            <option key={t.name} value={t.name} />
          ))}
        </datalist>
      </>
    );
  return (
    <label>
      Результат{suffix}
      <select value={source.table} onChange={(e) => change({ ...source, table: e.target.value })}>
        {!tables.some((t) => t.name === source.table) && (
          <option value={source.table}>{source.table || 'Выберите результат'}</option>
        )}
        {tables.map((t, i) => (
          <option key={t.name} value={t.name}>
            {i + 1}. {t.name} · {t.columns.map((c) => c.name).join(', ')}
          </option>
        ))}
      </select>
    </label>
  );
}

export function OperationFields({
  value,
  columns,
  tables,
  sensitive,
  onChange,
}: {
  value: Operation;
  columns: string[];
  tables: Table[];
  sensitive: (column: string) => boolean;
  onChange: (next: Operation) => void;
}) {
  const list = useId();
  const first = columns[0] ?? '';
  function field(
    title: string,
    text: string,
    change: (next: string) => void,
    options?: string,
    placeholder?: string,
  ) {
    return (
      <label>
        {title}
        <input
          list={options}
          value={text}
          placeholder={placeholder}
          onChange={(e) => change(e.target.value)}
        />
      </label>
    );
  }
  function filter(
    item: Condition,
    change: (next: Condition) => void,
    depth = 0,
    drop?: React.ReactNode,
  ): React.ReactNode {
    if (!('logic' in item))
      return (
        <div className={css.fields}>
          {field(
            'Колонка',
            item.column,
            (column) =>
              change({ ...item, column, value: sensitive(item.column) ? '' : item.value }),
            list,
          )}
          {choice('Сравнение', comparisons, item.op, (op) =>
            change({ ...item, op, value: op.startsWith('IS ') ? '' : item.value }),
          )}
          {!item.op.startsWith('IS ') &&
            (sensitive(item.column) ? (
              <label>
                Значение
                <input
                  type="password"
                  autoComplete="new-password"
                  value={item.value}
                  onChange={(e) => change({ ...item, value: e.target.value })}
                />
                <small>Значение не сохраняется.</small>
              </label>
            ) : (
              field('Значение', item.value, (value) => change({ ...item, value }))
            ))}
          {drop}
        </div>
      );
    const { conditions } = item;
    const add = (child: Condition) => change({ ...item, conditions: [...conditions, child] });
    return (
      <div role="group" aria-label="Группа условий" className={styles.group}>
        <div className={css.fields}>
          {choice(
            'Связь условий',
            ['AND', 'OR'] as const,
            item.logic,
            (logic) => change({ ...item, logic }),
            { AND: 'Все (AND)', OR: 'Любое (OR)' },
          )}
          {drop}
        </div>
        {conditions.map((child, i) => (
          <div key={i}>
            {filter(
              child,
              (next) =>
                change({ ...item, conditions: conditions.map((c, j) => (i === j ? next : c)) }),
              depth + 1,
              conditions.length > 1 &&
                remove('Удалить условие ' + (i + 1), () =>
                  change({ ...item, conditions: conditions.filter((_, j) => i !== j) }),
                ),
            )}
          </div>
        ))}
        <div className={css.fields}>
          <button type="button" onClick={() => add(predicate(first))}>
            Добавить условие
          </button>
          {depth < 15 && (
            <button
              type="button"
              onClick={() =>
                add({ logic: item.logic === 'AND' ? 'OR' : 'AND', conditions: [predicate(first)] })
              }
            >
              Добавить группу
            </button>
          )}
        </div>
      </div>
    );
  }
  function fields() {
    switch (value.kind) {
      case 'join': {
        const { source, fields } = value;
        const available =
          source.kind === 'postgres' ? tables.filter((t) => t.schema === source.schema) : tables;
        const selected = available.find((t) => t.name === source.table);
        const rightList = list + '-right';
        return (
          <>
            <div className={css.fields}>
              {choice(
                'Тип соединения',
                joinTypes,
                value.type,
                (type) => onChange({ ...value, type }),
                {
                  INNER: 'Совпадения (INNER)',
                  LEFT: 'Все слева (LEFT)',
                },
              )}
              {tableFields(source, available, (source) => onChange({ ...value, source }), true)}
            </div>
            <datalist id={rightList}>
              {selected?.columns.map((c) => (
                <option key={c.name} value={c.name} />
              ))}
            </datalist>
            <div className={css.fields}>
              {field('Ключ слева', value.left, (left) => onChange({ ...value, left }), list)}
              {field(
                'Ключ справа',
                value.right,
                (right) => onChange({ ...value, right }),
                rightList,
              )}
            </div>
            {fields.map((item, i) => {
              const edit = (column: string, alias: string) =>
                onChange({
                  ...value,
                  fields: fields.map((f, j) => (i === j ? { column, alias } : f)),
                });
              return (
                <div key={i} className={css.fields}>
                  {field(
                    'Колонка справа ' + (i + 1),
                    item.column,
                    (column) => edit(column, item.alias === item.column ? column : item.alias),
                    rightList,
                  )}
                  {field('Имя результата ' + (i + 1), item.alias, (alias) =>
                    edit(item.column, alias),
                  )}
                  {fields.length > 1 &&
                    remove('Убрать колонку справа ' + (i + 1), () =>
                      onChange({ ...value, fields: fields.filter((_, j) => i !== j) }),
                    )}
                </div>
              );
            })}
            <button
              type="button"
              onClick={() => onChange({ ...value, fields: [...fields, { column: '', alias: '' }] })}
            >
              Добавить колонку справа
            </button>
          </>
        );
      }
      case 'subquery':
      case 'cte':
        return field(value.kind === 'cte' ? 'Имя CTE' : 'Имя подзапроса', value.alias, (alias) =>
          onChange({ ...value, alias }),
        );
      case 'columns':
      case 'group': {
        const grouping = value.kind === 'group';
        const names = value.columns;
        const change = (columns: string[]) => onChange({ ...value, columns });
        return (
          <>
            {names.map((name, i) => (
              <div className={css.fields} key={i}>
                {field(
                  (grouping ? 'Группировать по ' : 'Колонка ') + (i + 1),
                  name,
                  (next) => change(names.map((n, j) => (i === j ? next : n))),
                  list,
                )}
                {(grouping || names.length > 1) &&
                  remove('Убрать колонку ' + (i + 1), () =>
                    change(names.filter((_, j) => i !== j)),
                  )}
              </div>
            ))}
            <button
              type="button"
              onClick={() => change([...names, columns.find((c) => !names.includes(c)) ?? ''])}
            >
              {grouping ? 'Добавить группировку' : 'Добавить колонку'}
            </button>
            {value.kind === 'group' && (
              <>
                {value.aggregates.map((item, i) => {
                  const edit = (patch: Partial<Aggregate>) =>
                    onChange({
                      ...value,
                      aggregates: value.aggregates.map((a, j) =>
                        i === j ? { ...item, ...patch } : a,
                      ),
                    });
                  return (
                    <div key={i} className={css.fields}>
                      {choice(
                        'Агрегация',
                        aggregates,
                        item.fn,
                        (fn) =>
                          edit({
                            fn,
                            alias:
                              item.alias === aggregateNames[item.fn]
                                ? aggregateNames[fn]
                                : item.alias,
                          }),
                        aggregateNames,
                      )}
                      {field(
                        'Колонка для расчёта',
                        item.column,
                        (column) => edit({ column }),
                        list,
                        item.fn === 'COUNT' ? 'Все строки' : undefined,
                      )}
                      {field('Имя результата', item.alias, (alias) => edit({ alias }))}
                      {remove('Убрать агрегацию ' + (i + 1), () =>
                        onChange({
                          ...value,
                          aggregates: value.aggregates.filter((_, j) => i !== j),
                        }),
                      )}
                    </div>
                  );
                })}
                <button
                  type="button"
                  onClick={() => onChange({ ...value, aggregates: [...value.aggregates, count()] })}
                >
                  Добавить агрегацию
                </button>
              </>
            )}
          </>
        );
      }
      case 'filter':
        return filter(value.condition, (condition) => onChange({ ...value, condition }));
      case 'calculate':
        return (
          <div className={css.fields}>
            {field('Левая колонка', value.column, (column) => onChange({ ...value, column }), list)}
            {choice('Действие', arithmetic, value.op, (op) => onChange({ ...value, op }))}
            {choice(
              'Второй операнд',
              ['column', 'number'] as const,
              value.operand,
              (operand) => onChange({ ...value, operand, value: '' }),
              { column: 'Колонка', number: 'Число' },
            )}
            {value.operand === 'column'
              ? field(
                  'Правая колонка',
                  value.value,
                  (next) => onChange({ ...value, value: next }),
                  list,
                )
              : field('Число', value.value, (next) => onChange({ ...value, value: next }))}
            {field('Имя результата', value.alias, (alias) => onChange({ ...value, alias }))}
          </div>
        );
      case 'window':
      case 'sort':
        return (
          <div className={css.fields}>
            {value.kind === 'window' ? (
              <>
                {choice('Функция', windowFunctions, value.fn, (fn) => onChange({ ...value, fn }))}
                {field(
                  'Разбить по',
                  value.partition,
                  (partition) => onChange({ ...value, partition }),
                  list,
                  'Все строки',
                )}
                {field(
                  'Сортировать по',
                  value.order,
                  (order) => onChange({ ...value, order }),
                  list,
                )}
              </>
            ) : (
              field('Колонка', value.column, (column) => onChange({ ...value, column }), list)
            )}
            {choice(
              'Направление',
              ['ASC', 'DESC'] as const,
              value.direction,
              (direction) => onChange({ ...value, direction }),
              { ASC: 'По возрастанию', DESC: 'По убыванию' },
            )}
            {value.kind === 'window' &&
              field('Имя результата', value.alias, (alias) => onChange({ ...value, alias }))}
          </div>
        );
      case 'limit':
        return (
          <label>
            Число строк
            <input
              type="number"
              min={1}
              value={value.count || ''}
              onChange={(e) => onChange({ ...value, count: Number(e.target.value) })}
            />
          </label>
        );
    }
  }
  return (
    <div className={styles.editor}>
      <datalist id={list}>
        {columns.map((name, i) => (
          <option key={i} value={name} />
        ))}
      </datalist>
      {fields()}
    </div>
  );
}
