import { useDebouncedValue } from '@mantine/hooks';
import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { readCatalog } from '../../../entities/report';
import { formatJson, loadBase } from '../../../entities/report-draft';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import { createDashboard, pageParams, readError } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import dialog from '../../../shared/ui/Confirm.module.css';
import { Failure } from '../../../shared/ui/Failure';
import { Paging } from '../../../shared/ui/Paging';
import styles from '../../../shared/ui/Resource.module.css';
import { fromReport } from '../model/fromReport';
import { parseTransfer } from '../model/transfer';
import graph from './Graph.module.css';
import css from './Transfer.module.css';

type Draft = ReturnType<typeof fromReport>;
export type TransferState = {
  mode: 'report' | 'file';
  draft?: Draft;
  request?: Promise<Draft | string>;
  failure?: Error;
};
type Props = { initial: TransferState; close: () => void; created: (id: string) => void };

async function readFile(file: File): Promise<Draft> {
  if (file.size > 10 * 1024 * 1024) throw new Error('Выберите файл до 10 МиБ.');
  try {
    const raw = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer());
    return { raw, warnings: [] };
  } catch {
    throw new Error('Не удалось прочитать файл. Выберите JSON в кодировке UTF-8.');
  }
}

async function convert(id: string) {
  const base = await loadBase(id, new AbortController().signal);
  if (base.archived) throw new Error('Отчёт в архиве.');
  const result = fromReport(base.text);
  return { ...result, raw: formatJson(result.raw).text };
}

async function create(text: string) {
  const result = await createDashboard({ body: parseTransfer(text), bodySerializer: () => text });
  if (!result.data) throw readError(result);
  return result.data.id;
}

export default function Transfer({ initial, close, created }: Props) {
  const ref = useRef<HTMLDialogElement>(null);
  const client = useQueryClient();
  const { version, clearFailure } = useSessionState();
  const mode = initial.mode;
  const [draft, setDraft] = useState(initial.draft);
  const [failure, setFailure] = useState(initial.failure);
  const [request, setRequest] = useState(initial.request);
  const saving = !!draft && !!request;
  useLayoutEffect(() => {
    const element = ref.current!;
    element.showModal();
    return () => element.close();
  }, []);
  useLayoutEffect(() => {
    if (failure) ref.current?.querySelector('textarea')?.focus();
  }, [failure]);
  useBeforeSessionCheck(() => {
    client.setQueryData(['dashboard-transfer', version], { mode, draft, request, failure });
  });
  useEffect(() => {
    if (!request) return;
    let active = true;
    void request.then(
      (result) => {
        if (!active) return;
        if (typeof result === 'string') created(result);
        else {
          setDraft(result);
          setRequest(undefined);
        }
      },
      (error: Error) => {
        if (!active) return;
        setFailure(error);
        setRequest(undefined);
      },
    );
    return () => {
      active = false;
    };
  }, [request, created]);
  function start(next: Promise<Draft | string>) {
    setFailure(undefined);
    setRequest(next);
  }
  return (
    <dialog
      ref={ref}
      className={dialog.dialog + ' ' + css.transfer}
      aria-labelledby="transfer-title"
      onCancel={(event) => {
        event.preventDefault();
        if (!saving) close();
      }}
    >
      <h3 id="transfer-title">{mode === 'report' ? 'Дашборд из отчёта' : 'Импорт JSON'}</h3>
      <div className={css.content}>
        {draft ? (
          <>
            {draft.warnings.map((warning) => (
              <p key={warning} className={styles.conflict}>
                {warning}
              </p>
            ))}
            <p>Проверьте название, запросы и ссылки на источники в этом экземпляре Prism.</p>
            <label>
              Конфигурация JSON
              <textarea
                autoFocus
                className={graph.query}
                rows={13}
                spellCheck={false}
                value={draft.raw}
                disabled={saving}
                onChange={(e) => {
                  setDraft({ ...draft, raw: e.target.value });
                  setFailure(undefined);
                }}
              />
            </label>
          </>
        ) : mode === 'report' ? (
          <Reports choose={(id) => start(convert(id))} pending={!!request} />
        ) : (
          <label>
            Файл JSON
            <input
              type="file"
              accept=".json,application/json"
              disabled={!!request}
              onChange={(e) => {
                const file = e.target.files?.[0];
                if (file) start(readFile(file));
                e.target.value = '';
              }}
            />
          </label>
        )}
        {request && !draft && <span role="status">Читаем конфигурацию…</span>}
        {failure && <Failure error={failure} />}
        <div className={styles.row}>
          <button disabled={saving} onClick={close}>
            Отмена
          </button>
          {draft && (
            <button
              className={styles.create}
              disabled={saving}
              onClick={() => {
                clearFailure('/api/v1/dashboards');
                start(create(draft.raw));
              }}
            >
              {saving ? 'Создаём…' : 'Создать черновик'}
            </button>
          )}
        </div>
      </div>
    </dialog>
  );
}

function Reports({ choose, pending }: { choose: (id: string) => void; pending: boolean }) {
  const { version, state, clearFailure } = useSessionState();
  const denied = state.failure?.path === '/api/v1/reports';
  const [search, setSearch] = useState('');
  const [q] = useDebouncedValue(search, 300);
  const [page, setPage] = useState(1);
  const offset = (page - 1) * pageParams().limit;
  const { data, error, isFetching, refetch } = useSourceQuery(
    ['transfer-reports', version, q, page],
    q === search && !denied,
    (signal) => readCatalog({ q: q || undefined, offset, archived: false }, true, signal),
  );
  const options = data?.items.filter(
    (row) => row.actions.edit && !('archived' in row && row.archived),
  );
  return (
    <>
      <div className={styles.filters}>
        <label>
          Поиск отчёта
          <input
            type="search"
            disabled={pending}
            value={search}
            onChange={(e) => {
              setSearch(e.target.value);
              setPage(1);
            }}
          />
        </label>
      </div>
      {denied ? (
        <button onClick={() => clearFailure('/api/v1/reports')}>Повторить загрузку отчётов</button>
      ) : error ? (
        <Failure error={error} retry={() => refetch()} />
      ) : !data || isFetching || q !== search ? (
        <span role="status">Загружаем отчёты…</span>
      ) : (
        <>
          {data.total > pageParams().limit && (
            <Paging page={page} total={data.total} setPage={setPage} />
          )}
          {options?.length ? (
            <form
              className={styles.filters}
              onSubmit={(e) => {
                e.preventDefault();
                choose(String(new FormData(e.currentTarget).get('id')));
              }}
            >
              <label>
                Отчёт
                <select name="id" required disabled={pending}>
                  {options.map((row) => (
                    <option key={row.id} value={row.id}>
                      {row.title} ({row.name})
                    </option>
                  ))}
                </select>
              </label>
              <button className={styles.create} disabled={pending}>
                Преобразовать
              </button>
            </form>
          ) : (
            <span role="status">На этой странице нет отчётов для редактирования.</span>
          )}
        </>
      )}
    </>
  );
}
