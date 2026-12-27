import { useQuery, useQueryClient } from '@tanstack/react-query';
import { LoaderCircle, Trash2 } from 'lucide-react';
import { useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useNavigationType } from 'react-router';
import { can, useSessionState } from '../../../entities/session';
import { remainingFailure, type Recipient } from '../../../shared/api';
import { linkTo, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { SharedEntityReports } from '../../../shared/ui/Reports';
import { SourceSettings, useSourceQuery, useDeliveryCard } from '../../../widgets/resource-access';
import styles from '../../../shared/ui/Resource.module.css';
import { ResourceList } from '../../../widgets/resource-list';
import {
  findRecipient,
  readRecipient,
  readRecipients,
  removeRecipient,
  writeRecipient,
  type Failure,
  type Target,
} from '../api/recipients';
import { values, issuesFor, toInput, type Values } from '../model/form';
import { RecipientForm, Differences } from './RecipientForm';

export function Recipients({ id }: { id?: string }) {
  const { state } = useSessionState();
  const active = state.status === 'authenticated';
  const writable = active && can(state.me, 'manage_delivery');
  return (
    <section className={styles.page} hidden={!active}>
      {id ? (
        <Card key={id} id={id} writable={writable} />
      ) : (
        <ResourceList section="recipients" admin={writable} read={readRecipients} />
      )}
    </section>
  );
}

function Card({ id, writable: allowed }: { id: string; writable: boolean }) {
  const create = id === 'new';
  const { state: session, version, clearFailure } = useSessionState();
  const active = session.status === 'authenticated';
  const { state } = useLocation();
  const navigation = useNavigationType();
  const navigate = useNavigate();
  const client = useQueryClient();
  const mounted = useRef<HTMLElement>(null);
  const [unknown, setUnknown] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [validate, setValidate] = useState(false);
  const path = '/api/v1/recipients';
  const readPath = create ? path : path + '/' + id;
  const denied = session.failure?.path === readPath;
  const options = { retry: false, gcTime: 0, staleTime: Infinity };
  const detailKey = ['recipient', version, id];
  const detail = useSourceQuery(
    detailKey,
    active && !create && !denied,
    (signal) => readRecipient(id, signal),
    true,
  );
  const lookup = useQuery({
    ...options,
    queryKey: ['recipient-lookup', version, unknown],
    queryFn: ({ signal }) => findRecipient(unknown!, signal),
    enabled: active && !!unknown && !denied,
  });
  const error = detail.error ?? lookup.error;
  const pending = busy || detail.isFetching || lookup.isFetching;
  const {
    item: recipient,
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
  } = useDeliveryCard<Recipient, { base?: Target; input: Values }>(
    'получателя',
    detailKey,
    detail,
    detail.data?.recipient,
    allowed,
    create,
  );
  const base = recipient && (draft?.base?.recipient ?? recipient);
  usePageError(!base && detail.error, !create && !base && denied);
  const conflict = checking || !!(draft?.base && draft.base.etag !== detail.data?.etag);
  const original = values(base);
  const current = values(recipient);
  // При той же ревизии права могут скрыть или вернуть неизменённое назначение.
  const input =
    draft &&
    !conflict &&
    draft.input.chat_id === original.chat_id &&
    draft.input.thread_id === original.thread_id
      ? { ...draft.input, chat_id: current.chat_id, thread_id: current.thread_id }
      : (draft?.input ?? current);
  const blocked = pending || !!error || conflict || !!lookup.data || (!create && !recipient);
  const usage = recipient?.usages;
  const used = !!(
    usage?.incomplete ||
    usage?.alert_rules?.length ||
    usage?.alert_rule_ids?.length ||
    usage?.reports.length ||
    usage?.run_ids?.length
  );
  if (confirm && (used || detail.error)) setConfirm(false);
  const canDelete = manage && !!usage && !used && !draft && !blocked;

  const back = () =>
    state?.fromRecipients ? navigate(-1) : navigate('/recipients', { replace: true });
  const issues = issuesFor(input, validate, failure);
  function change(next: Values, target = conflict ? draft?.base : detail.data) {
    const original = values(target?.recipient);
    const dirty = (Object.keys(original) as (keyof Values)[]).some((k) => next[k] !== original[k]);
    setDraft(dirty ? { base: target, input: next } : undefined);
    setSaved(undefined);
    if (next.name !== unknown) setUnknown(undefined);
    setFailure(input.type === next.type ? remainingFailure(failure, input, next) : undefined);
  }
  function refresh() {
    for (const key of ['recipients', 'chat', 'graph-contracts'])
      void client.invalidateQueries({ queryKey: [key, version] });
  }
  async function submit(deleting = false) {
    if (!writable || blocked || (deleting ? !canDelete : !create && !draft)) return;
    if (!deleting) {
      setValidate(true);
      if (issuesFor(input, true).length) return;
    }
    clearFailure(detail.data ? path + '/' + detail.data.recipient.id : path);
    setBusy(true);
    setSaved(undefined);
    setFailure(undefined);
    setUnknown(undefined);
    try {
      if (deleting && detail.data) {
        await removeRecipient(detail.data);
        refresh();
        if (mounted.current) {
          client.setQueryData(
            ['removed', version, 'recipients'],
            `Получатель «${detail.data.recipient.name}» удалён.`,
          );
          void back();
        }
        return;
      }
      const result = await writeRecipient(toInput(input), detail.data);
      void client.invalidateQueries({ queryKey: ['chats', version, 'all'] });
      void client.invalidateQueries({ queryKey: ['topics', version, input.chat_id] });
      refresh();
      if (!mounted.current) return;
      if (create) {
        void navigate(linkTo('/recipients/:id', { id: result.id }), {
          replace: true,
          state: { created: true, fromRecipients: state?.fromRecipients },
        });
      } else {
        setDraft(undefined);
        setSaved(result);
        await detail.refetch();
      }
    } catch (reason) {
      const problem = reason as Failure;
      const uncertain = !problem.status || problem.status >= 500;
      if (uncertain) refresh();
      if (!mounted.current) return;
      if (deniedWrite(problem)) return;
      // После отказа покажем актуальные связи по именам из перечитанной карточки.
      setFailure(problem.error === 'resource_in_use' ? { ...problem, dependencies: [] } : problem);
      if (uncertain && create) setUnknown(input.name);
      if (
        !create &&
        (uncertain ||
          problem.error === 'version_conflict' ||
          problem.status === 428 ||
          problem.error === 'resource_in_use')
      ) {
        setChecking(problem.error !== 'resource_in_use');
        await detail.refetch();
      }
    } finally {
      setBusy(false);
    }
  }
  return (
    <SourceSettings
      resource="recipient"
      onReset={resetDetail}
      item={recipient}
      allowManage={allowed}
      busy={pending || !!error}
      backDisabled={busy}
      back={() => void back()}
      heading={
        <header ref={mounted} className={styles.row}>
          <h2>{create ? 'Новый получатель' : recipient?.name || 'Получатель'}</h2>
          {recipient && <span>Ревизия {recipient.revision}</span>}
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
      {(create || base) && (
        <div className={styles.columns}>
          <section>
            {!writable && <p>{readOnlyReason}</p>}
            {failure && <CommandError failure={failure} />}
            {unknown && lookup.data && (
              <p>
                Получатель с таким именем уже существует.{' '}
                <Link to={linkTo('/recipients/:id', { id: lookup.data })}>Открыть получателя</Link>
              </p>
            )}
            {unknown && lookup.data === null && (
              <p>Получатель не найден. Можно повторить создание.</p>
            )}
            {conflict && recipient && !pending && !error && (
              <div className={styles.conflict}>
                <Differences input={input} current={values(recipient)} />
                <button
                  onClick={() => {
                    setChecking(false);
                    setFailure(undefined);
                    setDraft(undefined);
                  }}
                >
                  Принять версию сервера
                </button>
                {draft && recipient.type === input.type && (
                  <button
                    onClick={() => {
                      const before = values(base);
                      const next = values(recipient);
                      for (const key of Object.keys(next) as (keyof Values)[])
                        if (input[key] !== before[key]) Object.assign(next, { [key]: input[key] });
                      if (
                        input.chat_id !== before.chat_id ||
                        input.thread_id !== before.thread_id
                      ) {
                        next.chat_id = input.chat_id;
                        next.thread_id = input.thread_id;
                      }
                      setChecking(false);
                      change(next, detail.data);
                    }}
                  >
                    Перенести изменения
                  </button>
                )}
              </div>
            )}
            {saved ? (
              <p role="status" className={styles.success}>
                Получатель сохранён.
              </p>
            ) : (
              navigation === 'REPLACE' &&
              state?.created &&
              !draft &&
              !failure && <p role="status">Получатель создан.</p>
            )}
            <RecipientForm
              saved={recipient}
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
            {create ? (
              <>
                <h3>Настройки доставки</h3>
                <p>
                  После создания изменить имя и канал нельзя. В отчётах получателя выбирают по
                  имени.
                </p>
              </>
            ) : (
              <>
                {!detail.error && <SharedEntityReports item={recipient} saved={saved} />}
                {manage && (
                  <>
                    {used && (
                      <p>
                        Правки повлияют на будущие доставки. Пока есть связи, удалить получателя
                        нельзя.
                      </p>
                    )}
                    <button
                      className={styles.delete}
                      disabled={!canDelete}
                      onClick={() => setConfirm(true)}
                    >
                      <Trash2 size={15} aria-hidden />
                      Удалить получателя
                    </button>
                  </>
                )}
              </>
            )}
          </aside>
        </div>
      )}
      {confirm && manage && recipient && (
        <Confirm
          title="Удалить получателя?"
          action="Удалить получателя"
          onCancel={() => setConfirm(false)}
          onConfirm={() => {
            setConfirm(false);
            void submit(true);
          }}
        >
          Получатель «{recipient.name}» и его настройки будут удалены без возможности
          восстановления.
        </Confirm>
      )}
    </SourceSettings>
  );
}
