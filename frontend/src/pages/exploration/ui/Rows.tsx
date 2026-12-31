import { useMemo, useState } from 'react';
import { pageParams, type ExecuteExplorationResponse as Table } from '../../../shared/api';
import { Paging } from '../../../shared/ui/Paging';
import { historyReducer, initialHistory, related, selection, type Row } from '../model/cells';
import { removeStep, transform, type Step } from '../model/columns';
import { tableJson } from '../model/exportTable';
import { ColumnAction, labels, typeLabel } from './ColumnAction';
import { ChevronDown, Pin } from 'lucide-react';
import { Drilldown, type DrillState } from './Drilldown';
import { Export, type CheckExport } from './Export';
import { Charts, type ChartSettings } from './Charts';
import { Statistics, type Analysis } from './Statistics';
import css from './Result.module.css';

type Point = [number, number];
type GridProps = {
  data: Table;
  rows: Row[];
  page: number;
  setPage: (page: number) => void;
  pinned?: boolean;
  choose?: (column: number) => void;
  range?: ReturnType<typeof selection>;
  pick?: (point: Point, extend: boolean, origin?: Point) => void;
};

function display(value: Row[number]) {
  if (value === null) return <em>NULL</em>;
  return value === '' ? <em>«»</em> : String(value);
}

function stepLabel(step: Step) {
  return step.op === 'cast' && step.arg ? '→ ' + typeLabel(step.arg) : labels[step.op];
}

function Grid({ data, rows, page, setPage, range, pick, pinned, choose }: GridProps) {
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
        data-pinned={pinned}
        tabIndex={0}
        role="region"
        aria-label={pick ? 'Строки результата' : 'Связи'}
      >
        <table aria-label={pick ? data.name : 'Связанные записи'}>
          <thead>
            <tr>
              {data.columns.map(({ name, type }, i) => (
                <th key={i} scope="col" className={alignment[i]}>
                  {choose ? (
                    <button
                      className={css.cell}
                      aria-label={'Колонка ' + name}
                      aria-description={typeLabel(type)}
                      aria-haspopup="dialog"
                      onClick={() => choose(i)}
                    >
                      {name} <small>{typeLabel(type)}</small>{' '}
                      {pinned && i === 0 ? (
                        <Pin size={13} aria-hidden />
                      ) : (
                        <ChevronDown size={13} aria-hidden />
                      )}
                    </button>
                  ) : (
                    name
                  )}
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
                          aria-pressed={choose ? !!active : undefined}
                          aria-haspopup={choose ? undefined : 'dialog'}
                          tabIndex={
                            index === focusRow && j === Math.min(cursor[1], data.columns.length - 1)
                              ? 0
                              : -1
                          }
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
                            if (pinned && !choose)
                              target?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
                            if (target && e.shiftKey) pick([index + dy, j + dx], true, [index, j]);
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
  const matches = useMemo(
    () => related(data.rows, row, column, data.columns[column]!.type),
    [data, row, column],
  );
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
const histories = new WeakMap<
  Table,
  typeof initialHistory & { analysis?: Analysis; drill?: DrillState }
>();
export function hasLocalSteps(data: Table) {
  return !!histories.get(data)?.present.length;
}

export function Rows({
  data: source,
  checkExport,
  currentJson,
  drill,
  statistics,
  chart,
  page,
  setPage,
}: Pick<GridProps, 'data' | 'page' | 'setPage'> & {
  checkExport: CheckExport | undefined;
  currentJson: boolean;
  drill: boolean;
  statistics: boolean;
  chart?: ChartSettings;
}) {
  const [{ history, view }, setState] = useState(() => {
    const history = histories.get(source) ?? initialHistory;
    return { history, view: transform(source, history.present) };
  });
  const { present: steps, past, future } = history;
  const { table: data, pinned, names, relatedRows } = view;
  const rows = data.rows;
  const [points, setPoints] = useState<[Point, Point]>();
  const [extend, setExtend] = useState(false);
  const [card, setCard] = useState(false);
  const [edit, setEdit] = useState<{ index: number; step: Step; before: typeof view }>();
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

  if (currentJson)
    return (
      <>
        <div className={css.tools}>
          {steps.map((step, index) => (
            <span key={index}>
              {names[index]} {stepLabel(step)} {'value' in step && display(step.value)} ·
            </span>
          ))}
          {checkExport ? (
            <Export data={data} checkExport={checkExport} jsonOnly />
          ) : (
            <span>Строк в результате · {rows.length}</span>
          )}
        </div>
        <pre className={css.scroll} tabIndex={0}>
          {tableJson(data)}
        </pre>
      </>
    );
  if (drill)
    return (
      <Drilldown
        data={data}
        initial={histories.get(source)?.drill}
        remember={(drill) =>
          histories.set(source, { ...(histories.get(source) ?? history), drill })
        }
      >
        {(records) => <Records data={records} />}
      </Drilldown>
    );
  if (chart) return <Charts checkExport={checkExport} data={data} {...chart} />;
  if (statistics) {
    return (
      <Statistics
        data={data}
        initial={histories.get(source)?.analysis}
        remember={(analysis) =>
          histories.set(source, { ...(histories.get(source) ?? history), analysis })
        }
      />
    );
  }

  function change(action: Step[] | 'undo' | 'redo') {
    const next = historyReducer(history, action);
    const view = transform(source, next.present);
    histories.set(source, next);
    setState({ history: next, view });
    setPage(1);
    setPoints(undefined);
    setEdit(undefined);
    setExtend(false);
    setCopied(undefined);
  }
  function pick(point: Point, shift: boolean, origin?: Point) {
    setPoints([(extend || shift) && points ? points[0] : (origin ?? point), point]);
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
          {steps.map((step, index) => (
            <button
              key={index}
              onClick={() =>
                setEdit({ index, step, before: transform(source, steps.slice(0, index)) })
              }
            >
              {names[index]} {stepLabel(step)} {'value' in step && display(step.value)}
            </button>
          ))}
          <button disabled={!past.length} onClick={() => change('undo')}>
            Отменить шаг
          </button>
          <button disabled={!future.length} onClick={() => change('redo')}>
            Повторить шаг
          </button>
        </div>
      )}
      {checkExport && (
        <div className={css.tools}>
          <Export data={data} checkExport={checkExport} />
        </div>
      )}
      {!rows.length && (
        <p role="status">{steps.length ? 'Нет подходящих строк.' : 'В таблице нет строк.'}</p>
      )}
      <Grid
        data={data}
        rows={rows}
        page={page}
        setPage={setPage}
        range={range}
        pick={pick}
        pinned={pinned}
        choose={(column) =>
          setEdit({ index: steps.length, step: { column, op: 'asc' }, before: view })
        }
      />
      {edit ? (
        <ColumnAction
          initial={edit.step}
          data={edit.before.table}
          pinned={edit.before.pinned}
          editing={edit.index < steps.length}
          last={edit.index === steps.length - 1}
          close={() => setEdit(undefined)}
          apply={(step) => {
            if (!step) return change(removeStep(steps, edit.index));
            const next = steps.slice();
            next[edit.index] = step;
            change(next);
          }}
        />
      ) : (
        range && (
          <div className={css.tools}>
            <button onClick={() => void copy(range.text)}>Копировать</button>
            {row && (
              <>
                <button onClick={() => change([...steps, { column, value, op: 'keep' }])}>
                  Оставить
                </button>
                <button onClick={() => change([...steps, { column, value, op: 'exclude' }])}>
                  Исключить
                </button>
                <button
                  disabled={value === null}
                  onClick={() =>
                    setEdit({
                      index: steps.length,
                      before: view,
                      step: { column, value: String(value), op: 'contains' },
                    })
                  }
                >
                  Найти похожие
                </button>
                <button onClick={() => setCard(true)}>Карточка записи</button>
                {card && (
                  <RecordCard
                    data={{ ...data, rows: relatedRows }}
                    row={row}
                    initial={column}
                    close={() => setCard(false)}
                  />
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

function Records({ data }: { data: Table }) {
  const [page, setPage] = useState(1);
  const [point, select] = useState<Point>();
  return (
    <>
      <Grid data={data} rows={data.rows} page={page} setPage={setPage} pick={select} pinned />
      {point && (
        <RecordCard
          data={data}
          row={data.rows[point[0]]!}
          initial={point[1]}
          close={() => select(undefined)}
        />
      )}
    </>
  );
}
