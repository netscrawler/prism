import { Popover } from '@mantine/core';
import { useFocusTrap } from '@mantine/hooks';
import { useQueryClient } from '@tanstack/react-query';
import { CircleAlert, FileDown, Send } from 'lucide-react';
import { useId, useLayoutEffect, useRef, useState, type ComponentProps } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import { reportDeliveryKey } from '../../../entities/report';
import { useSession, useSessionState } from '../../../entities/session';
import {
  parameterDraft,
  Parameters,
  type ParameterDraft,
} from '../../../features/report-parameters';
import { JournalLink } from '../../../entities/run';
import { createSubmission, useRetryExpired } from '../../../features/submit-run';
import { linkTo } from '../../../shared/routes';
import { deliveryFormats, deliveryKey, type DeliveryReturn } from '../model/delivery';
import { recalculate } from '../model/recalculate';
import { Caption } from './Caption';
import type { DashboardVersionMetadata, readError, ReportOutputViewer } from '../../../shared/api';
import type { useVersionFile } from './useVersionFile';
import { AppliedConditions, type Applied } from './AppliedConditions';
import styles from './Report.module.css';

type Failure = Error &
  Partial<Omit<ReturnType<typeof readError>, 'code'>> & { code?: string; canRetry?: boolean };

const retryLabels = { file: 'файл', telegram: 'Telegram', email: 'почта' };
type Mode = keyof typeof retryLabels;

type Receipt = {
  nodes: string[];
  personal: boolean;
  error?: Failure;
  sent?: string;
  until?: number;
  retry?: {
    mode: Mode;
    controller: AbortController;
    submission: ReturnType<typeof createSubmission>;
  };
};

type Props = {
  returned?: DeliveryReturn;
  form: ComponentProps<typeof Parameters> & {
    reportId: string;
    onUnavailable: (error: Error) => void;
  };
  selected: ReportOutputViewer;
  outputs: ReportOutputViewer[];
  revision: string;
  applied?: Applied;
  viewBlocked?: string;
  snapshot?: DashboardVersionMetadata;
  readyFile?: ReturnType<typeof useVersionFile>;
};

export function Receive({
  form,
  returned,
  selected,
  outputs,
  revision,
  readyFile,
  snapshot,
  applied,
  viewBlocked,
}: Props) {
  const { pathname, key, state: origin } = useLocation();
  const { telegram_linked: linked, email, personal_delivery } = useSession();
  const { version, refreshProfile, telegramUnlinked } = useSessionState();
  const client = useQueryClient();
  const queryKey = ['report-parameters', version, form.reportId, key, revision, 'delivery'];
  const unconfirmed = ['unconfirmed-run', version, form.reportId, 'delivery'];
  const [receipt, setReceipt] = useState<Receipt>(() => {
    const saved: Receipt = client.getQueryData<Receipt>(queryKey) ?? {
      nodes: returned?.nodes ?? [selected.node_id],
      personal: false,
    };
    const unknown = client.getQueryData<Failure>(unconfirmed);
    return unknown && saved.error?.canRetry === undefined ? { ...saved, error: unknown } : saved;
  });
  const { nodes, personal, error, sent, until } = receipt;
  const expired = useRetryExpired(error);
  const recovering = error?.canRetry !== undefined;
  const [open, setOpen] = useState(!!error);
  const [expanded, setExpanded] = useState(!!error);
  const [useDefaults, setUseDefaults] = useState(returned?.useDefaults ?? false);
  const historyInput = useRef<Partial<ParameterDraft> | undefined>(returned?.input);
  const saved = snapshot && recalculate(form, snapshot);
  const fromSnapshot = saved && !useDefaults;
  const blocked = fromSnapshot && saved.removed.length > 0;
  const panel = useId();
  const trigger = useRef<HTMLButtonElement>(null);
  const downloading = open && !!snapshot && !personal;
  const versionAction = useRef<HTMLDivElement>(null);
  const recalculateButton = useRef<HTMLButtonElement>(null);
  const trap = useFocusTrap(downloading && expanded);
  useLayoutEffect(() => {
    if (downloading) versionAction.current?.querySelector('button')?.focus({ preventScroll: true });
  }, [downloading]);
  function toggle(sendToSelf: boolean) {
    if (snapshot) setExpanded(false);
    setOpen(!open || personal !== sendToSelf);
    save({ personal: sendToSelf });
  }
  function save(changes: Partial<Receipt>) {
    const next = client.setQueryData<Receipt>(queryKey, (prev) => ({
      ...(prev ?? receipt),
      error: receipt.error,
      ...changes,
    }));
    if (next) setReceipt(next);
  }
  function setNodes(nodes: string[]) {
    save({ nodes });
  }
  const [draft, setDraft] = useState<string | null>(null);
  const changed = applied && draft !== applied.json;
  const restore = useRef<(input: ParameterDraft) => void>(null);
  const choices = useRef<HTMLFieldSetElement>(null);
  const navigate = useNavigate();
  const [pending, setPending] = useState<string>();
  const active = useRef<AbortController | null>(null);
  useLayoutEffect(() => () => active.current?.abort(), []);
  useLayoutEffect(() => {
    if (!until) return;
    const timer = setTimeout(() => save({ until: undefined }), Math.max(0, until - Date.now()));
    return () => clearTimeout(timer);
  }, [until]);
  const all = nodes.length === outputs.length;
  const { formats, telegram } = deliveryFormats(outputs, nodes);
  const excluded = personal && formats.has('html');
  const needsLink = personal && !linked && telegram;
  const retryBlocked = receipt.retry && (receipt.retry.mode !== 'file') !== personal;
  function disabled(mode: Mode) {
    if (
      recovering ||
      blocked ||
      pending ||
      until ||
      !draft ||
      !formats.size ||
      changed ||
      viewBlocked
    )
      return true;
    if (mode === 'file') return false;
    if (!personal_delivery[mode]) return true;
    return mode === 'email' ? !email.trim() : !linked || !telegram;
  }
  // BrowserRouter меняет запись истории до размонтирования прежнего отчёта.
  function onReport() {
    return (
      window.location.pathname === pathname && (window.history.state?.key ?? 'default') === key
    );
  }

  async function reloadProfile() {
    if (active.current || !onReport()) return;
    const controller = new AbortController();
    active.current = controller;
    setPending('Обновляем профиль…');
    const result = await refreshProfile(controller.signal);
    active.current = null;
    if (controller.signal.aborted || !onReport()) return;
    setPending(undefined);
    save({
      error: result.ok
        ? undefined
        : Object.assign(new Error('Не удалось обновить профиль.'), { code: error?.code }),
    });
  }

  async function send(mode: Mode, retry?: Receipt['retry']) {
    if (active.current || !onReport() || (retry ? retryBlocked : disabled(mode))) return;
    if (downloading) choices.current?.focus();
    const controller = retry?.controller ?? new AbortController();
    const current = retry?.submission ?? createSubmission(controller.signal);
    active.current = controller;
    setPending('Отправляем…');
    // После размонтирования или перехода к другому выходу может остаться только предупреждение.
    const interrupted = Object.assign(
      new Error('Результат предыдущей отправки неизвестен. Сначала проверьте журнал.'),
      { canRetry: false },
    );
    client.setQueryData(unconfirmed, interrupted);
    save({
      retry: undefined,
      sent: retry ? sent : (draft ?? undefined),
      error: interrupted,
    });
    try {
      if (!/^[1-9]\d{0,18}$/.test(revision) || BigInt(revision) > 9223372036854775807n)
        throw new Error('Проверьте версию отчёта.');
      const options = JSON.stringify({
        mode,
        recipient_version: mode === 'file' ? undefined : personal_delivery[mode],
        export_nodes: all ? undefined : nodes,
      });
      const result = await (retry
        ? current.retry()
        : current.start({
            id: form.reportId,
            // Сохраняем исходные числовые лексемы параметров и ревизии.
            json: `${options.slice(0, -1)},"report_revision":${revision},${draft?.slice(1)}`,
          }));
      if (!controller.signal.aborted && onReport()) {
        client.removeQueries({ queryKey: unconfirmed, exact: true });
        save({ error: undefined });
        void navigate(linkTo('/runs/:id', { id: result.run_id }));
      }
    } catch (reason) {
      if (controller.signal.aborted || !onReport()) return;
      const failure: Failure =
        reason instanceof Error ? reason : new Error('Не удалось получить отчёт.');
      if (failure.status && failure.status >= 400 && failure.status < 500)
        client.removeQueries({ queryKey: unconfirmed, exact: true });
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
        telegramUnlinked();
        failure.message = 'Telegram не привязан.';
      }
      if (failure.code === 'recipient_changed')
        failure.message =
          'Получатель изменился. Обновите профиль и проверьте данные перед отправкой.';
      if (failure.code === 'delivery_unavailable') failure.message = 'Канал отправки недоступен.';
      if (failure.code === 'email_unavailable')
        failure.message = 'В профиле нет подходящего адреса почты.';
      const seconds = Number(failure.retryAfter);
      save({
        error: failure,
        retry: failure.canRetry ? { mode, controller, submission: current } : undefined,
        until:
          failure.status === 429 && Number.isSafeInteger(seconds) && seconds > 0
            ? Date.now() + 1000 * seconds
            : undefined,
      });
    } finally {
      active.current = null;
      if (!controller.signal.aborted) setPending(undefined);
    }
  }
  const failure = pending ? undefined : error;
  const onApply =
    form.onApply &&
    ((json: string) => {
      if (failure?.status === 422 || failure?.status === 400) save({ error: undefined });
      form.onApply?.(json);
    });
  const parameters = (
    <Parameters
      {...form}
      initial={onApply ? form.initial : (returned?.input ?? saved?.input ?? form.initial)}
      remember={
        form.remember ??
        ((input) => {
          historyInput.current = input;
        })
      }
      fields={fromSnapshot ? saved.fields : form.fields}
      hideReset={!!saved}
      ref={restore}
      onApply={onApply}
      errors={failure?.fields?.length ? failure.fields : form.errors}
      errorsFor={failure?.fields?.length ? sent : form.errorsFor}
      onSnapshot={(json) => {
        setDraft(json);
        form.onSnapshot?.(json);
      }}
    />
  );
  function action(mode: Mode, label: string) {
    return (
      <button
        type="button"
        className={mode === 'file' && !snapshot && !changed ? styles.primary : undefined}
        disabled={disabled(mode)}
        onClick={(event) => {
          if (event.detail < 2) void send(mode);
        }}
      >
        {label}
      </button>
    );
  }
  const controls = (
    <div className={styles.delivery}>
      {open && applied && (form.presets || form.fields.length > 0) && (
        <div role="status">
          <AppliedConditions applied={applied} fields={form.fields} />
        </div>
      )}
      {changed && !recovering && (
        <div className={styles.triggers}>
          <button
            type="button"
            className={styles.primary}
            disabled={!draft || form.locked || !!pending}
            onClick={() => {
              if (draft) onApply?.(draft);
              choices.current?.focus();
            }}
          >
            Применить изменения
          </button>
          <button
            type="button"
            disabled={!!pending}
            onClick={() => {
              restore.current?.(applied.input);
              choices.current?.focus();
            }}
          >
            Вернуть применённые условия
          </button>
        </div>
      )}
      {viewBlocked && <p role="status">{viewBlocked}</p>}
      <fieldset ref={choices} tabIndex={-1}>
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
        {excluded && 'HTML не отправляется в Telegram. Для получения файла выберите «Скачать».'}
      </p>
      {needsLink && (
        <Link
          className={styles.back}
          to="/profile"
          onClick={() =>
            client.setQueryData<DeliveryReturn>(reportDeliveryKey(version, form.reportId, panel), {
              revision,
              nodes,
              useDefaults,
              input: applied?.input ?? historyInput.current ?? form.initial,
            })
          }
          state={{
            reportPath: pathname,
            deliveryKey: panel,
            reportId: form.reportId,
            fromCatalog: origin?.fromCatalog,
            file: selected.dashboard ? undefined : selected.node_id,
          }}
        >
          Привязать Telegram в профиле
        </Link>
      )}
      {personal ? (
        <>
          {linked && !personal_delivery.telegram && <p>Отправка в Telegram недоступна.</p>}
          {email && <strong>{email}</strong>}
          {!email.trim() ? (
            <p>В профиле нет адреса почты. Обратитесь к администратору.</p>
          ) : (
            !personal_delivery.email && <p>Отправка на почту недоступна.</p>
          )}
          <div className={styles.triggers}>
            {action('telegram', 'В мой Telegram')}
            {action('email', 'На мою почту')}
          </div>
        </>
      ) : (
        !recovering && action('file', 'Сформировать заново')
      )}
      {pending && <p role="status">{pending}</p>}
      {open && failure && (
        <>
          <p role="alert">
            <CircleAlert size={15} aria-hidden />{' '}
            {expired ? 'Срок проверки истёк. Сначала проверьте журнал.' : failure.message}
          </p>
          {['recipient_changed', 'delivery_unavailable', 'email_unavailable'].includes(
            failure.code ?? '',
          ) && (
            <button type="button" onClick={reloadProfile}>
              Обновить профиль
            </button>
          )}
          {receipt.retry && !expired && (
            <button
              type="button"
              autoFocus={!retryBlocked}
              className={retryBlocked ? undefined : styles.primary}
              disabled={retryBlocked}
              onClick={(event) => {
                if (event.detail < 2 && receipt.retry) void send(receipt.retry.mode, receipt.retry);
              }}
            >
              Проверить исходный запрос · {retryLabels[receipt.retry.mode]}
            </button>
          )}
          {recovering && (
            <>
              <JournalLink reportId={form.reportId}>Открыть журнал отчёта</JournalLink>
              <p>Возможен повтор расчёта или доставки.</p>
              <button
                type="button"
                onClick={() => {
                  client.removeQueries({ queryKey: unconfirmed, exact: true });
                  save({ error: undefined, retry: undefined });
                  choices.current?.focus();
                }}
              >
                Новый запуск
              </button>
            </>
          )}
        </>
      )}
    </div>
  );
  return (
    <>
      <div
        className={styles.receipt}
        onKeyDown={(event) => {
          if (!open || event.defaultPrevented) return;
          if (event.altKey || event.metaKey || event.ctrlKey) return;
          if (
            downloading &&
            expanded &&
            event.key.startsWith('Arrow') &&
            event.target instanceof HTMLButtonElement
          ) {
            event.preventDefault();
            return;
          }
          const action = deliveryKey(event.key, downloading, expanded);
          if (action === 'switch') {
            event.preventDefault();
            const file = versionAction.current?.querySelector('button');
            (event.target === file ? recalculateButton.current : file)?.focus();
          } else if (action === 'collapse') {
            setExpanded(false);
            recalculateButton.current?.focus({ preventScroll: true });
          } else if (action === 'close') {
            setOpen(false);
            trigger.current?.focus({ preventScroll: true });
          }
        }}
      >
        <Popover
          opened={open}
          onChange={setOpen}
          keepMounted
          withinPortal={false}
          position="bottom-start"
          middlewares={snapshot || recovering ? { size: { padding: 6 } } : undefined}
          withRoles={false}
          closeOnEscape={false}
          width="min(420px, 100vw - 32px)"
          transitionProps={{ duration: 0 }}
        >
          <Popover.Target>
            <div className={styles.triggers}>
              <button
                type="button"
                ref={!personal ? trigger : undefined}
                aria-expanded={open && !personal}
                aria-controls={panel}
                disabled={!!pending && personal}
                onClick={() => toggle(false)}
              >
                <FileDown size={15} aria-hidden />
                Скачать
              </button>
              <button
                type="button"
                ref={personal ? trigger : undefined}
                aria-expanded={open && personal}
                aria-controls={panel}
                disabled={!!pending && !personal}
                onClick={() => toggle(true)}
              >
                <Send size={15} aria-hidden />
                Отправить себе
              </button>
            </div>
          </Popover.Target>
          <Popover.Dropdown
            className={styles.panel}
            id={panel}
            tabIndex={downloading ? -1 : undefined}
            onFocus={({ target, currentTarget, relatedTarget }) => {
              if (!downloading) return;
              if (expanded && target !== currentTarget) target.scrollIntoView({ block: 'nearest' });
              // Щелчок по тексту панели не должен отдавать клавиатуру странице.
              if (
                target === currentTarget &&
                relatedTarget instanceof HTMLElement &&
                currentTarget.contains(relatedTarget)
              )
                relatedTarget.focus({ preventScroll: true });
            }}
          >
            {readyFile && open && !personal && (
              <div
                ref={versionAction}
                className={styles.version}
                onClickCapture={({ target }) => {
                  if (target instanceof Element && target.closest('button')) setExpanded(false);
                }}
              >
                {readyFile.button}
                {readyFile.error}
              </div>
            )}
            {snapshot && !personal && (
              <button
                ref={recalculateButton}
                type="button"
                aria-expanded={expanded}
                onClick={() => setExpanded(!expanded)}
              >
                Пересчитать по текущему описанию
              </button>
            )}
            <div
              ref={trap}
              className={snapshot ? styles.recalculate : undefined}
              hidden={!!snapshot && !personal && !expanded}
            >
              {snapshot && saved ? (
                <>
                  <div className={styles.caption}>
                    <strong>Снимок</strong>
                    <Caption item={snapshot} />
                  </div>
                  <p>Новый расчёт · текущая редакция {revision}. Данные могут измениться.</p>
                  <div className={styles.triggers}>
                    <button
                      type="button"
                      disabled={!!pending}
                      onClick={() => {
                        setUseDefaults(false);
                        restore.current?.(saved.input);
                      }}
                    >
                      Условия снимка
                    </button>
                    <button
                      type="button"
                      disabled={!!pending}
                      onClick={() => {
                        setUseDefaults(true);
                        restore.current?.(parameterDraft(form));
                      }}
                    >
                      Текущие значения по умолчанию
                    </button>
                  </div>
                  {blocked && (
                    <p role="alert">
                      Больше не используются · {saved.removed.join(', ')}. Выберите текущие значения
                      по умолчанию.
                    </p>
                  )}
                  {fromSnapshot && saved.missing.length > 0 && (
                    <p role="status">
                      В снимке нет подходящих значений · {saved.missing.join(', ')}
                    </p>
                  )}
                </>
              ) : (
                !recovering && <p>Новое формирование по текущему описанию</p>
              )}
              {!onApply && parameters}
              {controls}
            </div>
          </Popover.Dropdown>
        </Popover>
        {(!open || personal) && readyFile?.error}
        {!open && failure && <p role="alert">{failure.message}</p>}
      </div>
      {onApply && parameters}
    </>
  );
}
