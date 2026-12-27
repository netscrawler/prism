import { Popover } from '@mantine/core';
import { useQueryClient } from '@tanstack/react-query';
import { CircleAlert, FileDown, Send } from 'lucide-react';
import { useId, useLayoutEffect, useRef, useState, type ComponentProps } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import { useSession, useSessionState } from '../../../entities/session';
import { Parameters } from '../../../features/report-parameters';
import { createSubmission } from '../../../features/submit-run';
import { linkTo } from '../../../shared/routes';
import type { readError, ReportOutputViewer } from '../../../shared/api';
import type { useVersionFile } from './useVersionFile';
import styles from './Report.module.css';

type Failure = Error &
  Partial<Omit<ReturnType<typeof readError>, 'code'>> & { code?: string; canRetry?: boolean };

type Receipt = {
  nodes: string[];
  telegram: boolean;
  error?: Failure;
  sent?: string;
  until?: number;
  retry?: {
    telegram: boolean;
    controller: AbortController;
    submission: ReturnType<typeof createSubmission>;
  };
};

type Props = {
  form: ComponentProps<typeof Parameters> & {
    reportId: string;
    onUnavailable: (error: Error) => void;
  };
  selected: ReportOutputViewer;
  outputs: ReportOutputViewer[];
  revision: string;
  readyFile?: ReturnType<typeof useVersionFile>;
};

export function Receive({ form, selected, outputs, revision, readyFile }: Props) {
  const { pathname, key, state: origin } = useLocation();
  const [unlinked, setUnlinked] = useState(false);
  const linked = useSession().telegram_linked && !unlinked;
  const { version } = useSessionState();
  const client = useQueryClient();
  const queryKey = ['report-parameters', version, form.reportId, key, revision, 'delivery'];
  const [receipt, setReceipt] = useState<Receipt>(
    () => client.getQueryData<Receipt>(queryKey) ?? { nodes: [selected.node_id], telegram: false },
  );
  const { nodes, telegram, error, sent, until } = receipt;
  const [open, setOpen] = useState(!!error);
  const panel = useId();
  const trigger = useRef<HTMLButtonElement>(null);
  function toggle(sendToTelegram: boolean) {
    setOpen(!open || telegram !== sendToTelegram);
    save({ telegram: sendToTelegram });
  }
  function save(changes: Partial<Receipt>) {
    const next = client.setQueryData<Receipt>(queryKey, (prev) => ({
      ...(prev ?? receipt),
      ...changes,
    }));
    if (next) setReceipt(next);
  }
  function setNodes(nodes: string[]) {
    save({ nodes });
  }
  const [draft, setDraft] = useState<string | null>(null);
  const navigate = useNavigate();
  const [pending, setPending] = useState(false);
  const active = useRef<AbortController | null>(null);
  useLayoutEffect(() => () => active.current?.abort(), []);
  useLayoutEffect(() => {
    if (!until) return;
    const timer = setTimeout(() => save({ until: undefined }), Math.max(0, until - Date.now()));
    return () => clearTimeout(timer);
  }, [until]);
  const all = nodes.length === outputs.length;
  const formats = new Set(
    outputs.filter((o) => nodes.includes(o.node_id)).flatMap((o) => o.formats),
  );
  const excluded = telegram && formats.delete('html');
  const needsLink = telegram && !linked;
  const retryBlocked = receipt.retry && (receipt.retry.telegram !== telegram || needsLink);
  const disabled = pending || !!until || !draft || !formats.size || needsLink;
  // BrowserRouter меняет запись истории до размонтирования прежнего отчёта.
  function onReport() {
    return (
      window.location.pathname === pathname && (window.history.state?.key ?? 'default') === key
    );
  }

  async function send(retry?: Receipt['retry']) {
    if (active.current || !onReport() || (retry ? retryBlocked : disabled)) return;
    const controller = retry?.controller ?? new AbortController();
    const current = retry?.submission ?? createSubmission(controller.signal);
    active.current = controller;
    setPending(true);
    // Проверка сессии размонтирует форму. У прерванного запроса результат неизвестен.
    save({
      retry: undefined,
      sent: retry ? sent : (draft ?? undefined),
      error: new Error('Отправка прервана. Проверьте журнал перед новой отправкой.'),
    });
    try {
      if (!/^[1-9]\d{0,18}$/.test(revision) || BigInt(revision) > 9223372036854775807n)
        throw new Error('Проверьте версию отчёта.');
      const result = await (retry
        ? current.retry()
        : current.start({
            id: form.reportId,
            // Сохраняем исходные числовые лексемы параметров и ревизии.
            json: `{"mode":"${telegram ? 'telegram' : 'file'}","report_revision":${revision},${all ? '' : '"export_nodes":' + JSON.stringify(nodes) + ','}${draft?.slice(1)}`,
          }));
      if (!controller.signal.aborted && onReport()) {
        save({ error: undefined });
        void navigate(linkTo('/runs/:id', { id: result.run_id }));
      }
    } catch (reason) {
      if (controller.signal.aborted || !onReport()) return;
      const failure: Failure =
        reason instanceof Error ? reason : new Error('Не удалось получить отчёт.');
      if (failure.code === 'report_archived') failure.message = 'Отчёт в архиве.';
      if (failure.code === 'report_inactive') failure.message = 'Отчёт выключен.';
      if (
        failure.status === 403 ||
        failure.status === 404 ||
        ['version_conflict', 'report_inactive', 'report_archived'].includes(failure.code ?? '')
      )
        return form.onUnavailable(failure);
      if (failure.code === 'nothing_to_deliver')
        failure.message = 'Нет форматов для Telegram. Измените выбор выходов или скачайте файл.';
      if (failure.code === 'telegram_not_linked') {
        setUnlinked(true);
        failure.message = 'Telegram не привязан. Проверьте привязку в профиле.';
      }
      const seconds = Number(failure.retryAfter);
      save({
        error: failure,
        retry: failure.canRetry
          ? { telegram: retry?.telegram ?? telegram, controller, submission: current }
          : undefined,
        until:
          failure.status === 429 && Number.isSafeInteger(seconds) && seconds > 0
            ? Date.now() + 1000 * seconds
            : undefined,
      });
    } finally {
      active.current = null;
      if (!controller.signal.aborted) setPending(false);
    }
  }
  const failure = pending ? undefined : error;
  const { onApply } = form;
  const parameters = (
    <Parameters
      {...form}
      onApply={
        onApply &&
        ((json) => {
          if (failure?.status === 422 || failure?.status === 400) save({ error: undefined });
          onApply(json);
        })
      }
      errors={failure?.fields?.length ? failure.fields : form.errors}
      errorsFor={failure?.fields?.length ? sent : form.errorsFor}
      onSnapshot={(json) => {
        setDraft(json);
        form.onSnapshot?.(json);
      }}
    />
  );
  const controls = (
    <div className={styles.delivery}>
      <fieldset>
        <legend>Выходы</legend>
        {outputs.length > 1 && (
          <label>
            <input
              type="checkbox"
              checked={all}
              onChange={(event) =>
                setNodes(event.target.checked ? outputs.map((o) => o.node_id) : [])
              }
            />
            Все выходы
          </label>
        )}
        {outputs.map(({ node_id, title }) => (
          <label key={node_id}>
            <input
              type="checkbox"
              checked={nodes.includes(node_id)}
              onChange={(event) =>
                setNodes(
                  event.target.checked ? [...nodes, node_id] : nodes.filter((id) => id !== node_id),
                )
              }
            />
            {title} <code>{node_id}</code>
          </label>
        ))}
      </fieldset>
      <p role="status">
        {!nodes.length
          ? 'Выберите хотя бы один выход.'
          : formats.size
            ? 'Форматы · ' + [...formats].join(', ').toUpperCase()
            : 'Нет доступных форматов.'}{' '}
        {excluded && 'HTML не отправляется в Telegram.'}
      </p>
      {needsLink && (
        <Link
          className={styles.back}
          to="/profile"
          state={{
            reportPath: pathname,
            fromCatalog: origin?.fromCatalog,
            file: selected.dashboard ? undefined : selected.node_id,
            historyOnly: !form.onApply,
          }}
        >
          Привязать Telegram в профиле
        </Link>
      )}
      <button
        className={styles.primary}
        type="button"
        disabled={disabled}
        onClick={(event) => {
          if (event.detail < 2) void send();
        }}
      >
        {pending ? 'Отправляем…' : telegram ? 'В мой Telegram' : 'Сформировать заново'}
      </button>
      {open && failure && (
        <>
          <p role="alert">
            <CircleAlert size={15} aria-hidden /> {failure.message}
          </p>
          {receipt.retry && (
            <button
              type="button"
              disabled={retryBlocked}
              onClick={(event) => {
                if (event.detail < 2) void send(receipt.retry);
              }}
            >
              Повторить исходный запрос · {receipt.retry.telegram ? 'Telegram' : 'файл'}
            </button>
          )}
        </>
      )}
    </div>
  );
  return (
    <>
      {onApply && parameters}
      <div
        className={styles.receipt}
        onKeyDown={(event) => {
          if (open && event.key === 'Escape' && !event.defaultPrevented) {
            setOpen(false);
            trigger.current?.focus();
          }
        }}
      >
        <Popover
          opened={open}
          onChange={setOpen}
          keepMounted
          withinPortal={false}
          position="bottom-start"
          withRoles={false}
          closeOnEscape={false}
          width="min(420px, 100vw - 32px)"
          transitionProps={{ duration: 0 }}
        >
          <Popover.Target>
            <div className={styles.triggers}>
              <button
                type="button"
                ref={!telegram ? trigger : undefined}
                aria-expanded={open && !telegram}
                aria-controls={panel}
                disabled={pending && telegram}
                onClick={() => toggle(false)}
              >
                <FileDown size={15} aria-hidden />
                Скачать
              </button>
              <button
                type="button"
                ref={telegram ? trigger : undefined}
                aria-expanded={open && telegram}
                aria-controls={panel}
                disabled={pending && !telegram}
                onClick={() => toggle(true)}
              >
                <Send size={15} aria-hidden />
                Отправить себе
              </button>
            </div>
          </Popover.Target>
          <Popover.Dropdown className={styles.panel} id={panel}>
            {readyFile && open && !telegram && (
              <div className={styles.version}>
                {readyFile.button}
                {readyFile.error}
              </div>
            )}
            <p>Новое формирование по текущему описанию</p>
            {!onApply && parameters}
            {controls}
          </Popover.Dropdown>
        </Popover>
        {(!open || telegram) && readyFile?.error}
        {!open && failure && <p role="alert">{failure.message}</p>}
      </div>
    </>
  );
}
