import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router';
import { deliveries, readReportResponse } from '../../../entities/report';
import {
  dirty,
  inspect,
  loadBase,
  readBase,
  useDraft,
  type Base,
} from '../../../entities/report-draft';
import { useSession, useSessionState } from '../../../entities/session';
import { Parameters, type ParameterDraft } from '../../../features/report-parameters';
import { createSubmission } from '../../../features/submit-run';
import { getReport, readError } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import { JournalLink } from '../../../entities/run';
import dialogStyles from '../../../shared/ui/ReportReview.module.css';
import { ManualRun } from './ManualRun';
import { TestRun, type Selection } from './TestRun';
import styles from './SavedRun.module.css';

type Props = { id: string; onCancel: () => void } & (
  { mode: 'manual'; base?: never } | { mode: 'test'; base: Base }
);
type Failure = Error &
  Partial<Omit<ReturnType<typeof readError>, 'code'>> & {
    code?: string;
    canRetry?: boolean;
    sent?: string;
  };

export function SavedRun({ base, id, mode, onCancel }: Props) {
  const manual = mode === 'manual';
  const me = useSession();
  const { version } = useSessionState();
  const client = useQueryClient();
  const receipt = ['unconfirmed-run', version, id, mode];
  const [unknown] = useState(() => client.getQueryData<boolean>(receipt));
  const { draft, reload } = useDraft();
  const navigate = useNavigate();
  const dialog = useRef<HTMLDialogElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const active = useRef<AbortController | null>(null);
  const [selection, setSelection] = useState<Selection>();
  const [parameters, setParameters] = useState<{ revision: string; input: ParameterDraft }>();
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
    queryKey: ['saved-run', version, id, base?.revision, mode],
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    queryFn: async ({ signal }) => {
      const { error, response } = await getReport({ path: { id }, signal, parseAs: 'stream' });
      if (!response?.ok) throw readError({ error, response });
      const saved = await readBase(response.clone(), id);
      const report = await readReportResponse(response, id, true);
      if (
        report.archived ||
        (manual
          ? !report.active
          : saved.revision !== base.revision || saved.version !== base.version)
      )
        throw new Error('Отчёт изменился. Загрузите актуальную версию.');
      if (!report.outputs.length) throw new Error('Нет выходов отчёта.');
      return { ...report, saved, people: manual ? await deliveries(saved.text, signal) : [] };
    },
  });
  function refresh() {
    cancel.current?.focus();
    setFailure(undefined);
    if (!manual) reload();
    void refetch();
  }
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
    if (busy || !data || (!retry && (disabled || !input))) return;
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
        if (
          latest.archived ||
          latest.version !== data.saved.version ||
          latest.revision !== data.saved.revision ||
          (manual && !inspect(latest.text).active)
        )
          throw new Error('Отчёт изменился. Загрузите актуальную версию.');
        if (manual) {
          const current = await deliveries(latest.text, signal);
          if (current.length !== data.people.length || current.some((p, i) => data.people[i] !== p))
            throw new Error('Изменились получатели. Откройте подтверждение заново.');
        }
        signal.throwIfAborted();
        const options = manual
          ? { mode: 'manual', confirm: true }
          : {
              mode: 'test',
              destination: telegram ? 'telegram' : 'file',
              export_nodes: nodes.length === data.outputs.length ? undefined : nodes,
            };
        const json =
          JSON.stringify(options).slice(0, -1) +
          ',"report_revision":' +
          data.saved.revision +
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
      className={dialogStyles.save}
      ref={dialog}
      onCancel={(event) => {
        event.preventDefault();
        if (!busy) onCancel();
      }}
      aria-labelledby="run-title"
    >
      <h3 id="run-title">
        {manual ? 'Запустить с рассылкой?' : 'Тестовый запуск'}
        {data && ' · Версия ' + data.saved.version}
      </h3>
      <div className={dialogStyles.review}>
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
            {'requestId' in error && typeof error.requestId === 'string' && (
              <RequestId requestId={error.requestId} />
            )}
            <button onClick={refresh}>Обновить данные</button>
          </div>
        )}
        {data && !error && (
          <>
            <strong>
              {data.title} · {data.name}
            </strong>
            {draft?.base.id === id && dirty(draft) && (
              <p className={dialogStyles.changed}>
                Несохранённые изменения не войдут в запуск.{' '}
                <button
                  disabled={busy}
                  onClick={() => {
                    onCancel();
                    if (manual) void navigate(linkTo('/reports/:id/edit', { id }));
                  }}
                >
                  Вернуться к сохранению
                </button>
              </p>
            )}
            {!data.presets && <p>Без периода{!data.parameters.length && ' и параметров'}</p>}
            <fieldset className={styles.runForm} disabled={busy || isFetching || !!retry}>
              <Parameters
                key={data.saved.revision}
                initial={parameters?.revision === data.revision ? parameters.input : undefined}
                remember={(input) => setParameters({ revision: data.revision, input })}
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
                <ManualRun
                  text={data.saved.text}
                  outputs={data.outputs}
                  people={data.people}
                  html={html}
                />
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
            {stale && <button onClick={refresh}>Обновить данные</button>}{' '}
            {!unknown && <JournalLink reportId={id} />}
          </div>
        )}
      </div>
      <div className={dialogStyles.actions}>
        <button ref={cancel} disabled={busy} onClick={onCancel}>
          Отмена
        </button>
        <button
          className={manual ? styles.danger : dialogStyles.primary}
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
