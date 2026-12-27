import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { lazy, Suspense, useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation } from 'react-router';
import { ReportActions } from '../../../entities/report';
import { inspect, loadBase, type Base } from '../../../entities/report-draft';
import { useSessionState } from '../../../entities/session';
import { runDate } from '../../../entities/run';
import { listReportVersions, readError, type ReportVersionMetadata } from '../../../shared/api';
import { isReportPath, linkTo, usePageError } from '../../../shared/routes';
import { Confirm } from '../../../shared/ui/Confirm';
import { rollback, snapshot } from '../api/history';
import { Failure } from '../../../shared/ui/Failure';
import { Diff } from './Diff';
import modal from '../../../shared/ui/Confirm.module.css';
import styles from './Versions.module.css';

const Schema = lazy(() => import('../../../widgets/report-graph'));
const limit = 20;
type Props = { id: string; version?: string; node?: string };

type View = { target: number; schema: boolean; selected: string };
type Selection = { view?: View; setView: (view: View) => void };

export function Versions(props: Props) {
  const { state } = useSessionState();
  const [view, setView] = useState<View>();
  const { key } = useLocation();
  useLayoutEffect(() => setView(undefined), [key]);
  if (state.status !== 'authenticated') return null;
  return <DocumentHistory {...props} view={view} setView={setView} />;
}

function DocumentHistory({ id, version, node, view, setView }: Props & Selection) {
  const { state, clearFailure } = useSessionState();
  const failure = state.failure?.path;
  const [unavailable, setUnavailable] = useState<Error>();
  const path = '/api/v1/reports/' + id;
  const denied =
    failure === path ||
    failure?.startsWith(path + '/versions') ||
    failure === path + '/diff' ||
    failure === path + '/rollback' ||
    failure === '/api/v1/components';
  const current = useQuery({
    enabled: !denied && !unavailable,
    queryKey: ['version-base', id],
    queryFn: ({ signal }) => loadBase(id, signal),
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
  usePageError(current.error, denied);
  return (
    <>
      <ReportActions
        id={!denied && !unavailable && current.data && !current.error ? id : undefined}
        archived={current.data?.archived}
        manage={current.data?.actions?.manage}
        history
      />
      {denied && failure ? (
        <button onClick={() => clearFailure(failure)}>Повторить</button>
      ) : unavailable ? (
        <Failure
          error={unavailable}
          retry={async () => {
            await current.refetch();
            setUnavailable(undefined);
          }}
        />
      ) : current.error ? (
        <Failure error={current.error} retry={current.refetch} />
      ) : !current.data ? (
        <p role="status">Загружаем отчёт…</p>
      ) : version && !Number.isSafeInteger(Number(version)) ? (
        <p role="alert">Неверный номер версии.</p>
      ) : (
        <History
          key={JSON.stringify([version ?? current.data.version, node])}
          view={view}
          setView={setView}
          id={id}
          target={Number(version ?? current.data.version)}
          node={node}
          base={current.data}
          refreshing={current.isFetching}
          reload={current.refetch}
          onUnavailable={setUnavailable}
        />
      )}
    </>
  );
}

function History({
  id,
  target,
  view,
  setView,
  node,
  base,
  refreshing,
  reload,
  onUnavailable,
}: Selection & {
  id: string;
  target: number;
  node?: string;
  base: Base;
  refreshing: boolean;
  reload: () => Promise<unknown>;
  onUnavailable: (error: Error) => void;
}) {
  const client = useQueryClient();
  const { state } = useLocation();
  const reportPath =
    isReportPath(state?.reportPath) && state.reportPath.split('/')[2] === id
      ? state.reportPath
      : linkTo('/reports/:id', { id });
  const current = Number(base.version);
  const report = inspect(base.text);
  const [offset, setOffset] = useState(Math.max(0, Math.floor((current - target) / limit) * limit));
  const { schema, selected } =
    view?.target === target ? view : { schema: true, selected: node ?? '' };
  const dialog = useRef<HTMLDialogElement>(null);
  const [from, setFrom] = useState(String(target === current ? Math.max(1, current - 1) : current));
  const [to, setTo] = useState(String(target));
  const [pair, setPair] = useState<[number, number]>();
  const [confirm, setConfirm] = useState<string>();
  const list = useQuery({
    queryKey: ['versions', id, offset],
    gcTime: 0,
    retry: false,
    queryFn: async ({ signal }) => {
      const result = await listReportVersions({ path: { id }, query: { offset, limit }, signal });
      if (!result.data) throw readError(result);
      const { total, items } = result.data;
      const rows: ReportVersionMetadata[] = items;
      if (
        !Array.isArray(rows) ||
        !Number.isSafeInteger(total) ||
        rows.some(
          (row) =>
            !Number.isSafeInteger(row?.version) ||
            row.version < 1 ||
            typeof row.author?.login !== 'string',
        )
      )
        throw new Error('Не удалось прочитать историю версий.');
      return { total, items: rows };
    },
  });
  const saved = useQuery({
    queryKey: ['snapshot', id, target],
    gcTime: 0,
    retry: false,
    queryFn: ({ signal }) => snapshot(id, target, signal),
  });
  const baseKey = ['version-base', id];
  const mutation = useMutation({
    gcTime: 0,
    networkMode: 'always',
    mutationFn: (etag: string) => rollback(id, target, etag),
    retry: false,
    onSuccess: async (data) => {
      if (client.getQueryData(baseKey) !== base) return;
      client.setQueryData(baseKey, data);
      setOffset(0);
      await Promise.all(
        ['versions', 'report-catalog', 'report', 'draft-base'].map((key) =>
          client.invalidateQueries({ queryKey: key === 'versions' ? [key, id] : [key] }),
        ),
      );
    },
    onError: async (error: Error & Partial<ReturnType<typeof readError>>) => {
      if (client.getQueryData(baseKey) !== base) return;
      if (error.status === 409 || error.status === 428) {
        setPair(undefined);
        await Promise.all([reload(), list.refetch()]);
        const fresh = client.getQueryData<Base>(baseKey);
        if (fresh?.version && !fresh.archived && Number(fresh.version) !== target) {
          setFrom(fresh.version);
          setTo(String(target));
          setPair([Number(fresh.version), target]);
        }
      }
    },
  });
  const item = saved.data;
  const busy = mutation.isPending || refreshing;
  const same = Number(from) === Number(to);
  return (
    <section className={styles.page}>
      <header>
        <h2>{report.title || report.name}</h2>
        <Link state={{ fromCatalog: state?.fromCatalog }} to={reportPath}>
          Отчёт
        </Link>
        <strong>Версии описания</strong>
      </header>
      <div className={styles.columns}>
        <section>
          <div className={styles.bar}>
            <h3>Сохранённые изменения</h3>
            {!!list.data?.total && (
              <>
                {' '}
                <span>
                  {offset + 1}–{offset + list.data.items.length} из {list.data.total}
                </span>
                <button disabled={!offset} onClick={() => setOffset(offset - limit)}>
                  Назад
                </button>
                <button
                  disabled={offset + limit >= list.data.total}
                  onClick={() => setOffset(offset + limit)}
                >
                  Далее
                </button>
                {list.data.total > 1 && (
                  <button aria-haspopup="dialog" onClick={() => dialog.current?.showModal()}>
                    Сравнить
                  </button>
                )}
              </>
            )}
          </div>
          {list.error ? (
            <Failure onUnavailable={onUnavailable} error={list.error} retry={list.refetch} />
          ) : !list.data ? (
            <p role="status">Загружаем историю…</p>
          ) : !list.data.items.length ? (
            <p>Нет версий.</p>
          ) : (
            <table aria-label="Версии описания">
              <thead>
                <tr>
                  <th>Версия</th>
                  <th>Автор и время</th>
                  <th>Комментарий</th>
                </tr>
              </thead>
              <tbody>
                {list.data.items.map((row) => (
                  <tr key={row.version} aria-current={row.version === target ? 'true' : undefined}>
                    <td>
                      <Link
                        state={{ reportPath, fromCatalog: state?.fromCatalog }}
                        to={linkTo('/reports/:id/versions/:version', {
                          id,
                          version: String(row.version),
                        })}
                      >
                        Версия {row.version}
                      </Link>
                      {row.version === current && <small>Текущая</small>}
                    </td>
                    <td>
                      {row.author.login}
                      <small>{runDate(row.created_at)}</small>
                    </td>
                    <td>{row.comment || '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
        <section>
          <div className={styles.bar}>
            <h3>Версия {target}</h3>
            <button
              aria-pressed={schema}
              onClick={() => setView({ target, schema: true, selected })}
            >
              Схема
            </button>
            <button
              aria-pressed={!schema}
              onClick={() => setView({ target, schema: false, selected })}
            >
              JSON
            </button>
            {base.archived ? (
              <span>Отчёт в архиве</span>
            ) : (
              item &&
              target !== current && (
                <button disabled={busy} onClick={() => setConfirm(base.etag)}>
                  Откатить к версии {target}
                </button>
              )
            )}
          </div>
          {mutation.isSuccess && <p role="status">Создана версия {mutation.data.version}.</p>}
          {mutation.error && <Failure onUnavailable={onUnavailable} error={mutation.error} />}
          {saved.error ? (
            <Failure onUnavailable={onUnavailable} error={saved.error} retry={saved.refetch} />
          ) : !item ? (
            <p role="status">Загружаем снимок…</p>
          ) : schema ? (
            <Suspense fallback={<p>Загружаем схему…</p>}>
              <Schema
                text={item.text}
                selected={selected}
                select={(selected) => setView({ target, schema, selected })}
              />
            </Suspense>
          ) : (
            <pre tabIndex={0}>{item.text}</pre>
          )}
          {list.data && list.data.total > 1 && (
            <dialog className={modal.dialog} ref={dialog} aria-labelledby="compare-versions">
              <h3 id="compare-versions">Сравнение версий</h3>
              <form
                method="dialog"
                className={styles.compare}
                onSubmit={(event) => {
                  if (same || busy) return event.preventDefault();
                  setPair([Number(from), Number(to)]);
                }}
              >
                <label>
                  От версии{' '}
                  <input
                    required
                    type="number"
                    min={1}
                    max={current}
                    value={from}
                    onChange={(e) => setFrom(e.target.value)}
                  />
                </label>
                <label>
                  До версии{' '}
                  <input
                    required
                    type="number"
                    min={1}
                    max={current}
                    value={to}
                    onChange={(e) => setTo(e.target.value)}
                  />
                </label>
                {same && <span role="alert">Выберите разные версии.</span>}
                <div className={styles.bar}>
                  <button type="button" onClick={() => dialog.current?.close()}>
                    Отмена
                  </button>
                  <button disabled={busy || same}>Показать различия</button>
                </div>
              </form>
            </dialog>
          )}
          {pair && <Diff onUnavailable={onUnavailable} id={id} from={pair[0]} to={pair[1]} />}
        </section>
      </div>
      {confirm && confirm === base.etag && item && !base.archived && (
        <Confirm
          title={`Откатить «${report.name}» с версии ${current} к версии ${target}?`}
          action="Создать версию"
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            setConfirm(undefined);
            mutation.mutate(confirm);
          }}
        >
          <p>
            Будет создана новая версия. Активность — {base.active ? 'включена' : 'выключена'} →{' '}
            {item.active ? 'включена' : 'выключена'}.{' '}
            {item.active
              ? 'Запуски по расписанию будут разрешены.'
              : 'Запуски по расписанию будут отключены.'}
          </p>
          {item.references.length > 0 && (
            <p>
              Ссылки версии {target} — {item.references.join(', ')}.
            </p>
          )}
          <p>
            Права доступа сохранятся. Ссылки из версии {target} будут проверены по текущим
            подключениям, расписаниям и получателям. Старые данные, значения секретов, шаблоны и
            библиотечные скрипты не восстанавливаются.
          </p>
        </Confirm>
      )}
    </section>
  );
}
