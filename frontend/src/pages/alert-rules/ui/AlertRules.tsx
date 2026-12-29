import { useQuery, useQueryClient } from '@tanstack/react-query';
import { LoaderCircle, Trash2 } from 'lucide-react';
import { useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useNavigationType } from 'react-router';
import { can, useSessionState } from '../../../entities/session';
import { remainingFailure, type AlertRule } from '../../../shared/api';
import { linkTo, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { SourceSettings, useSourceQuery, useDeliveryCard } from '../../../widgets/resource-access';
import styles from '../../../shared/ui/Resource.module.css';
import { ResourceList } from '../../../widgets/resource-list';
import {
  findAlertRule,
  readAlertRule,
  readAlertRules,
  removeAlertRule,
  writeAlertRule,
  type Failure,
  type Target,
} from '../api/alerts';
import { values, issuesFor, toInput, equal, mergeChanges, type Values } from '../model/form';
import { AlertForm, Differences } from './AlertForm';

export function AlertRules({ id }: { id?: string }) {
  const { state } = useSessionState();
  const active = state.status === 'authenticated';
  const writable = active && can(state.me, 'manage_delivery');
  return (
    <section className={styles.page} hidden={!active}>
      {id ? (
        <Card key={id} id={id} writable={writable} />
      ) : (
        <ResourceList section="alert-rules" admin={writable} read={readAlertRules} />
      )}
    </section>
  );
}

function Card({ id, writable: allowed }: { id: string; writable: boolean }) {
  const create = id === 'new';
  const { state: session, version, clearFailure } = useSessionState();
  const active = session.status === 'authenticated';
  const { state, search } = useLocation();
  const navigation = useNavigationType();
  const navigate = useNavigate();
  const client = useQueryClient();
  const mounted = useRef<HTMLElement>(null);
  const [unknown, setUnknown] = useState<string>();
  const [formKey, setFormKey] = useState(0);
  const [busy, setBusy] = useState(false);
  const [validate, setValidate] = useState(false);
  const path = '/api/v1/alert-rules';
  const readPath = create ? path : path + '/' + id;
  const denied = session.failure?.path === readPath;
  const options = { retry: false, gcTime: 0, staleTime: Infinity };
  const detailKey = ['alert-rule', version, id];
  const detail = useSourceQuery(
    detailKey,
    active && !create && !denied,
    (signal) => readAlertRule(id, signal),
    true,
  );
  const lookup = useQuery({
    ...options,
    queryKey: ['rule-lookup', version, unknown],
    queryFn: ({ signal }) => findAlertRule(unknown!, signal),
    enabled: active && !!unknown && !denied,
  });
  const error = detail.error ?? lookup.error;
  const pending = busy || detail.isFetching || lookup.isFetching;
  const {
    item: rule,
    writable,
    readOnlyReason,
    manage,
    resetDetail,
    deniedWrite,
    draft,
    setDraft,
    failure,
    setFailure,
    saved,
    setSaved,
    checking,
    setChecking,
    confirm,
    setConfirm,
  } = useDeliveryCard<AlertRule, { base?: Target; input: Values }>(
    'правила',
    detailKey,
    detail,
    detail.data?.rule,
    allowed,
    create,
  );
  const created = navigation === 'REPLACE' && state?.created && !saved;
  const savedCurrent = saved && saved.revision === rule?.revision;
  const base = rule && (draft?.base?.rule ?? rule);
  usePageError(!base && detail.error, !create && !base && denied);
  const admin = active && session.me.role === 'admin';
  const conflict = checking || !!(draft?.base && draft.base.etag !== detail.data?.etag);
  const input =
    draft && !conflict && draft.input.recipient === (base?.recipient ?? '')
      ? { ...draft.input, recipient: rule?.recipient ?? '' }
      : (draft?.input ?? values(rule, admin, search));
  const blocked = pending || !!error || conflict || !!lookup.data || (!create && !rule);
  const canDelete = manage && !create && !draft && !blocked;

  const back = () =>
    state?.fromAlerts ? navigate(-1) : navigate('/alert-rules', { replace: true });
  const issues = issuesFor(input, validate, failure);
  function change(next: Values, target = conflict ? draft?.base : detail.data) {
    setDraft(
      equal(next, values(target?.rule, admin, search)) ? undefined : { base: target, input: next },
    );
    setSaved(undefined);
    if (next.name !== unknown) setUnknown(undefined);
    setFailure(remainingFailure(failure, input, next));
  }
  function refresh() {
    void client.invalidateQueries({ queryKey: ['alert-rules', version] });
  }
  async function submit(deleting = false) {
    if (!writable || blocked || (deleting ? !canDelete : !create && !draft)) return;
    if (!deleting) {
      setValidate(true);
      if (issuesFor(input, true).length) return;
    }
    clearFailure(detail.data ? path + '/' + detail.data.rule.id : path);
    setBusy(true);
    setSaved(undefined);
    setFailure(undefined);
    setUnknown(undefined);
    try {
      if (deleting && detail.data) {
        await removeAlertRule(detail.data);
        refresh();
        if (mounted.current) {
          client.setQueryData(
            ['removed', version, 'alert-rules'],
            `Правило «${detail.data.rule.name}» удалено.`,
          );
          void back();
        }
        return;
      }
      const result = await writeAlertRule(toInput(input), detail.data);
      void client.invalidateQueries({ queryKey: ['recipients', version, 'alerts'] });
      refresh();
      if (!mounted.current) return;
      if (create) {
        void navigate(linkTo('/alert-rules/:id', { id: result.id }), {
          replace: true,
          state: { created: true, fromAlerts: state?.fromAlerts },
        });
      } else {
        setDraft(undefined);
        setFormKey((key) => key + 1);
        setSaved(result);
        await client.invalidateQueries({ queryKey: detailKey });
      }
    } catch (reason) {
      const problem = reason as Failure;
      const uncertain = !problem.status || problem.status >= 500;
      if (uncertain) refresh();
      if (!mounted.current) return;
      if (deniedWrite(problem)) return;
      setFailure(problem);
      if (uncertain && create) setUnknown(input.name);
      if (
        !create &&
        (uncertain || problem.error === 'version_conflict' || problem.status === 428)
      ) {
        setChecking(true);
        await client.invalidateQueries({ queryKey: detailKey });
      }
    } finally {
      setBusy(false);
    }
  }
  return (
    <SourceSettings
      resource="alert-rule"
      onReset={resetDetail}
      item={rule}
      allowManage={allowed}
      busy={pending || !!error}
      backDisabled={busy}
      back={() => void back()}
      heading={
        <header ref={mounted} className={styles.row}>
          <h2>{create ? 'Новое правило' : rule?.name || 'Правило'}</h2>
          {rule && <span>Ревизия {rule.revision}</span>}
        </header>
      }
    >
      {pending && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> {busy ? 'Выполняем запрос…' : 'Загружаем данные…'}
        </p>
      )}
      {denied && (unknown || (!create && (!detail.data || detail.error))) ? (
        <button
          onClick={() => {
            clearFailure(readPath);
            if (!create) void detail.refetch();
          }}
        >
          Повторить загрузку
        </button>
      ) : (
        error && (
          <div role="alert">
            {error.message}
            <button
              disabled={pending}
              onClick={() => void (lookup.error ? lookup : detail).refetch()}
            >
              Повторить загрузку
            </button>
          </div>
        )
      )}
      {(created || savedCurrent) && !draft && !failure && (
        <p role="status" className={styles.success}>
          {created ? 'Правило создано.' : 'Правило сохранено.'}
        </p>
      )}
      {(create || base) && (
        <div className={styles.columns}>
          <section>
            {!writable && <p>{readOnlyReason}</p>}
            {failure && <CommandError failure={failure} />}
            {unknown && lookup.data && (
              <p>
                Правило с таким именем уже существует.{' '}
                <Link to={linkTo('/alert-rules/:id', { id: lookup.data })}>Открыть правило</Link>
              </p>
            )}
            {unknown && lookup.data === null && (
              <p>Правило не найдено. Можно повторить создание.</p>
            )}
            {conflict && rule && !pending && !error && (
              <div className={styles.conflict}>
                <Differences input={input} current={values(rule)} />
                <button
                  onClick={() => {
                    setChecking(false);
                    setFailure(undefined);
                    setDraft(undefined);
                    setFormKey((key) => key + 1);
                  }}
                >
                  Принять версию сервера
                </button>
                {draft && (
                  <button
                    onClick={() => {
                      const next = mergeChanges(values(base), input, values(rule));
                      setChecking(false);
                      change(next, detail.data);
                    }}
                  >
                    Перенести изменения
                  </button>
                )}
              </div>
            )}
            <AlertForm
              key={rule?.actions.edit === false ? 'readonly' : formKey}
              savedIssue={
                (rule?.recipient ?? '') === input.recipient ? rule?.delivery_issue : undefined
              }
              input={input}
              create={create}
              issues={issues}
              writable={writable}
              pending={pending || !!detail.error}
              blocked={blocked || (!create && !draft)}
              onChange={change}
              onSave={() => void submit()}
            />
          </section>
          <aside>
            {rule?.owner_missing && (
              <p role="status">
                Оповещения приостановлены. Администратору нужно назначить владельца.
              </p>
            )}
            <h3>Когда придёт оповещение</h3>
            {input.scope.kind === 'panel' ? (
              <>
                <p>
                  Prism проверяет опубликованную панель по расписанию с фильтрами по умолчанию.
                  Достаточно одного значения за порогом на каждой проверке в течение заданного
                  времени.
                </p>
                <p>
                  Укажите 0 минут для срабатывания сразу. Если чисел нет, отсчёт прервётся. При
                  возврате значений в норму оповещение о восстановлении придёт без паузы.
                </p>
              </>
            ) : input.scope.kind === 'datasets' ? (
              <p>
                Правило действует для выбранных наборов. После сбоя обновления Prism проверяет
                возраст данных даже без запросов к набору.
              </p>
            ) : (
              <>
                <p>
                  Правило действует для боевых запусков вручную и по расписанию. Тест отчёта
                  оповещений не отправляет.
                </p>
                <p>Изменения повлияют на следующие запуски отчётов в выбранном охвате.</p>
              </>
            )}
            {manage && draft && <p>Перед удалением сохраните или отмените правки.</p>}
            {manage && (
              <button
                className={styles.delete}
                disabled={!canDelete}
                onClick={() => setConfirm(true)}
              >
                <Trash2 size={15} aria-hidden />
                Удалить правило
              </button>
            )}
          </aside>
        </div>
      )}
      {confirm && manage && rule && (
        <Confirm
          title="Удалить правило?"
          action="Удалить правило"
          onCancel={() => setConfirm(false)}
          onConfirm={() => {
            setConfirm(false);
            void submit(true);
          }}
        >
          Правило «{rule.name}» будет удалено. Оповещения по нему прекратятся.
        </Confirm>
      )}
    </SourceSettings>
  );
}
