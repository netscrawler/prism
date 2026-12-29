import { useMemo, useState } from 'react';
import { pageParams, type ExecuteExplorationResponse as Table } from '../../../shared/api';
import { Paging } from '../../../shared/ui/Paging';
import {
  applyFilters,
  historyReducer,
  initialHistory,
  related,
  selection,
  type Filter,
  type Row,
} from '../model/cells';
import css from './Result.module.css';

type Point = [number, number];
type GridProps = {
  data: Table;
  rows: Row[];
  page: number;
  setPage: (page: number) => void;
  range?: ReturnType<typeof selection>;
  pick?: (point: Point, extend: boolean) => void;
};

function display(value: Row[number]) {
  if (value === null) return <em>NULL</em>;
  return value === '' ? <em>«»</em> : String(value);
}

function Grid({ data, rows, page, setPage, range, pick }: GridProps) {
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const [cursor, setCursor] = useState<Point>([0, 0]);
  const focusRow =
    cursor[0] >= offset && cursor[0] < Math.min(rows.length, offset + limit) ? cursor[0] : offset;
  const alignment = data.columns.map(({ type }) =>
    ['number', 'integer', 'duration'].includes(type) ? css.number : undefined,
  );
  return (
    <>
      <div
        key={page}
        className={css.scroll}
        tabIndex={0}
        role="region"
        aria-label={pick ? 'Строки результата' : 'Связи'}
      >
        <table aria-label={pick ? data.name : 'Связанные записи'}>
          <thead>
            <tr>
              {data.columns.map(({ name }, i) => (
                <th key={i} scope="col" className={alignment[i]}>
                  {name}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.slice(offset, offset + limit).map((row, i) => (
              <tr key={i}>
                {row.map((value, j) => {
                  const index = offset + i;
                  const active =
                    range &&
                    index >= range.top &&
                    index <= range.bottom &&
                    j >= range.left &&
                    j <= range.right;
                  return (
                    <td key={j} className={alignment[j]}>
                      {pick ? (
                        <button
                          className={css.cell}
                          aria-pressed={!!active}
                          tabIndex={index === focusRow && j === cursor[1] ? 0 : -1}
                          onFocus={() => setCursor([index, j])}
                          onKeyDown={(e) => {
                            const dx =
                              Number(e.key === 'ArrowRight') - Number(e.key === 'ArrowLeft');
                            const dy = Number(e.key === 'ArrowDown') - Number(e.key === 'ArrowUp');
                            if (!dx && !dy) return;
                            e.preventDefault();
                            const target = e.currentTarget
                              .closest('tbody')
                              ?.rows[i + dy]?.cells[j + dx]?.querySelector('button');
                            target?.focus();
                            if (target && e.shiftKey) pick([index + dy, j + dx], true);
                          }}
                          onClick={(e) => pick([index, j], e.shiftKey)}
                        >
                          {display(value)}
                        </button>
                      ) : (
                        display(value)
                      )}
                    </td>
                  );
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {rows.length > limit && <Paging page={page} total={rows.length} setPage={setPage} />}
    </>
  );
}

function RecordCard({
  data,
  row,
  initial,
  close,
}: {
  data: Table;
  row: Row;
  initial: number;
  close: () => void;
}) {
  const [column, setColumn] = useState(initial);
  const [page, setPage] = useState(1);
  const matches = useMemo(() => related(data.rows, row, column), [data, row, column]);
  return (
    <dialog ref={openDialog} aria-label="Карточка записи" className={css.card} onClose={close}>
      <div className={css.tools}>
        <strong>Карточка записи</strong>
        <button onClick={(e) => e.currentTarget.closest('dialog')?.close()}>Закрыть</button>
      </div>
      <dl>
        {data.columns.map(({ name }, i) => (
          <div key={i}>
            <dt>{name}</dt>
            <dd>{display(row[i]!)}</dd>
          </div>
        ))}
      </dl>
      <label>
        Поле связи{' '}
        <select
          value={column}
          onChange={(e) => {
            setColumn(Number(e.target.value));
            setPage(1);
          }}
        >
          {data.columns.map(({ name }, i) => (
            <option key={i} value={i}>
              {name}
            </option>
          ))}
        </select>
      </label>
      {matches.length ? (
        <Grid data={data} rows={matches} page={page} setPage={setPage} />
      ) : (
        <p>Связанных записей нет.</p>
      )}
    </dialog>
  );
}

function openDialog(node: HTMLDialogElement | null) {
  node?.showModal();
}

// При смене режима таблица монтируется заново. История живёт ровно столько, сколько ответ.
const histories = new WeakMap<Table, typeof initialHistory>();
const labels = { keep: 'равно', exclude: 'не равно', contains: 'содержит' };

export function Rows({ data, page, setPage }: Pick<GridProps, 'data' | 'page' | 'setPage'>) {
  const [history, setHistory] = useState(() => histories.get(data) ?? initialHistory);
  const { present: filters, past, future } = history;
  const rows = useMemo(() => applyFilters(data.rows, filters), [data, filters]);
  const [points, setPoints] = useState<[Point, Point]>();
  const [extend, setExtend] = useState(false);
  const [card, setCard] = useState(false);
  const [edit, setEdit] = useState<{ index: number; filter: Filter }>();
  const [copied, setCopied] = useState<boolean>();
  const range = useMemo(
    () => points && selection(rows, data.columns, ...points),
    [rows, data, points],
  );
  const stats = range?.stats;
  const single = range && range.top === range.bottom && range.left === range.right;
  const row = single ? rows[range.top] : undefined;
  const column = range?.left ?? 0;
  const value = row?.[column] ?? null;

  function change(action: Filter[] | 'undo' | 'redo') {
    const next = historyReducer(history, action);
    histories.set(data, next);
    setHistory(next);
    setPage(1);
    setPoints(undefined);
    setEdit(undefined);
    setExtend(false);
    setCopied(undefined);
  }
  function pick(point: Point, shift: boolean) {
    setPoints([(extend || shift) && points ? points[0] : point, point]);
    setExtend(false);
    setCopied(undefined);
    setEdit(undefined);
  }
  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }
  return (
    <>
      {(past.length > 0 || future.length > 0) && (
        <div className={css.tools}>
          {filters.map((filter, index) => (
            <button key={index} onClick={() => setEdit({ index, filter })}>
              {data.columns[filter.column]?.name} {labels[filter.op]} {display(filter.value)}
            </button>
          ))}
          <button disabled={!past.length} onClick={() => change('undo')}>
            Отменить фильтр
          </button>
          <button disabled={!future.length} onClick={() => change('redo')}>
            Повторить фильтр
          </button>
        </div>
      )}
      {!rows.length && (
        <p role="status">{filters.length ? 'Нет подходящих строк.' : 'В таблице нет строк.'}</p>
      )}
      <Grid data={data} rows={rows} page={page} setPage={setPage} range={range} pick={pick} />
      {edit ? (
        <div className={css.tools}>
          {data.columns[edit.filter.column]?.name}
          {edit.filter.op === 'contains' ? (
            <input
              aria-label="Фрагмент"
              value={String(edit.filter.value)}
              onChange={(e) =>
                setEdit({ ...edit, filter: { ...edit.filter, value: e.target.value } })
              }
            />
          ) : (
            <>
              <select
                aria-label="Условие"
                value={edit.filter.op}
                onChange={(e) =>
                  setEdit({
                    ...edit,
                    filter: { ...edit.filter, op: e.target.value as Filter['op'] },
                  })
                }
              >
                <option value="keep">равно</option>
                <option value="exclude">не равно</option>
              </select>
              {display(edit.filter.value)}
            </>
          )}
          <button
            disabled={edit.filter.op === 'contains' && edit.filter.value === ''}
            onClick={() => {
              const next = filters.slice();
              next[edit.index] = edit.filter;
              change(next);
            }}
          >
            Применить
          </button>
          {edit.index < filters.length && (
            <button onClick={() => change(filters.filter((_, i) => i !== edit.index))}>
              Удалить фильтр
            </button>
          )}
          <button onClick={() => setEdit(undefined)}>Отмена</button>
        </div>
      ) : (
        range && (
          <div className={css.tools}>
            <button onClick={() => void copy(range.text)}>Копировать</button>
            {row && (
              <>
                <button onClick={() => change([...filters, { column, value, op: 'keep' }])}>
                  Оставить
                </button>
                <button onClick={() => change([...filters, { column, value, op: 'exclude' }])}>
                  Исключить
                </button>
                <button
                  disabled={value === null}
                  onClick={() =>
                    setEdit({
                      index: filters.length,
                      filter: { column, value: String(value), op: 'contains' },
                    })
                  }
                >
                  Найти похожие
                </button>
                <button onClick={() => setCard(true)}>Карточка записи</button>
                {card && (
                  <RecordCard data={data} row={row} initial={column} close={() => setCard(false)} />
                )}
              </>
            )}
            <button aria-pressed={extend} onClick={() => setExtend(!extend)}>
              Диапазон
            </button>
            {extend && <span role="status">Выберите конец диапазона</span>}
            {!single && (
              <span role="status">
                {stats ? (
                  <>
                    Приблизительно · Сумма {stats.sum} · Среднее {stats.average} · Минимум{' '}
                    {stats.min} · Максимум {stats.max}
                  </>
                ) : (
                  'Нет числовых значений'
                )}
              </span>
            )}
            {copied && <span role="status">Скопировано.</span>}
            {copied === false && (
              <span role="alert">Не удалось скопировать. Проверьте доступ к буферу обмена.</span>
            )}
          </div>
        )
      )}
    </>
  );
}
