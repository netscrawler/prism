import { skipToken, useQuery } from '@tanstack/react-query';
import { CircleAlert, CircleCheck, CircleMinus } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Link, useLocation } from 'react-router';
import { reportDeliveryKey } from '../../../entities/report';
import { isReportPath } from '../../../shared/routes';
import { useSession, useSessionState } from '../../../entities/session';
import { apiError, createTelegramLink, deleteTelegramLink } from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { copySecret, SecretCopy } from './SecretCopy';
import styles from './Telegram.module.css';

type Command = { value: string; expires: number; chat?: string; notice?: string };
const unknownIssue =
  'Не удалось подтвердить выдачу кода. Проверьте привязку или запросите новый код.';
const unknownRemoval = 'Не удалось подтвердить отвязку. Проверьте статус перед повтором.';

export function useTelegramCode(linked?: boolean) {
  const [command, setCommand] = useState<Command | 'expired' | 'pending'>();
  const [retryAt, setRetryAt] = useState(0);
  const [now, setNow] = useState(Date.now);
  const expires = typeof command === 'object' ? command.expires : 0;
  if (linked && command) setCommand(undefined);
  else if (expires && expires <= now) setCommand('expired');
  if (retryAt && retryAt <= now) setRetryAt(0);

  useEffect(() => {
    if (!expires && !retryAt) return;
    const update = () => setNow(Date.now());
    const timer = window.setInterval(update, 1000);
    document.addEventListener('visibilitychange', update);
    return () => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', update);
    };
  }, [expires, retryAt]);

  const seconds = Math.ceil((expires - now) / 1000);
  const retrySeconds = retryAt ? Math.ceil((retryAt - now) / 1000) : 0;
  return { command, setCommand, seconds, retrySeconds, setRetryAt, setNow };
}

export function Telegram({
  command,
  setCommand,
  seconds,
  retrySeconds,
  setRetryAt,
  setNow,
}: ReturnType<typeof useTelegramCode>) {
  const { state: origin } = useLocation();
  const linked = useSession().telegram_linked;
  const { refreshProfile, clearFailure, state, version } = useSessionState();
  // Код привязки живёт дольше стандартных пяти минут хранения неактивного запроса.
  useQuery({
    queryKey: reportDeliveryKey(version, origin?.reportId, origin?.deliveryKey),
    queryFn: skipToken,
  });
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState<'issue' | 'check' | 'unlink'>();
  const [checked, setChecked] = useState<'check' | 'unlink' | 'failed'>();
  const [failure, setFailure] = useState<string | undefined>(
    command === 'pending' && state.failure?.path !== '/api/v1/auth/telegram-link'
      ? unknownIssue
      : undefined,
  );
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => pending.current?.abort(), []);

  async function run(action: 'issue' | 'check' | 'unlink') {
    if (pending.current) return;
    clearFailure('/api/v1/auth/telegram-link');
    const request = new AbortController();
    const { signal } = request;
    pending.current = request;
    setConfirm(false);
    setBusy(action);
    setFailure(undefined);
    setChecked(undefined);
    try {
      if (action !== 'check') {
        if (action === 'issue') setCommand('pending');
        const send = action === 'issue' ? createTelegramLink : deleteTelegramLink;
        const result = await send({ signal }).catch(() => undefined);
        if (signal.aborted) return;
        const detail = apiError({ error: result?.error, response: result?.response });
        const { status } = detail;
        if (action === 'issue') {
          const time = Date.now();
          setNow(time);
          if (status === 429) {
            setCommand(command === 'pending' ? undefined : command);
            const seconds = Number(detail.retryAfter);
            if (Number.isSafeInteger(seconds) && seconds > 0) setRetryAt(time + seconds * 1000);
            setFailure('Можно получить до 5 кодов в час.');
            return;
          }
          setCommand(undefined);
          const data = result?.data;
          if (
            status === 201 &&
            typeof data?.code === 'string' &&
            /^[A-Za-z0-9_-]{22}$/.test(data.code) &&
            typeof data.expires_at === 'string' &&
            Number.isFinite(Date.parse(data.expires_at))
          ) {
            const expires = Date.parse(data.expires_at);
            if (expires <= time) {
              setCommand('expired');
              return;
            }
            if (data.bot_available !== true) {
              setFailure('Бот Telegram недоступен. Обратитесь к администратору.');
              return;
            }
            const bot = data.bot_username;
            const chat =
              typeof bot === 'string' && /^[A-Za-z][A-Za-z0-9_]{4,31}$/.test(bot)
                ? 'https://t.me/' + bot
                : undefined;
            const issued = { value: '/link ' + data.code, expires, chat };
            setCommand(issued);
            if (!chat) return;

            void copySecret(issued.value).then((notice) => {
              setCommand((current) => (current === issued ? { ...issued, notice } : current));
            });
            try {
              window.open(chat, '_blank', 'noopener,noreferrer');
            } catch {
              // При запрете всплывающих окон остаётся обычная ссылка.
            }
            return;
          }
          if (status !== 409 || detail.error !== 'telegram_already_linked') {
            setFailure(status && status >= 400 && status < 500 ? detail.message : unknownIssue);
            return;
          }
        } else if (status !== 204) {
          setFailure(status && status >= 400 && status < 500 ? detail.message : unknownRemoval);
        }
      }
      const result = await refreshProfile(signal);
      if (result.ok) setChecked(action === 'unlink' ? 'unlink' : 'check');
      else {
        setChecked('failed');
        setFailure((previous) => previous ?? 'Не удалось проверить привязку. Повторите проверку.');
      }
    } finally {
      pending.current = null;
      setBusy(undefined);
    }
  }

  let result;
  if (checked === 'check' || checked === 'unlink') {
    if (linked) result = 'Привязка найдена.';
    else if (checked === 'unlink') result = 'Telegram отвязан.';
    else if (typeof command === 'object')
      result = 'Ещё не привязано. Повторите проверку после отправки команды.';
    else result = 'Ещё не привязано. Повторите проверку или запросите новый код.';
  }

  return (
    <div className={styles.telegram}>
      <div className={styles.row}>
        <strong>Telegram</strong>
        <span className={styles.status} role="status">
          {checked === 'failed' ? (
            <>
              <CircleAlert size={13} aria-hidden="true" />
              Статус неизвестен
            </>
          ) : linked ? (
            <>
              <CircleCheck size={13} aria-hidden="true" />
              Привязан
            </>
          ) : (
            <>
              <CircleMinus size={13} aria-hidden="true" />
              {typeof command === 'object' && !checked ? 'Ожидаем привязку' : 'Не привязан'}
            </>
          )}
        </span>
        {linked ? (
          <button
            type="button"
            className={styles.unlink}
            disabled={!!busy}
            onClick={() => setConfirm(true)}
          >
            Отвязать Telegram
          </button>
        ) : (
          <button
            type="button"
            disabled={!!busy || retrySeconds > 0}
            onClick={(event) => {
              if (event.detail < 2) void run('issue');
            }}
          >
            {command && command !== 'pending' ? 'Новый код' : 'Привязать Telegram'}
          </button>
        )}
        <button type="button" disabled={!!busy} onClick={() => void run('check')}>
          Проверить привязку
        </button>
        {isReportPath(origin?.reportPath) && (
          <Link
            to={origin.reportPath}
            replace
            state={{
              fromCatalog: origin.fromCatalog,
              file: origin.file,
              deliveryKey: origin.deliveryKey,
            }}
          >
            Вернуться к отчёту
          </Link>
        )}
      </div>
      {!linked && command === 'expired' && (
        <p role="status">
          Срок действия кода истёк.{!result && ' Проверьте привязку или запросите новый код.'}
        </p>
      )}
      {!linked && typeof command === 'object' && (
        <>
          <p>
            Вставьте и отправьте команду в личном чате с ботом, затем проверьте привязку. Код
            действует 10 минут. Новый код отменяет предыдущий.
          </p>
          {command.chat ? (
            <a href={command.chat} target="_blank" rel="noopener noreferrer">
              Открыть чат
            </a>
          ) : (
            <p role="status">
              Имя бота неизвестно. Уточните его у администратора перед отправкой команды.
            </p>
          )}
          <SecretCopy
            value={command.value}
            label="Скопировать команду"
            autoNotice={command.notice}
          />
          <div className={styles.actions}>
            <span>
              Осталось {Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, '0')}
            </span>
            <button type="button" onClick={() => setCommand(undefined)}>
              Закрыть команду
            </button>
          </div>
          <p>Если Telegram ID уже занят, отвяжите его от прежней учётной записи.</p>
        </>
      )}
      {!linked && retrySeconds > 0 && <p>Повтор через {retrySeconds} с.</p>}
      {busy && <p role="status">Выполняем запрос…</p>}
      {result && !failure && <p role="status">{result}</p>}
      {failure && (
        <p role="alert">
          <CircleAlert size={15} aria-hidden="true" />
          {failure}
        </p>
      )}
      {confirm && (
        <Confirm
          title="Отвязать Telegram?"
          action="Отвязать"
          onCancel={() => setConfirm(false)}
          onConfirm={() => void run('unlink')}
        >
          <p>
            Ожидающие личные доставки в Telegram будут отменены, код привязки перестанет
            действовать.
          </p>
        </Confirm>
      )}
    </div>
  );
}
