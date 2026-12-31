import { CircleAlert, LoaderCircle, Maximize2, Minimize2 } from 'lucide-react';
import { useRef, useState } from 'react';
import { resultSummary } from '../model/completeness';
import type { CheckExport } from './Export';
import { Conversion, hasConversionDraft } from './Conversion';
import { Rows } from './Rows';
import css from './Result.module.css';

import type { ExecutionResult } from '../model/session';

type View = 'drilldown' | 'table' | 'chart' | 'statistics' | 'json';

type Props = {
  canCreate: boolean;
  checkExport: CheckExport;
  results?: ExecutionResult[];
  sql: boolean;
  view: View;
  state?: Record<string, unknown>;
  change: (patch: Record<string, unknown>) => void;
  height: number;
  onHeight: (height: number) => void;
};

function showResult(dialog: HTMLDialogElement | null) {
  dialog?.showModal();
}

export function Result({
  canCreate,
  checkExport,
  results,
  sql,
  view,
  state,
  change,
  height,
  onHeight,
}: Props) {
  const [selected, select] = useState(() => results?.find((item) => hasConversionDraft(item.data)));
  if (selected && !results?.includes(selected)) select(undefined);
  const result = selected ?? results?.at(-1);
  const [full, setFull] = useState(false);
  const origin = useRef(0);
  const [page, setPage] = useState(1);
  function resize(value: number) {
    onHeight(Math.max(200, Math.min(1200, Math.round(value))));
  }
  function onView(resultView: View) {
    change({ resultView });
  }
  const data = result?.data;
  const index = result ? results?.indexOf(result) : undefined;
  const chartKey = 'charts' + index;
  const views = (
    <>
      <button aria-pressed={view === 'table'} onClick={() => onView('table')}>
        Таблица
      </button>
      <button aria-pressed={view === 'chart'} onClick={() => onView('chart')}>
        График
      </button>
      <button aria-pressed={view === 'drilldown'} onClick={() => onView('drilldown')}>
        Детализация
      </button>
      <button aria-pressed={view === 'statistics'} onClick={() => onView('statistics')}>
        Статистика
      </button>
      <button aria-pressed={view === 'json'} onClick={() => onView('json')}>
        JSON
      </button>
      {data && canCreate && (
        <Conversion
          key={index}
          data={data}
          steps={result.steps}
          saved={state?.[chartKey]}
          chart={view === 'chart'}
          checkExport={checkExport}
        />
      )}
    </>
  );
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
        <p role="status">
          {data.completeness !== 'complete' && <CircleAlert size={15} aria-hidden />}{' '}
          {resultSummary(data)}
        </p>
        {data.warning && (
          <p role="status">
            <CircleAlert size={15} aria-hidden /> {data.warning}
          </p>
        )}
        {view === 'json' ? (
          <pre className={css.scroll} tabIndex={0}>
            {result?.raw}
          </pre>
        ) : (
          <Rows
            key={index}
            checkExport={checkExport}
            chart={
              view === 'chart'
                ? { saved: state?.[chartKey], save: (value) => change({ [chartKey]: value }) }
                : undefined
            }
            data={data}
            drill={view === 'drilldown'}
            statistics={view === 'statistics'}
            page={page}
            setPage={setPage}
          />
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
          onClose={(event) => {
            if (event.target === event.currentTarget) setFull(false);
          }}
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
