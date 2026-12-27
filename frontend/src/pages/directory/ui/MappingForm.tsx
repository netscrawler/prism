import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, LoaderCircle, Trash2 } from 'lucide-react';
import { useContext, useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useNavigationType } from 'react-router';
import { useSessionState } from '../../../entities/session';
import { remainingFailure, type apiError, type LdapMappingInput } from '../../../shared/api';
import { linkTo, routePattern, UnsavedResourceContext, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { ActionBar } from '../../../shared/ui/ActionBar';
import styles from '../../../shared/ui/Resource.module.css';
import form from '../../../shared/ui/ResourceForm.module.css';
import {
  findMappings,
  mappingInput,
  readMapping,
  removeMapping,
  targetValue,
  writeMapping,
  type Target,
} from '../api/card';
import { permissions, roles, targetName, useDirectoryStatus, useGroups } from '../model';
import { DirectoryPreview } from './DirectoryPreview';

type Failure = ReturnType<typeof apiError>;
type Draft = { base?: Target; guid: string; target: string };
const impact = 'Prism сразу пересчитает права учётных записей по последним известным группам AD.';

function uncertain(problem: Failure) {
  return (!problem.status || problem.status >= 500) && problem.error !== 'ldap_unavailable';
}

export function MappingForm({ id }: { id: string }) {
  const create = id === 'new';
  const { state: session, version, getVersion, clearFailure, check } = useSessionState();
  const active = session.status === 'authenticated' && session.me.role === 'admin';
  const { state } = useLocation();
  const navigation = useNavigationType();
  const navigate = useNavigate();
  const client = useQueryClient();
  const mounted = useRef<HTMLDivElement>(null);
  const [draft, setDraft] = useState<Draft>();
  const [deleteBase, setDeleteBase] = useState<Target>();
  const [failure, setFailure] = useState<Failure>();
  const [saved, setSaved] = useState(
    navigation === 'REPLACE' && state?.created ? 'Сопоставление создано.' : '',
  );
  const [unknown, setUnknown] = useState<LdapMappingInput>();
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [validate, setValidate] = useState(false);
  const path = '/api/v1/ldap-mappings' + (create ? '' : '/' + id);
  const denied = session.failure?.path === path && session.failure.code !== 'csrf_failed';
  const groups = useGroups(active && !denied);
  const directory = useDirectoryStatus(active && !denied);
  const choices = groups.error ? [] : (groups.data ?? []);
  const options = { retry: false, gcTime: 0 };
  const detailKey = ['ldap-mapping', version, id];
  const detail = useQuery({
    ...options,
    staleTime: Infinity,
    queryKey: detailKey,
    queryFn: ({ signal }) => readMapping(id, signal),
    enabled: active && !create && !denied,
  });
  const lookup = useQuery({
    ...options,
    queryKey: ['mapping-lookup', version, unknown],
    queryFn: ({ signal }) => findMappings(unknown!, signal),
    enabled: active && !!unknown && !denied,
  });
  const error = detail.error ?? lookup.error ?? groups.error;
  const pending = busy || detail.isFetching || lookup.isFetching;
  const missing = detail.error && 'status' in detail.error && detail.error.status === 404;
  const rule = missing ? undefined : detail.data?.rule;
  usePageError(!rule && !draft && detail.error, denied);
  const matches = !!lookup.data?.length;
  const guid = draft?.guid ?? rule?.ad_group_guid ?? '';
  const target = draft?.target ?? (rule ? targetValue(rule) : '');
  const body = mappingInput(guid, target);
  const original = draft?.base ?? deleteBase;
  const conflict =
    original &&
    (original.etag !== detail.data?.etag ||
      failure?.status === 428 ||
      failure?.error === 'version_conflict' ||
      (failure && uncertain(failure)));
  const blocked = !active || pending || denied || !!detail.error || !!lookup.error || !!conflict;
  const guidInvalid =
    routePattern('/ldap-mappings/' + body.ad_group_guid) !== '/ldap-mappings/:id' ||
    body.ad_group_guid === '00000000-0000-0000-0000-000000000000';
  const targetInvalid =
    !target || (body.kind === 'access_group' && !choices.some((item) => item.id === target));
  function messages(forGuid: boolean) {
    return failure?.fields
      .filter(
        (field) =>
          ((field.field ?? field.path)?.replace(/^\//, '') === 'ad_group_guid') === forGuid,
      )
      .map(({ field, path, code, message }) => {
        const name = (field ?? path)?.replace(/^\//, '');
        if (code === 'unknown' && name === 'ad_group_guid') return 'Группа AD не найдена.';
        if (code === 'unknown' && name === 'access_group_id') return 'Группа доступа не найдена.';
        return message || 'Проверьте значение.';
      })
      .join(' ');
  }
  const guidIssue =
    validate && guidInvalid ? 'Введите GUID группы в формате 8-4-4-4-12.' : messages(true);
  const targetIssue =
    validate && targetInvalid ? 'Выберите доступное назначение.' : messages(false);
  const [, setResource] = useContext(UnsavedResourceContext);
  useLayoutEffect(() => {
    setResource(draft ? 'сопоставления AD' : '');
    return () => setResource('');
  }, [draft, setResource]);

  function back() {
    if (state?.fromMappings) void navigate(-1);
    else void navigate('/ldap-mappings', { replace: true });
  }
  function change(nextGuid: string, nextTarget: string, base = draft?.base ?? detail.data) {
    const clean =
      nextGuid === (base?.rule.ad_group_guid ?? '') &&
      nextTarget === (base ? targetValue(base.rule) : '');
    setDeleteBase(undefined);
    setDraft(clean ? undefined : { base, guid: nextGuid, target: nextTarget });
    setSaved('');
    setFailure(
      remainingFailure(
        failure,
        { ad_group_guid: guid, access_group_id: target },
        { ad_group_guid: nextGuid, access_group_id: nextTarget },
      ),
    );
    setUnknown(undefined);
  }
  function invalidate() {
    for (const key of [
      'ldap-mappings',
      'mapping-lookup',
      'users',
      'user',
      'groups',
      'access-groups',
    ])
      void client.invalidateQueries({ queryKey: [key, version] });
  }
  async function submit(remove: boolean) {
    setConfirm(false);
    if (blocked || matches || (!create && !detail.data) || (remove && (!detail.data || draft)))
      return;
    if (!remove) {
      if (guidInvalid || targetInvalid) {
        setValidate(true);
        document.getElementById(guidInvalid ? 'mapping-guid' : 'mapping-target')?.focus();
        return;
      }
      if (!draft || (!create && !draft.base)) return;
    }
    clearFailure(path);
    setBusy(true);
    setSaved('');
    setFailure(undefined);
    setUnknown(undefined);
    let recheck = false;
    try {
      const result = remove
        ? await removeMapping(detail.data!)
        : await writeMapping(body, draft?.base);
      if (version !== getVersion()) return;
      recheck = true;
      invalidate();
      if (!mounted.current) {
        if (!create) void client.invalidateQueries({ queryKey: detailKey, exact: true });
        return;
      }
      setDraft(undefined);
      setValidate(false);
      if (remove) back();
      else if (create && result) {
        void navigate(linkTo('/ldap-mappings/:id', { id: result }), {
          replace: true,
          state: { created: true, fromMappings: state?.fromMappings },
        });
      } else {
        setSaved('Изменения сохранены.');
        await client.invalidateQueries({ queryKey: detailKey, exact: true });
      }
    } catch (reason) {
      if (version !== getVersion()) return;
      const problem = reason as Failure;
      recheck = uncertain(problem);
      if (recheck || problem.status === 404) invalidate();
      if (
        !create &&
        (recheck ||
          problem.status === 404 ||
          problem.status === 428 ||
          problem.error === 'version_conflict')
      ) {
        if (remove && mounted.current) setDeleteBase(detail.data);
        await client.invalidateQueries({ queryKey: detailKey, exact: true });
      }
      if (!mounted.current || version !== getVersion()) return;
      if (problem.error === 'ldap_unavailable') {
        const configured = await directory.refresh();
        if (!mounted.current || version !== getVersion()) return;
        const message = configured
          ? 'Каталог AD временно недоступен. Повторите запись позже.'
          : 'Не удалось сохранить сопоставление. Проверьте настройку AD.';
        setFailure({ ...problem, message });
      } else setFailure(problem);
      if (create && recheck) setUnknown(body);
      if (problem.fields.some((field) => field.field === 'access_group_id')) await groups.refetch();
    } finally {
      if (recheck && version === getVersion())
        await check({ notifyIfChanged: true, restart: true });
      if (mounted.current && version === getVersion()) setBusy(false);
    }
  }
  function describe(input: LdapMappingInput) {
    return (
      <>
        <code>{input.ad_group_guid}</code> · {targetName(input, choices)}
        {input.access_group_id && <div>{input.access_group_id}</div>}
      </>
    );
  }
  return (
    <div ref={mounted}>
      <ActionBar>
        <button onClick={back} disabled={busy}>
          <ArrowLeft size={15} aria-hidden />
          Сопоставления AD
        </button>
      </ActionBar>
      <header className={styles.row}>
        <h2>{create ? 'Новое сопоставление' : 'Сопоставление AD'}</h2>
        {!denied && rule && <span>Ревизия {rule.revision}</span>}
      </header>
      {pending && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden />
          {busy ? 'Применяем изменения…' : 'Загружаем данные…'}
        </p>
      )}
      {denied && <button onClick={() => clearFailure(path)}>Повторить загрузку</button>}
      {!denied && error && (
        <div role="alert">
          {error.message}
          <button
            disabled={pending}
            onClick={() => void (detail.error ? detail : lookup.error ? lookup : groups).refetch()}
          >
            Повторить чтение
          </button>
        </div>
      )}
      {(create || rule || draft) && !denied && (
        <div className={styles.columns}>
          <section>
            {saved && (
              <p className={styles.success} role="status">
                {saved}
              </p>
            )}
            {rule && (
              <dl className={styles.values}>
                <dt>ID</dt>
                <dd>
                  <code>{rule.id}</code>
                </dd>
                <dt>Группа AD (DN)</dt>
                <dd>{rule.ad_group_dn}</dd>
                {rule.access_group_id && (
                  <>
                    <dt>ID группы доступа</dt>
                    <dd>
                      <code>{rule.access_group_id}</code>
                    </dd>
                  </>
                )}
              </dl>
            )}
            {failure && <CommandError failure={failure} />}
            {unknown && lookup.data && (
              <div className={styles.conflict}>
                {matches ? (
                  <>
                    <p>Найдены совпадения. Проверьте их перед повторным созданием.</p>
                    {lookup.data.map((item) => (
                      <div key={item}>
                        <Link to={linkTo('/ldap-mappings/:id', { id: item })}>{item}</Link>
                      </div>
                    ))}
                    <button onClick={() => setUnknown(undefined)}>
                      Разрешить повторное создание
                    </button>
                  </>
                ) : (
                  <p>Совпадений нет. Можно повторить создание.</p>
                )}
              </div>
            )}
            {conflict && rule && !pending && !detail.error && (
              <div className={styles.conflict}>
                <h3>
                  {deleteBase
                    ? 'Сверьте назначение перед повторным удалением'
                    : 'Сверьте изменения перед повторной записью'}
                </h3>
                <dl className={styles.values}>
                  <dt>Было</dt>
                  <dd>{describe(original.rule)}</dd>
                  {draft && (
                    <>
                      <dt>В форме</dt>
                      <dd>{describe(body)}</dd>
                    </>
                  )}
                  <dt>На сервере</dt>
                  <dd>{describe(rule)}</dd>
                </dl>
                <div className={form.actions}>
                  <button
                    onClick={() => change(rule.ad_group_guid, targetValue(rule), detail.data)}
                  >
                    Принять версию сервера
                  </button>
                  {draft &&
                    (body.ad_group_guid !== rule.ad_group_guid || target !== targetValue(rule)) && (
                      <button onClick={() => change(guid, target, detail.data)}>
                        Перенести изменения
                      </button>
                    )}
                </div>
              </div>
            )}
            <form
              className={form.form}
              noValidate
              onSubmit={(event) => {
                event.preventDefault();
                void submit(false);
              }}
            >
              {(guidIssue || targetIssue) && (
                <button
                  type="button"
                  onClick={() =>
                    document.getElementById(guidIssue ? 'mapping-guid' : 'mapping-target')?.focus()
                  }
                >
                  Перейти к ошибке
                </button>
              )}
              <fieldset disabled={blocked}>
                <label>
                  GUID группы AD *
                  <input
                    id="mapping-guid"
                    required
                    value={guid}
                    spellCheck={false}
                    autoComplete="off"
                    aria-invalid={!!guidIssue}
                    aria-describedby={guidIssue ? 'guid-error' : undefined}
                    onChange={(event) => change(event.target.value, target)}
                  />
                </label>
                {guidIssue && (
                  <p id="guid-error" role="alert">
                    {guidIssue}
                  </p>
                )}
                <label>
                  Назначение *
                  <select
                    id="mapping-target"
                    required
                    value={target}
                    aria-invalid={!!targetIssue}
                    aria-describedby={targetIssue ? 'target-error' : undefined}
                    onChange={(event) => change(guid, event.target.value)}
                  >
                    <option value="">Выберите назначение</option>
                    {target && targetInvalid && (
                      <option value={target} disabled>
                        {target}
                      </option>
                    )}
                    <optgroup label="Роль">
                      {Object.entries(roles).map(([key, title]) => (
                        <option key={key} value={key}>
                          {title}
                        </option>
                      ))}
                    </optgroup>
                    <optgroup label="Группа доступа">
                      {choices.map((item) => (
                        <option key={item.id} value={item.id}>
                          {item.name}
                        </option>
                      ))}
                    </optgroup>
                    <optgroup label="Полномочие">
                      {Object.entries(permissions).map(([key, title]) => (
                        <option key={key} value={key}>
                          {title}
                        </option>
                      ))}
                    </optgroup>
                  </select>
                </label>
                {targetIssue && (
                  <p id="target-error" role="alert">
                    {targetIssue}
                  </p>
                )}
                <p>{impact}</p>
                <div className={form.actions}>
                  <button className={form.save} disabled={matches || (!create && !draft)}>
                    {create ? 'Создать сопоставление' : 'Сохранить'}
                  </button>
                  {draft && (
                    <button
                      type="button"
                      onClick={() => {
                        setValidate(false);
                        change(
                          rule?.ad_group_guid ?? '',
                          rule ? targetValue(rule) : '',
                          detail.data,
                        );
                      }}
                    >
                      Отменить правки
                    </button>
                  )}
                  {rule && !draft && (
                    <button
                      className={styles.delete}
                      type="button"
                      onClick={() => setConfirm(true)}
                    >
                      <Trash2 size={15} aria-hidden />
                      Удалить сопоставление
                    </button>
                  )}
                </div>
              </fieldset>
            </form>
          </section>
          <aside>
            {active && !busy && (
              <DirectoryPreview directory={directory} groups={choices} key={rule?.revision} />
            )}
          </aside>
        </div>
      )}
      {confirm && rule && active && (
        <Confirm
          title="Удалить сопоставление?"
          action="Удалить сопоставление"
          onCancel={() => setConfirm(false)}
          onConfirm={() => void submit(true)}
        >
          <p>{rule.ad_group_dn}</p>
          <p>{describe(rule)}</p>
          <p>{impact} Пользователи могут потерять доступ.</p>
        </Confirm>
      )}
    </div>
  );
}
