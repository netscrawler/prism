import { CircleAlert, LoaderCircle, Maximize2, Minimize2 } from 'lucide-react';
import { useRef, useState } from 'react';
import { pageParams, type ExecuteExplorationResponse } from '../../../shared/api';
import { Paging } from '../../../shared/ui/Paging';
import css from './Result.module.css';

import type { ExecutionResult } from '../model/session';

type Props = {
  results?: ExecutionResult[];
  sql: boolean;
  json: boolean;
  onView: (json: boolean) => void;
  height: number;
  onHeight: (height: number) => void;
};

function Rows({
  data: { columns, rows, name },
  page,
  setPage,
}: {
  data: ExecuteExplorationResponse;
  page: number;
  setPage: (page: number) => void;
}) {
  const { limit } = pageParams();
  const alignment = columns.map(({ type }) =>
    ['number', 'integer', 'duration'].includes(type) ? css.number : undefined,
  );
  return (
    <>
      {!rows.length && <p role="status">В таблице нет строк.</p>}
      <div
        key={page}
        className={css.scroll}
        tabIndex={0}
        role="region"
        aria-label="Строки результата"
      >
        <table aria-label={name}>
          <thead>
            <tr>
              {columns.map(({ name }, i) => (
                <th key={i} scope="col" className={alignment[i]}>
                  {name}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.slice((page - 1) * limit, page * limit).map((row, i) => (
              <tr key={i}>
                {row.map((value, j) => (
                  <td key={j} className={alignment[j]}>
                    {value === null ? <em>NULL</em> : String(value)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {rows.length > limit && <Paging page={page} total={rows.length} setPage={setPage} />}
    </>
  );
}

function showResult(dialog: HTMLDialogElement | null) {
  dialog?.showModal();
}

export function Result({ results, sql, json, onView, height, onHeight }: Props) {
  const [selected, select] = useState<ExecutionResult>();
  if (selected && !results?.includes(selected)) select(undefined);
  const result = selected ?? results?.at(-1);
  const [full, setFull] = useState(false);
  const origin = useRef(0);
  const [page, setPage] = useState(1);
  function resize(value: number) {
    onHeight(Math.max(200, Math.min(1200, Math.round(value))));
  }
  const views = (
    <>
      <button aria-pressed={!json} onClick={() => onView(false)}>
        Таблица
      </button>
      <button aria-pressed={json} onClick={() => onView(true)}>
        JSON
      </button>
    </>
  );
  const data = result?.data;
  if (!data && page !== 1) setPage(1);
  function content() {
    if (result?.loading)
      return (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> {sql ? 'Выполняем запрос…' : 'Читаем таблицу…'}
        </p>
      );
    if (result?.error)
      return (
        <p role="alert">
          <CircleAlert size={15} aria-hidden /> {result.error}
        </p>
      );
    if (!data && sql) return <p>Здесь появятся результаты запросов.</p>;
    if (!data) return <p>Выберите таблицу и нажмите «Выполнить».</p>;
    return (
      <>
        {data.warning && (
          <p role="status">
            <CircleAlert size={15} aria-hidden /> {data.warning}
          </p>
        )}
        {json ? (
          <pre className={css.scroll} tabIndex={0}>
            {result?.raw}
          </pre>
        ) : (
          <Rows data={data} page={page} setPage={setPage} />
        )}
      </>
    );
  }
  return (
    <section className={css.panel} aria-label="Результат" style={{ height }}>
      <div className={css.bar}>
        {views}
        {results &&
          results.length > 1 &&
          results.map((item, i) => (
            <button
              key={i}
              aria-pressed={item === result}
              onClick={() => {
                select(item);
                setPage(1);
              }}
            >
              Запрос {i + 1}
              {item.loading ? '…' : item.error ? ' · ошибка' : ''}
            </button>
          ))}
        {result?.duration !== undefined && <span>{result.duration} мс</span>}
        {data && <code>{data.name}</code>}
        <button disabled={!data} onClick={() => setFull(true)}>
          <Maximize2 size={15} aria-hidden />
          На весь экран
        </button>
      </div>
      {full ? (
        <dialog
          ref={showResult}
          className={css.panel}
          aria-label="Результат"
          onClose={() => setFull(false)}
        >
          <div className={css.bar}>
            {views}
            <button onClick={(event) => event.currentTarget.closest('dialog')?.close()}>
              <Minimize2 size={15} aria-hidden />
              Выйти из полноэкранного режима
            </button>
          </div>
          {content()}
        </dialog>
      ) : (
        content()
      )}
      <div
        role="separator"
        tabIndex={0}
        className={css.resize}
        aria-label="Высота результата"
        aria-valuemin={200}
        aria-valuemax={1200}
        aria-valuenow={height}
        aria-valuetext={height + ' пикс.'}
        onPointerDown={(event) => {
          if (!event.isPrimary || event.button !== 0) return;
          event.currentTarget.setPointerCapture(event.pointerId);
          origin.current = height - event.clientY;
        }}
        onPointerMove={(event) => {
          if (event.currentTarget.hasPointerCapture(event.pointerId))
            resize(origin.current + event.clientY);
        }}
        onKeyDown={(event) => {
          if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
          event.preventDefault();
          resize(height + (event.key === 'ArrowDown' ? 20 : -20));
        }}
      />
    </section>
  );
}
