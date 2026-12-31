import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router';
import { deliveries, readReportResponse } from '../../../entities/report';
import { dirty, readBase, useDraft, type Base } from '../../../entities/report-draft';
import { useSession, useSessionState } from '../../../entities/session';
import { Parameters, type ParameterDraft } from '../../../features/report-parameters';
import { createSubmission, useRetryExpired } from '../../../features/submit-run';
import { getReport, readError } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { JournalLink } from '../../../entities/run';
import dialogStyles from '../../../shared/ui/ReportReview.module.css';
import { ManualRun } from './ManualRun';
import { TestRun, type Selection } from './TestRun';
import styles from './SavedRun.module.css';

type Props = { id: string; onCancel: (message?: string) => void } & (
  { mode: 'manual'; base?: never } | { mode: 'test'; base: Base }
);
type Failure = Error &
  Partial<Omit<ReturnType<typeof readError>, 'code'>> & {
    code?: string;
    canRetry?: boolean;
    sent?: string;
  };

async function readSettings(id: string, manual: boolean, signal: AbortSignal) {
  const { error, response } = await getReport({ path: { id }, signal, parseAs: 'stream' });
  if (!response?.ok) throw readError({ error, response });
  const report = await readReportResponse(response.clone(), id, true);
  if (!report.actions.use || (!manual && !report.actions.edit))
    throw Object.assign(new Error('Запуск недоступен.'), { status: 403 });
  if (report.archived) throw new Error('Отчёт в архиве.');
  if (manual && !report.active) throw new Error('Отчёт выключен.');
  if (!/^[1-9]\d*$/.test(report.revision)) throw new Error('Не удалось определить ревизию отчёта.');
  const saved = report.actions.edit ? await readBase(response, id) : undefined;
  const delivery = manual ? await deliveries(id, report.revision, saved?.text, signal) : undefined;
  return { ...report, saved, delivery };
}

export function SavedRun({ base, id, mode, onCancel }: Props) {
  const manual = mode === 'manual';
  const me = useSession();
  const { version } = useSessionState();
  const client = useQueryClient();
  const receipt = ['unconfirmed-run', version, id, mode];
  const [unknown, setUnknown] = useState(() => client.getQueryData<boolean>(receipt));
  const { draft, reload } = useDraft();
  const navigate = useNavigate();
  const dialog = useRef<HTMLDialogElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const active = useRef<AbortController | null>(null);
  const [selection, setSelection] = useState<Selection>();
  const [parameters, setParameters] = useState<{ revision: string; input: ParameterDraft }>();
  const [input, setInput] = useState<string | null>(null);
  const [failure, setFailure] = useState<Failure>();
  const expired = useRetryExpired(failure);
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
      const report = await readSettings(id, manual, signal);
      if (!manual && (report.revision !== base.revision || report.saved?.version !== base.version))
        throw new Error('Отчёт изменился. Загрузите актуальную версию.');
      if (!report.outputs.length) throw new Error('Нет выходов отчёта.');
      return report;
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
  const lost = failure?.status === 404 || failure?.status === 403;
  useLayoutEffect(() => {
    const denied = error && 'status' in error && (error.status === 403 || error.status === 404);
    if (!lost && !denied) return;
    onCancel('Объект недоступен.');
    if (!manual) reload();
  }, [lost, error, manual, onCancel, reload]);
  const stale =
    failure?.code === 'version_conflict' ||
    failure?.code === 'report_archived' ||
    failure?.code === 'report_inactive' ||
    failure?.code === 'delivery_changed' ||
    failure?.code === 'delivery_unavailable' ||
    failure?.code === 'configuration_changed';
  const canDeliver = data?.outputs.some(
    (o) => nodes.includes(o.node_id) && o.formats.some((f) => f !== 'html'),
  );
  const invalidTest = !nodes.length || (telegram && (!linked || !canDeliver));
  const html = !!data?.outputs.some((o) => o.dashboard);
  const recipients = data?.delivery?.recipients;
  const withoutDelivery = recipients?.length === 0;
  const noTarget = !html && recipients?.every((recipient) => recipient.delivery_issue);
  const disabled =
    busy ||
    unknown ||
    expired ||
    failure?.canRetry === false ||
    paused ||
    noTarget ||
    !data ||
    !!error ||
    isFetching ||
    !input ||
    stale ||
    (!manual && invalidTest);
  async function send() {
    if (busy || expired || !data || (!retry && (disabled || !input))) return;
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
        const latest = await readSettings(id, manual, signal);
        if (data.saved && !latest.saved)
          throw Object.assign(new Error('Объект недоступен.'), { status: 404 });
        if (latest.saved?.version !== data.saved?.version || latest.revision !== data.revision)
          throw new Error('Отчёт изменился. Загрузите актуальную версию.');
        if (manual && JSON.stringify(latest.delivery) !== JSON.stringify(data.delivery))
          throw new Error('Изменились условия доставки. Обновите данные и проверьте их снова.');
        signal.throwIfAborted();
        const options = manual
          ? { mode: 'manual', confirm: true, delivery_version: data.delivery!.delivery_version }
          : {
              mode: 'test',
              destination: telegram ? 'telegram' : 'file',
              export_nodes: nodes.length === data.outputs.length ? undefined : nodes,
            };
        const json =
          JSON.stringify(options).slice(0, -1) +
          ',"report_revision":' +
          data.revision +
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
      if (failure.code === 'delivery_changed')
        failure.message = 'Изменились условия доставки. Обновите данные и проверьте их снова.';
      if (failure.code === 'delivery_unavailable')
        failure.message = 'Все получатели недоступны. Обновите данные перед запуском.';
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
        {manual ? 'Запустить отчёт?' : 'Тестовый запуск'}
        {!lost && !error && data?.saved && ' · Версия ' + data.saved.version}
      </h3>
      <div className={dialogStyles.review}>
        {unknown && (
          <div role="alert">
            Результат предыдущей отправки неизвестен. Сначала проверьте журнал. Новый запуск может
            повторить расчёт или доставку. <JournalLink reportId={id} />
          </div>
        )}
        {isFetching && <p role="status">Загружаем настройки…</p>}
        {error && (
          <div role="alert">
            {error.message} <button onClick={refresh}>Обновить данные</button>
          </div>
        )}
        {data && !error && !lost && (
          <>
            <strong>
              {data.title} · {data.name}
            </strong>
            {data.actions.edit && draft?.base.id === id && dirty(draft) && (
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
                key={data.revision}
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
              {manual && !stale && !isFetching && (
                <ManualRun
                  text={data.saved?.text}
                  outputs={data.outputs}
                  delivery={data.delivery!}
                  html={html}
                />
              )}
              {noTarget && !withoutDelivery && !stale && !isFetching && (
                <div role="alert">
                  Все получатели недоступны. Нет выхода HTML для записи в историю.{' '}
                  <button type="button" onClick={refresh}>
                    Обновить данные
                  </button>
                </div>
              )}
              {!manual && (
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
            {expired ? 'Срок проверки истёк. Сначала проверьте журнал.' : failure.message}{' '}
            {stale && <button onClick={refresh}>Обновить данные</button>}{' '}
            {!unknown && <JournalLink reportId={id} />}
          </div>
        )}
      </div>
      <div className={dialogStyles.actions}>
        <button ref={cancel} disabled={busy} onClick={() => onCancel()}>
          Отмена
        </button>
        {unknown ? (
          <button onClick={() => setUnknown(false)}>Новый запуск</button>
        ) : (
          !expired &&
          failure?.canRetry !== false && (
            <button
              className={
                !retry && manual && !withoutDelivery ? styles.danger : dialogStyles.primary
              }
              disabled={retry ? busy || (telegram && !linked) : disabled}
              onClick={() => void send()}
            >
              {busy
                ? 'Отправляем…'
                : retry
                  ? 'Проверить исходный запрос'
                  : !manual
                    ? 'Запустить тест'
                    : withoutDelivery
                      ? 'Запустить без отправки'
                      : 'Подтвердить рассылку'}
            </button>
          )
        )}
      </div>
    </dialog>
  );
}
