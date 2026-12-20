import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router';
import { readReport } from '../../../entities/report';
import { dirty, loadBase, useDraft, type Draft } from '../../../entities/report-draft';
import { useSession, useSessionState } from '../../../entities/session';
import { Parameters } from '../../../features/report-parameters';
import { createSubmission } from '../../../features/submit-run';
import type { readError } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import { JournalLink } from '../../../entities/run';
import { deliveries } from '../api/recipientsList';
import { ManualRun } from './ManualRun';
import { TestRun, type Selection } from './TestRun';
import styles from './Editor.module.css';

type Props = { draft: Draft; id: string; mode: 'manual' | 'test'; onCancel: () => void };
type Failure = Error &
  Partial<Omit<ReturnType<typeof readError>, 'code'>> & {
    code?: string;
    canRetry?: boolean;
    sent?: string;
  };

export function SavedRun({ draft, id, mode, onCancel }: Props) {
  const manual = mode === 'manual';
  const { base } = draft;
  const me = useSession();
  const { version } = useSessionState();
  const client = useQueryClient();
  const receipt = ['unconfirmed-run', version, id, mode];
  const [unknown] = useState(() => client.getQueryData<boolean>(receipt));
  const { reload } = useDraft();
  const navigate = useNavigate();
  const dialog = useRef<HTMLDialogElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const active = useRef<AbortController | null>(null);
  const [selection, setSelection] = useState<Selection>();
  const [input, setInput] = useState<string | null>(null);
  const [failure, setFailure] = useState<Failure>();
  const [paused, setPaused] = useState(false);
  useLayoutEffect(() => {
    const seconds = Number(failure?.retryAfter);
    if (failure?.status !== 429 || !Number.isSafeInteger(seconds) || seconds <= 0) return;
    setPaused(true);
    const timer = setTimeout(() => setPaused(false), seconds * 1000);
    return () => clearTimeout(timer);
  }, [failure]);
  const [unlinked, setUnlinked] = useState(false);
  const linked = me.telegram_linked && !unlinked;
  const [busy, setBusy] = useState(false);
  const [retry, setRetry] = useState<ReturnType<typeof createSubmission>>();
  useLayoutEffect(() => {
    const element = dialog.current!;
    element.showModal();
    cancel.current?.focus();
    return () => {
      active.current?.abort();
      element.close();
    };
  }, []);
  const { data, error, refetch, isFetching } = useQuery({
    queryKey: ['saved-run', version, id, base.revision, mode],
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    queryFn: async ({ signal }) => {
      const report = await readReport(id, true, signal);
      if (report.revision !== base.revision || report.archived || (manual && !report.active))
        throw new Error('Отчёт изменился. Загрузите актуальную версию.');
      if (!report.outputs.length) throw new Error('Нет выходов отчёта.');
      return { ...report, people: manual ? await deliveries(base.text, signal) : [] };
    },
  });
  const selected = selection ?? {
    nodes: data?.outputs.map((o) => o.node_id) ?? [],
    telegram: false,
  };
  const { nodes, telegram } = selected;
  const stale =
    failure?.code === 'version_conflict' ||
    failure?.code === 'report_archived' ||
    failure?.code === 'report_inactive' ||
    failure?.code === 'configuration_changed';
  const canDeliver = data?.outputs.some(
    (o) => nodes.includes(o.node_id) && o.formats.some((f) => f !== 'html'),
  );
  const invalidTest = !nodes.length || (telegram && (!linked || !canDeliver));
  const html = !!data?.outputs.some((o) => o.dashboard);
  const noTarget = manual && !html && !data?.people.length;
  const disabled =
    busy ||
    paused ||
    noTarget ||
    !data ||
    !!error ||
    isFetching ||
    !input ||
    stale ||
    (!manual && invalidTest);
  async function send() {
    if (busy || (!retry && (disabled || !input || !data))) return;
    const controller = retry ? active.current! : new AbortController();
    active.current = controller;
    const { signal } = controller;
    const submission = retry ?? createSubmission(signal);
    let checking = !retry;
    setBusy(true);
    setFailure(undefined);
    try {
      let accepted;
      if (retry) accepted = await retry.retry();
      else {
        const latest = await loadBase(id, signal);
        if (latest.archived || latest.version !== base.version || latest.revision !== base.revision)
          throw new Error('Отчёт изменился. Загрузите актуальную версию.');
        if (manual) {
          const current = await deliveries(base.text, signal);
          if (current.some((p, i) => data?.people[i] !== p))
            throw new Error('Изменились получатели. Откройте подтверждение заново.');
        }
        signal.throwIfAborted();
        const options = manual
          ? { mode: 'manual', confirm: true }
          : {
              mode: 'test',
              destination: telegram ? 'telegram' : 'file',
              export_nodes: nodes.length === data?.outputs.length ? undefined : nodes,
            };
        const json =
          JSON.stringify(options).slice(0, -1) +
          ',"report_revision":' +
          base.revision +
          ',' +
          input!.slice(1);
        // Проверка сессии может размонтировать диалог, даже если сервер уже принял запуск.
        client.setQueryData(receipt, true);
        checking = false;
        accepted = await submission.start({ id, json });
      }
      if (signal.aborted) return;
      client.removeQueries({ queryKey: receipt, exact: true });
      void navigate(linkTo('/runs/:id', { id: accepted.run_id }));
    } catch (e) {
      if (signal.aborted) return;
      const failure = e as Failure;
      if (
        !checking &&
        !retry &&
        !unknown &&
        failure.status &&
        failure.status >= 400 &&
        failure.status < 500
      )
        client.removeQueries({ queryKey: receipt, exact: true });
      if (checking) failure.code = 'configuration_changed';
      if (failure.code === 'report_archived') failure.message = 'Отчёт в архиве.';
      if (failure.code === 'report_inactive') failure.message = 'Отчёт выключен.';
      if (failure.code === 'telegram_not_linked') {
        setUnlinked(true);
        failure.message = 'Telegram не привязан. Выберите файл или проверьте привязку в профиле.';
      }
      failure.sent = input ?? undefined;
      setFailure(failure);
      setRetry(failure.canRetry ? submission : undefined);
      setBusy(false);
    }
  }
  return (
    <dialog
      className={styles.save}
      ref={dialog}
      onCancel={(event) => {
        event.preventDefault();
        if (!busy) onCancel();
      }}
      aria-labelledby="run-title"
    >
      <h3 id="run-title">
        {manual ? 'Запустить с рассылкой?' : 'Тестовый запуск'} · Версия {base.version}
      </h3>
      <div className={styles.review}>
        {unknown && (
          <div role="alert">
            Результат предыдущей отправки неизвестен. Перед новым запуском проверьте журнал.{' '}
            <JournalLink reportId={id} />
          </div>
        )}
        {isFetching && <p role="status">Загружаем настройки…</p>}
        {error && (
          <div role="alert">
            {error.message}{' '}
            <button
              onClick={() => {
                reload();
                void refetch();
              }}
            >
              Обновить данные
            </button>
          </div>
        )}
        {data && (
          <>
            <strong>
              {data.title} · {data.name}
            </strong>
            {dirty(draft) && (
              <p className={styles.changed}>
                Несохранённые изменения не войдут в запуск.{' '}
                <button disabled={busy} onClick={onCancel}>
                  Вернуться к сохранению
                </button>
              </p>
            )}
            {!data.presets && <p>Без периода{!data.parameters.length && ' и параметров'}</p>}
            <fieldset className={styles.runForm} disabled={busy || !!retry}>
              <Parameters
                reportId={id}
                fields={data.parameters}
                presets={data.presets}
                defaultPeriod={data.defaultPeriod}
                zone={me.report_timezone}
                onSnapshot={setInput}
                errors={failure?.fields}
                errorsFor={failure?.sent}
              />
              {manual ? (
                <ManualRun text={base.text} people={data.people} html={html} />
              ) : (
                <TestRun
                  linked={linked}
                  canDeliver={!!canDeliver}
                  selection={selected}
                  onChange={setSelection}
                  outputs={data.outputs}
                />
              )}
            </fieldset>
          </>
        )}
        {failure && (
          <div role="alert">
            {failure.message} {failure.requestId && <RequestId requestId={failure.requestId} />}{' '}
            {stale && (
              <button
                onClick={() => {
                  onCancel();
                  reload();
                }}
              >
                Обновить данные
              </button>
            )}{' '}
            {!unknown && <JournalLink reportId={id} />}
          </div>
        )}
      </div>
      <div className={styles.actions}>
        <button ref={cancel} disabled={busy} onClick={onCancel}>
          Отмена
        </button>
        <button
          className={manual ? styles.danger : styles.primary}
          disabled={retry ? busy || (telegram && !linked) : disabled}
          onClick={() => void send()}
        >
          {busy
            ? 'Отправляем…'
            : retry
              ? 'Повторить исходный запрос'
              : manual
                ? 'Подтвердить рассылку'
                : 'Запустить тест'}
        </button>
      </div>
    </dialog>
  );
}
