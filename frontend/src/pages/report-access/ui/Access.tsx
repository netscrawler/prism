import { useIsMutating, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useContext, useLayoutEffect, useState } from 'react';
import { Link, useLocation } from 'react-router';
import { permissions, ReportActions } from '../../../entities/report';
import { readBase, useDraft } from '../../../entities/report-draft';
import { can, useSession, useSessionState } from '../../../entities/session';
import {
  fieldSummary,
  getReport,
  getReportAccess,
  readError,
  saveReportAccess,
  type ObjectAccessWrite,
  type ObjectRights,
} from '../../../shared/api';
import {
  UnsavedResourceContext,
  linkTo,
  reportReturnPath,
  usePageError,
} from '../../../shared/routes';
import { ObjectPermissions } from '../../../shared/ui/ObjectPermissions';
import { PermissionConflict, normalized, describe } from '../../../shared/ui/PermissionConflict';
import { Confirm } from '../../../shared/ui/Confirm';
import form from '../../../shared/ui/ResourceForm.module.css';
import { PublicLinks } from './PublicLinks';
import styles from './Access.module.css';

async function snapshot(id: string, links: boolean, signal?: AbortSignal) {
  const result = await getReport({ path: { id }, signal, parseAs: 'stream' });
  if (!result.response?.ok) throw readError(result);
  const base = await readBase(result.response, id);
  if (!base.actions?.manage || (!links && base.archived))
    throw Object.assign(new Error('Объект недоступен.'), { status: 404 });
  const dsl = JSON.parse(base.text);
  const title = String(dsl.title || dsl.name);
  let reason;
  if (base.archived) reason = 'Отчёт в архиве.';
  else if (!base.active) reason = 'Отчёт выключен.';
  else if (
    Array.isArray(dsl.parameters) &&
    dsl.parameters.some(
      (p: { required: boolean; default?: unknown }) => p.required && p.default == null,
    )
  )
    reason = 'Укажите значения по умолчанию для обязательных параметров.';
  if (links) return { base, title, reason };
  const access = await getReportAccess({ path: { id }, signal });
  if (!access.data) throw readError(access);
  const etag = access.response?.headers.get('ETag');
  if (!etag || etag !== base.etag) throw new Error('Отчёт изменился. Обновите права доступа.');
  const { owner_id, owner, groups, everyone, group_ids, available_groups, available_owners } =
    access.data;
  return {
    base,
    title,
    reason,
    access: {
      etag,
      values: { owner_id, owner, groups, everyone, group_ids },
      available_groups,
      available_owners,
    },
  };
}

type AccessData = NonNullable<Awaited<ReturnType<typeof snapshot>>['access']>;
type Choice = { base: AccessData; values: ObjectAccessWrite };

function combine(a: ObjectRights, b: ObjectRights) {
  return { view: a.view || b.view, use: a.use || b.use, edit: a.edit || b.edit };
}

function AudiencePreview({ values, access }: { values: ObjectAccessWrite; access: AccessData }) {
  const { owner, groups, everyone, group_ids } = values;
  const me = useSession();
  const ownerMember =
    values.owner_id === me.id && me.group_details?.some((g) => group_ids.includes(g.id));
  const ownerRights = combine(owner, everyone);
  const selected = access.available_groups.filter((g) => group_ids.includes(g.id));
  const added = selected.filter((g) => !access.values.group_ids.includes(g.id));
  const removed = access.available_groups.filter(
    (g) => access.values.group_ids.includes(g.id) && !group_ids.includes(g.id),
  );
  return (
    <section className={styles.preview} aria-live="polite">
      <h3>Итоговые права</h3>
      <dl>
        <dt>Владелец</dt>
        <dd>
          {permissions(ownerMember ? combine(ownerRights, groups) : ownerRights)}
          {values.owner_id !== me.id &&
            selected.length > 0 &&
            ' и права групп, в которые входит владелец'}
        </dd>
        <dt>{selected.length ? selected.map((g) => g.name).join(', ') : 'Группы'}</dt>
        <dd>{selected.length ? permissions(combine(groups, everyone)) : 'Не выбраны'}</dd>
        <dt>Остальные</dt>
        <dd>{permissions(everyone)}</dd>
      </dl>
      {added.length > 0 && <p>Добавлены группы — {added.map((g) => g.name).join(', ')}.</p>}
      {removed.length > 0 && <p>Сняты группы — {removed.map((g) => g.name).join(', ')}.</p>}
      {everyone.view && !!selected.length && (
        <p>Просмотр остаётся у всех. Выбор групп его не ограничивает.</p>
      )}
      <p>
        Для работы с описанием редактору нужны просмотр и изменение. Зритель может только
        просматривать результаты и запускать отчёт в пределах своих прав. Администратору доступны
        все действия.
      </p>
      <p>
        По публичной ссылке отчёт можно открыть без входа. Изменения доступа в кабинете не отзывают
        выданные ссылки и не меняют охват оповещений.
      </p>
    </section>
  );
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
  const queryKey = ['report-access', version, id, links];
  const path = '/api/v1/reports/' + id;
  const failure = state.failure?.path;
  const denied =
    state.failure?.code !== 'csrf_failed' &&
    (failure === path ||
      failure === path + '/access' ||
      (links && (failure === path + '/links' || failure?.startsWith('/api/v1/links/'))));
  const current = useQuery({
    queryKey,
    queryFn: ({ signal }) => snapshot(id, links, signal),
    gcTime: 0,
    retry: false,
    enabled: !denied,
  });
  // Проверка сессии при возврате фокуса временно размонтирует страницу.
  const { key, state: location } = useLocation();
  const reportPath = reportReturnPath(id, location?.reportPath);
  const reportState = { fromCatalog: location?.fromCatalog, reportPath };
  const choiceKey = ['access-choice', version, id, key];
  const [storedChoice, setChoice] = useState(() => client.getQueryData<Choice | null>(choiceKey));
  const choice = client.getQueryData(choiceKey) === null ? undefined : storedChoice;
  function choose(next: Choice | null) {
    setChoice(next);
    client.setQueryData(choiceKey, next);
  }
  const [confirm, setConfirm] = useState(false);
  const [, setResource] = useContext(UnsavedResourceContext);
  const mutationKey = ['save-access', version, id];
  const pending = useIsMutating({ mutationKey }) > 0;
  const save = useMutation({
    mutationKey,
    networkMode: 'always',
    mutationFn: async ({ values: body, base }: Choice) => {
      const before = current.data?.base;
      if (!before?.etag || before.etag !== base.etag)
        throw new Error('Не удалось определить ревизию.');
      const result = await saveReportAccess({
        path: { id },
        headers: { 'If-Match': base.etag },
        body,
      });
      if (result.response?.status !== 204) throw readError(result);
      return before;
    },
    async onSuccess(before) {
      if (!client.isMutating({ mutationKey })) return;
      choose(null);
      void client.invalidateQueries({ queryKey: ['report-catalog'] });
      const { data: updated, error } = await current.refetch();
      if (!error && updated && client.isMutating({ mutationKey }))
        dispatch({ type: 'access', before, after: updated.base, owner: me.id });
      void client.resetQueries({ queryKey: ['draft-base', version, id], type: 'active' });
    },
    onError(error) {
      if (!client.isMutating({ mutationKey })) return;
      const failure = error as ReturnType<typeof readError>;
      if (failure.status === 404) {
        choose(null);
        onMissing(failure);
      } else if (failure.code !== 'csrf_failed') void current.refetch();
    },
    gcTime: 0,
  });
  const error = current.error;
  const lost =
    denied || (error && 'status' in error && (error.status === 404 || error.status === 403));
  useLayoutEffect(() => {
    if (lost && choice) choose(null);
    setResource(!lost && choice ? 'доступа к отчёту' : '');
    return () => setResource('');
  }, [lost, choice, setResource]);
  usePageError(error, denied);
  if (denied && failure) return <button onClick={() => clearFailure(failure)}>Повторить</button>;
  if (error)
    return (
      <>
        <p role="alert">{error.message}</p>
        <button onClick={() => void current.refetch()}>Повторить</button>
      </>
    );
  if (!current.data) return <p role="status">Загружаем доступ…</p>;
  const { base, access, title, reason } = current.data;
  const values = choice?.values ?? access?.values;
  const busy = current.isFetching || pending;
  const problem = save.error as ReturnType<typeof readError> | null;
  const conflict = choice && choice.base.etag !== base.etag;
  function change(next: ObjectAccessWrite) {
    if (!access) return;
    save.reset();
    choose(
      JSON.stringify(normalized(next)) === JSON.stringify(normalized(access.values))
        ? null
        : { values: next, base: access },
    );
  }
  const transfer = access && values && values.owner_id !== access.values.owner_id;
  const valid =
    access &&
    values &&
    access.available_owners.some((o) => o.id === values.owner_id) &&
    values.group_ids.every((id) => access.available_groups.some((g) => g.id === id)) &&
    (allowed ||
      (['view', 'use', 'edit'] as const).every(
        (k) => !values.everyone[k] || access.values.everyone[k],
      ));
  const disabled = busy || !choice || !valid || !!conflict;
  function submit() {
    setConfirm(false);
    if (!disabled && choice && !client.isMutating({ mutationKey })) save.mutate(choice);
  }
  return (
    <section className={styles.page}>
      <header>
        <h2>{title}</h2>
        <Link state={reportState} to={reportPath}>
          К отчёту
        </Link>
        <Link state={reportState} to={linkTo('/reports/:id/edit', { id })}>
          В редактор
        </Link>
        <nav aria-label="Управление доступом">
          {!base.archived && (
            <Link
              state={reportState}
              aria-current={!links ? 'page' : undefined}
              to={linkTo('/reports/:id/access', { id })}
            >
              Доступ
            </Link>
          )}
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
        access &&
        values && (
          <div className={styles.form}>
            <h3>Доступ в кабинете</h3>
            <p>
              Версия {base.version} · Ревизия {base.revision}
            </p>
            {choice && (
              <p role="status" className={styles.warning}>
                Изменения доступа ещё не действуют.
              </p>
            )}
            {conflict ? (
              <>
                <p role="alert">Конфликт ревизий. Сравните свой выбор с актуальными данными.</p>
                <PermissionConflict data={access} draft={choice} disabled={busy} change={change} />
              </>
            ) : (
              <form
                className={form.form}
                id="report-access"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (disabled) return;
                  if (transfer) setConfirm(true);
                  else submit();
                }}
              >
                <fieldset disabled={busy}>
                  <ObjectPermissions
                    value={values}
                    owners={access.available_owners}
                    groups={access.available_groups}
                    everyoneLimit={allowed ? undefined : access.values.everyone}
                    onChange={change}
                  />
                  {!allowed && (
                    <p className={styles.warning}>
                      Чтобы добавить или вернуть общее право после снятия, нужно полномочие
                      публикации.
                    </p>
                  )}
                </fieldset>
                <AudiencePreview values={values} access={access} />
                {problem && (
                  <>
                    <p role="alert">{problem.message}</p>
                    {problem.fields?.map((field, index) => (
                      <p key={index}>{fieldSummary(field)}</p>
                    ))}
                  </>
                )}
                {busy && <p role="status">{pending ? 'Сохраняем доступ…' : 'Обновляем доступ…'}</p>}
                {save.isSuccess && !choice && <p role="status">Доступ сохранён.</p>}
                <button className={form.save} disabled={disabled}>
                  Сохранить доступ
                </button>
                {confirm && transfer && !disabled && (
                  <Confirm
                    title={
                      'Передать отчёт «' +
                      title +
                      '» пользователю «' +
                      describe(values, access).owner_id +
                      '»?'
                    }
                    action="Передать отчёт"
                    onCancel={() => setConfirm(false)}
                    onConfirm={submit}
                  >
                    Прежнему владельцу останутся общие права и права его групп. Администраторы
                    сохранят полный доступ.
                  </Confirm>
                )}
              </form>
            )}
          </div>
        )
      )}
    </section>
  );
}
