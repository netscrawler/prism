import { useIsMutating, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { Link, useLocation } from 'react-router';
import { ReportActions } from '../../../entities/report';
import { readBase, useDraft } from '../../../entities/report-draft';
import { can, useSession, useSessionState } from '../../../entities/session';
import {
  fieldSummary,
  getReport,
  listGroups,
  readError,
  saveReportAccess,
  type ReportFull,
  type GroupListItem,
} from '../../../shared/api';
import { linkTo, usePageError } from '../../../shared/routes';
import { PublicLinks } from './PublicLinks';
import styles from './Access.module.css';

type Audience = ReportFull['access'];

async function snapshot(id: string, { response, error }: { response?: Response; error?: unknown }) {
  if (!response?.ok) throw readError({ response, error });
  const { access, dsl }: ReportFull = await response.clone().json();
  const base = await readBase(response, id);
  if (
    typeof access?.all !== 'boolean' ||
    !Array.isArray(access.groups) ||
    !access.groups.every((g) => typeof g === 'string')
  )
    throw new Error('Не удалось прочитать права доступа.');
  let reason;
  if (base.archived) reason = 'Отчёт в архиве.';
  else if (!base.active) reason = 'Отчёт выключен.';
  else if (
    Array.isArray(dsl.parameters) &&
    dsl.parameters.some((p) => p.required && p.default == null)
  )
    reason = 'Укажите значения по умолчанию для обязательных параметров.';
  return { base, access, title: String(dsl.title || dsl.name), reason };
}

type Props = { id: string; links: boolean };

export function Access(props: Props) {
  const [missing, setMissing] = useState<ReturnType<typeof readError>>();
  usePageError(missing);
  return (
    <>
      <ReportActions />
      {missing ? (
        <>
          <p role="alert">{missing.message}</p>
          <button onClick={() => setMissing(undefined)}>Повторить</button>
        </>
      ) : (
        <ReportAccess {...props} onMissing={setMissing} />
      )}
    </>
  );
}

function ReportAccess({
  id,
  links,
  onMissing,
}: Props & { onMissing: (error: ReturnType<typeof readError>) => void }) {
  const me = useSession();
  const allowed = can(me, 'publish_reports');
  const { state, clearFailure, version } = useSessionState();
  const { dispatch } = useDraft();
  const client = useQueryClient();
  const queryKey = ['report-access', version, id];
  const path = '/api/v1/reports/' + id;
  const failure = state.failure?.path;
  const denied =
    state.failure?.code !== 'csrf_failed' &&
    (failure === path ||
      failure === path + '/access' ||
      (!links && failure === '/api/v1/groups') ||
      (links && (failure === path + '/links' || failure?.startsWith('/api/v1/links/'))));
  const current = useQuery({
    queryKey,
    queryFn: async ({ signal }) =>
      snapshot(id, await getReport({ path: { id }, signal, parseAs: 'stream' })),
    gcTime: 0,
    retry: false,
    enabled: !denied,
  });
  const groups = useQuery({
    queryKey: ['access-groups', version, id],
    queryFn: async ({ signal }): Promise<GroupListItem[]> => {
      const result = await listGroups({ signal });
      if (!result.data) throw readError(result);
      return result.data.items ?? [];
    },
    gcTime: 0,
    retry: false,
    enabled: !links && !denied,
  });
  // Проверка сессии при возврате фокуса временно размонтирует страницу.
  const { key, state: location } = useLocation();
  const reportState = { fromCatalog: location?.fromCatalog };
  const choiceKey = ['access-choice', version, id, key];
  type Choice = { access: Audience; etag: string };
  const [storedChoice, setChoice] = useState(() => client.getQueryData<Choice | null>(choiceKey));
  const choice = client.getQueryData(choiceKey) === null ? undefined : storedChoice;
  function choose(access?: Audience, etag = choice?.etag ?? current.data?.base.etag) {
    const next = access && etag ? { access, etag } : null;
    setChoice(next);
    client.setQueryData(choiceKey, next);
  }
  const mutationKey = ['save-access', version, id];
  const pending = useIsMutating({ mutationKey }) > 0;
  const save = useMutation({
    mutationKey,
    networkMode: 'always',
    mutationFn: async (body: Audience) => {
      const before = current.data?.base;
      if (!before?.etag) throw new Error('Не удалось определить ревизию.');
      const result = await saveReportAccess({
        path: { id },
        headers: { 'If-Match': before.etag },
        body,
        parseAs: 'stream',
      });
      const updated = await snapshot(id, result);
      if (updated.base.version !== before.version) throw new Error('Версия отчёта изменилась.');
      return { before, updated };
    },
    onSuccess({ before, updated }) {
      // Смена сессии очищает кеш вместе с ожидающими мутациями.
      if (!client.isMutating({ mutationKey })) return;
      dispatch({ type: 'access', before, after: updated.base, owner: me.id });
      choose(undefined);
      const active = client.getQueryState<typeof updated>(queryKey);
      if (active?.fetchStatus === 'idle' && active.data?.base.etag === before.etag)
        client.setQueryData(queryKey, updated);
      else void client.resetQueries({ queryKey, type: 'active' });
      void client.resetQueries({ queryKey: ['draft-base', version, id], type: 'active' });
      void client.invalidateQueries({ queryKey: ['report-catalog'] });
    },
    gcTime: 0,
  });
  function reload() {
    void current.refetch();
    if (!links) void groups.refetch();
  }
  const error = current.error || (!links && groups.error);
  usePageError(error, denied);
  if (denied && failure) return <button onClick={() => clearFailure(failure)}>Повторить</button>;
  if (error)
    return (
      <>
        <p role="alert">{error.message}</p>
        <button onClick={reload}>Повторить</button>
      </>
    );
  if (!current.data || (!links && !groups.data)) return <p role="status">Загружаем доступ…</p>;
  const { base, access, title, reason } = current.data;
  const { all, groups: selected } = choice?.access ?? access;
  const names = new Map(groups.data?.map((g) => [g.id, g.name]));
  for (const key of access.groups) if (!names.has(key)) names.set(key, key);
  const ids = selected.filter((key) => names.has(key));
  const added = ids.filter((key) => !access.groups.includes(key));
  const removed = access.groups.filter((key) => !ids.includes(key));
  const changed = all !== access.all || !!added.length || !!removed.length;
  const busy = current.isFetching || groups.isFetching || pending;
  const forbidden = all && !access.all && !allowed;
  const problem = save.error as ReturnType<typeof readError> | null;
  const stale = choice && choice.etag !== base.etag;
  const conflict =
    stale ||
    problem?.status === 409 ||
    problem?.status === 428 ||
    (problem && (!problem.status || problem.status >= 500));
  function submit(body: Audience) {
    if (client.isMutating({ mutationKey })) return;
    save.mutate(body, {
      onError(error) {
        const { status } = error as ReturnType<typeof readError>;
        if (status === 404) {
          choose(undefined);
          onMissing(error as ReturnType<typeof readError>);
        } else if (!status || [409, 428].includes(status) || status >= 500) reload();
      },
    });
  }
  return (
    <section className={styles.page}>
      <header>
        <h2>{title}</h2>
        <Link state={reportState} to={linkTo('/reports/:id', { id })}>
          К отчёту
        </Link>
        <Link state={reportState} to={linkTo('/reports/:id/edit', { id })}>
          В редактор
        </Link>
        <nav aria-label="Управление доступом">
          <Link
            state={reportState}
            aria-current={!links ? 'page' : undefined}
            to={linkTo('/reports/:id/access', { id })}
          >
            Доступ
          </Link>
          <Link
            state={reportState}
            aria-current={links ? 'page' : undefined}
            to={linkTo('/reports/:id/links', { id })}
          >
            Публичные ссылки
          </Link>
        </nav>
      </header>
      {links ? (
        <PublicLinks
          onMissing={onMissing}
          id={id}
          title={title}
          allowed={allowed}
          reason={reason}
        />
      ) : (
        <div className={styles.form}>
          <h3>Доступ в кабинете</h3>
          <p>
            Версия {base.version} · Ревизия {base.revision}. Изменения не влияют на публичные
            ссылки.
          </p>
          {base.archived && <p>Отчёт в архиве. Доступ можно изменить после восстановления.</p>}
          <fieldset disabled={busy || base.archived}>
            <label>
              <input
                type="checkbox"
                checked={all}
                disabled={!allowed && !access.all && !all}
                onChange={() => choose({ all: !all, groups: ids })}
              />
              Для всех пользователей кабинета
            </label>
            {!allowed && (
              <p className={styles.warning}>
                {access.all
                  ? 'После снятия флажка вернуть доступ для всех сможет только пользователь с правом публикации.'
                  : 'Для открытия доступа всем нужно право публикации.'}
              </p>
            )}
            <h3>Группы</h3>
            {!names.size && <p>Групп пока нет.</p>}
            {Array.from(names, ([key, name]) => (
              <label key={key}>
                <input
                  type="checkbox"
                  checked={ids.includes(key)}
                  onChange={(event) =>
                    choose({
                      all,
                      groups: event.target.checked
                        ? [...ids, key]
                        : ids.filter((value) => value !== key),
                    })
                  }
                />
                {name}
              </label>
            ))}
          </fieldset>
          <div aria-live="polite">
            {added.length > 0 && (
              <p>Добавлены группы — {added.map((key) => names.get(key)).join(', ')}.</p>
            )}
            {removed.length > 0 && (
              <p>Сняты группы — {removed.map((key) => names.get(key)).join(', ')}.</p>
            )}
            {all !== access.all && (
              <p>На сервере «Для всех» {access.all ? 'включено' : 'выключено'}.</p>
            )}
            {all && !access.all ? (
              <p className={styles.warning}>Все пользователи кабинета получат доступ.</p>
            ) : !all && added.length > 0 && !access.all ? (
              <p className={styles.warning}>Участники добавленных групп получат доступ.</p>
            ) : null}
            {!all && (
              <p>
                {ids.length
                  ? 'Отчёт увидят только участники выбранных групп и пользователи с правом редактирования.'
                  : 'Доступ останется только у редакторов и администраторов.'}
              </p>
            )}
          </div>
          {(problem || stale) && (
            <>
              <p role="alert">
                {problem?.code === 'report_archived'
                  ? 'Отчёт в архиве.'
                  : stale || problem?.status === 409
                    ? 'Конфликт ревизий. Сравните свой выбор с актуальными данными.'
                    : problem?.message}
              </p>
              {problem?.fields?.map((field, index) => (
                <p key={index}>{fieldSummary(field)}</p>
              ))}
              {conflict && !base.archived && (
                <>
                  <button
                    disabled={busy}
                    onClick={() => {
                      choose(undefined);
                      save.reset();
                    }}
                  >
                    Оставить данные сервера
                  </button>
                  {changed && (
                    <button
                      disabled={busy || forbidden}
                      onClick={() => {
                        choose({ all, groups: ids }, base.etag);
                        save.reset();
                      }}
                    >
                      Перенести изменения
                    </button>
                  )}
                </>
              )}
            </>
          )}
          {busy && <p role="status">{pending ? 'Сохраняем доступ…' : 'Обновляем доступ…'}</p>}
          {save.isSuccess && !choice && <p role="status">Доступ сохранён.</p>}
          {!base.archived && (
            <button
              className={styles.save}
              disabled={busy || !changed || forbidden || !!conflict}
              onClick={() => submit({ all, groups: ids })}
            >
              Сохранить доступ
            </button>
          )}
        </div>
      )}
    </section>
  );
}
