import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, LoaderCircle, Trash2 } from 'lucide-react';
import { useContext, useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useNavigationType } from 'react-router';
import { can, useSessionState } from '../../../entities/session';
import { Application } from './Application';
import { remainingFailure, type Cron, type SchedulerStatus } from '../../../shared/api';
import { linkTo, UnsavedResourceContext, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { SharedEntityReports } from '../../../shared/ui/Reports';
import { ActionBar } from '../../../shared/ui/ActionBar';
import styles from '../../../shared/ui/Resource.module.css';
import { ResourceList } from '../../../widgets/resource-list';
import {
  findCron,
  readCron,
  readCrons,
  removeCron,
  writeCron,
  type Failure,
  type Target,
} from '../api/crons';
import { values, issuesFor, type Schedule, type Values } from '../model/form';
import { CronForm, Differences, NextRuns } from './CronForm';

export function Crons({ id }: { id?: string }) {
  const { state } = useSessionState();
  const [deleted, setDeleted] = useState<SchedulerStatus | null>();
  const { key } = useLocation();
  useLayoutEffect(() => {
    if (id) setDeleted(undefined);
  }, [id]);
  const active = state.status === 'authenticated';
  const writable = active && can(state.me, 'manage_delivery');
  return (
    <section className={styles.page} hidden={!active}>
      {id ? (
        <Card key={key} onDeleted={setDeleted} id={id} writable={writable} />
      ) : (
        <>
          {deleted !== undefined && (
            <>
              <p role="status">Расписание удалено.</p>
              <Application initial={deleted} />
            </>
          )}
          <ResourceList section="crons" admin={writable} read={readCrons} />
        </>
      )}
    </section>
  );
}

function Card({
  id,
  writable,
  onDeleted,
}: {
  onDeleted: (status: SchedulerStatus | null) => void;
  id: string;
  writable: boolean;
}) {
  const create = id === 'new';
  const { state: session, version, clearFailure } = useSessionState();
  const active = session.status === 'authenticated';
  const { state } = useLocation();
  const navigation = useNavigationType();
  const navigate = useNavigate();
  const client = useQueryClient();
  const mounted = useRef<HTMLDivElement>(null);
  const [draft, setDraft] = useState<{ base?: Target; input: Values; partial: Schedule | null }>();
  const [failure, setFailure] = useState<Failure>();
  const [saved, setSaved] = useState<Cron>();
  const [checking, setChecking] = useState(false);
  const [unknown, setUnknown] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [validate, setValidate] = useState(false);
  const path = '/api/v1/crons';
  const readPath = create ? path : path + '/' + id;
  const denied = session.failure?.path === readPath;
  const options = { retry: false, gcTime: 0, staleTime: Infinity };
  const detail = useQuery({
    ...options,
    queryKey: ['cron', version, id],
    queryFn: ({ signal }) => readCron(id, signal),
    enabled: active && !create && !denied,
  });
  const lookup = useQuery({
    ...options,
    queryKey: ['cron-lookup', version, unknown],
    queryFn: ({ signal }) => findCron(unknown!, signal),
    enabled: active && !!unknown && !denied,
  });
  const error = detail.error ?? lookup.error;
  const pending = busy || detail.isFetching || lookup.isFetching;
  const cron = saved && (detail.isFetching || detail.error) ? saved : detail.data?.cron;
  const created = navigation === 'REPLACE' && state?.created && !saved;
  const scheduler = cron?.scheduler ?? (created ? state.scheduler : undefined);
  const savedCurrent = saved && saved.revision === cron?.revision;
  const base = draft?.base?.cron ?? cron;
  usePageError(!base && detail.error, !create && !base && denied);
  const input = draft?.input ?? values(cron);
  const conflict = checking || !!(draft?.base && draft.base.etag !== detail.data?.etag);
  const blocked =
    pending || !!error || conflict || !!lookup.data || !!draft?.partial || (!create && !cron);
  const usage = cron?.usages;
  const used = !!(usage?.reports.length || usage?.run_ids?.length);
  const canDelete = !!usage && !used && !draft && !blocked;
  const [, setResource] = useContext(UnsavedResourceContext);
  useLayoutEffect(() => {
    setResource(draft ? 'расписания' : '');
    return () => setResource('');
  }, [draft, setResource]);
  const back = () => (state?.fromCrons ? navigate(-1) : navigate('/crons', { replace: true }));
  const issues = issuesFor(input, validate, create, failure);
  function change(
    next: Values,
    partial = draft?.partial ?? null,
    target = draft?.base ?? detail.data,
  ) {
    const original = values(target?.cron);
    const dirty = (Object.keys(original) as (keyof Values)[]).some((k) => next[k] !== original[k]);
    setDraft(dirty || partial ? { base: target, input: next, partial } : undefined);
    if (next.name !== unknown) setUnknown(undefined);
    setFailure(remainingFailure(failure, input, next));
  }
  function refresh() {
    for (const key of ['crons', 'graph-contracts'])
      void client.invalidateQueries({ queryKey: [key, version] });
  }
  async function submit(deleting = false) {
    if (!writable || blocked || (deleting ? !canDelete : !create && !draft)) return;
    if (!deleting) {
      setValidate(true);
      if (issuesFor(input, true, create).length) return;
    }
    clearFailure(detail.data ? path + '/' + detail.data.cron.id : path);
    setBusy(true);
    setFailure(undefined);
    setUnknown(undefined);
    try {
      if (deleting && detail.data) {
        const status = await removeCron(detail.data);
        refresh();
        if (mounted.current) {
          onDeleted(status);
          void back();
        }
        return;
      }
      const result = await writeCron(input, detail.data);
      refresh();
      if (!mounted.current) return;
      if (create) {
        void navigate(linkTo('/crons/:id', { id: result.id }), {
          replace: true,
          state: { created: true, scheduler: result.scheduler, fromCrons: state?.fromCrons },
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
      setFailure(problem);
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
    <div ref={mounted}>
      <ActionBar>
        <button onClick={() => void back()} disabled={busy}>
          <ArrowLeft size={15} aria-hidden />К расписаниям
        </button>
      </ActionBar>
      <header className={styles.row}>
        <h2>{create ? 'Новое расписание' : cron?.name || 'Расписание'}</h2>
        {cron && <span>Ревизия {cron.revision}</span>}
      </header>
      {pending && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> {busy ? 'Выполняем запрос…' : 'Загружаем данные…'}
        </p>
      )}
      {denied && (unknown || (!create && (!detail.data || detail.error))) ? (
        <button onClick={() => clearFailure(readPath)}>Повторить загрузку</button>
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
          {created ? 'Расписание создано.' : 'Расписание сохранено.'}
        </p>
      )}
      {(create || base || scheduler) && (
        <div className={styles.columns}>
          <section>
            {scheduler && (
              <Application
                key={saved?.revision ?? id}
                id={id}
                initial={scheduler}
                target={saved?.scheduler.desired_revision ?? state?.scheduler?.desired_revision}
                reading={detail.isFetching || !!detail.error}
              />
            )}
            {!writable && <p>Только просмотр. Для изменений нужно право управления рассылками.</p>}
            {failure && <CommandError failure={failure} />}
            {unknown && lookup.data && (
              <p>
                Расписание с таким именем уже существует.{' '}
                <Link to={linkTo('/crons/:id', { id: lookup.data })}>Открыть расписание</Link>
              </p>
            )}
            {unknown && lookup.data === null && (
              <p>Расписание не найдено. Можно повторить создание.</p>
            )}
            {conflict && cron && !pending && !error && (
              <div className={styles.conflict}>
                <Differences input={input} current={values(cron)} />
                <button
                  onClick={() => {
                    setChecking(false);
                    setFailure(undefined);
                    setDraft(undefined);
                  }}
                >
                  Принять версию сервера
                </button>
                {draft && (
                  <button
                    onClick={() => {
                      const before = values(base);
                      const next = values(cron);
                      for (const key of Object.keys(next) as (keyof Values)[])
                        if (input[key] !== before[key]) Object.assign(next, { [key]: input[key] });
                      setChecking(false);
                      change(next, draft.partial, detail.data);
                    }}
                  >
                    Перенести изменения
                  </button>
                )}
              </div>
            )}
            {(create || base) && (
              <CronForm
                input={input}
                partial={draft?.partial}
                create={create}
                issues={issues}
                writable={writable}
                pending={pending || !!detail.error}
                blocked={blocked || (!create && !draft)}
                onChange={change}
                onSave={() => void submit()}
              />
            )}
          </section>
          {(create || base) && (
            <aside>
              {create ? (
                <>
                  <h3>Применение</h3>
                  <p>
                    Имя нельзя изменить. После сохранения здесь появятся ближайшие срабатывания в
                    зоне отчётов.
                  </p>
                </>
              ) : (
                <>
                  {cron && active && <NextRuns cron={cron} zone={session.me.report_timezone} />}
                  <h3>Связанные отчёты</h3>
                  <SharedEntityReports reports={usage?.reports} />
                  {usage?.run_ids?.map((run) => (
                    <Link key={run} to={linkTo('/runs/:id', { id: run })}>
                      Запуск {run}
                    </Link>
                  ))}
                  {savedCurrent && saved.affected_reports && (
                    <>
                      <h3>Затронутые отчёты</h3>
                      <SharedEntityReports reports={saved.affected_reports} />
                    </>
                  )}
                  {writable && (
                    <>
                      <p>
                        {used
                          ? 'Правки повлияют на следующие запуски. Пока есть связи, удалить расписание нельзя.'
                          : 'Перед удалением проверьте связи с отчётами.'}
                      </p>
                      <button
                        className={styles.delete}
                        disabled={!canDelete}
                        onClick={() => setConfirm(true)}
                      >
                        <Trash2 size={15} aria-hidden />
                        Удалить расписание
                      </button>
                    </>
                  )}
                </>
              )}
            </aside>
          )}
        </div>
      )}
      {confirm && cron && (
        <Confirm
          title="Удалить расписание?"
          action="Удалить расписание"
          onCancel={() => setConfirm(false)}
          onConfirm={() => {
            setConfirm(false);
            void submit(true);
          }}
        >
          Расписание «{cron.name}» будет удалено без возможности восстановления.
        </Confirm>
      )}
    </div>
  );
}
