import { CircleAlert, LoaderCircle } from 'lucide-react';
import { useForm } from '@mantine/form';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useSessionState } from '../../../entities/session';
import type { LoginRequest } from '../../../shared/api';
import { signIn } from '../api/signIn';
import { AuthInput } from '../../../shared/ui/AuthInput';
import styles from '../../../shared/ui/AuthForm.module.css';

const labels = { login: 'Логин', password: 'Пароль' } as const;

export function Login() {
  const { state, check, recheckAfterLogin, replace, version } = useSessionState();
  const ended = state.status === 'guest' && state.ended;
  const [error, setError] = useState<Awaited<ReturnType<typeof signIn>>['error']>();
  const [checking, setChecking] = useState(false);
  const [now, setNow] = useState(0);
  const retryUntil = error?.retryUntil ?? 0;
  const remaining = Math.max(0, Math.ceil((retryUntil - now) / 1000));
  const request = useRef<AbortController | null>(null);
  const form = useForm<LoginRequest>({
    mode: 'uncontrolled',
    initialValues: { login: '', password: '' },
    validate: {
      login: (value) => (value === '' ? 'Введите логин.' : null),
      password: (value) => (value === '' ? 'Введите пароль.' : null),
    },
  });

  useEffect(() => () => request.current?.abort(), []);
  useEffect(() => {
    if (retryUntil === 0) return;
    let timeout: number;
    function refresh() {
      window.clearTimeout(timeout);
      const current = Date.now();
      setNow(current);
      const ms = retryUntil - current;
      if (ms > 0) timeout = window.setTimeout(refresh, ms % 1000 || 1000);
    }
    refresh();
    window.addEventListener('focus', refresh);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      window.clearTimeout(timeout);
      window.removeEventListener('focus', refresh);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [retryUntil]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (request.current || error?.verifySession || retryUntil > Date.now()) return;

    const values = new FormData(event.currentTarget);
    const body = {
      login: String(values.get('login') ?? ''),
      password: String(values.get('password') ?? ''),
    };
    // У некоторых менеджеров паролей автозаполнение не вызывает событие ввода.
    if (form.getValues().login !== body.login || form.getValues().password !== body.password)
      form.setValues(body);
    const invalid = form.validate();
    setError(undefined);
    if (invalid.hasErrors) {
      form.getInputNode(invalid.errors.login ? 'login' : 'password')?.focus();
      return;
    }

    const controller = new AbortController();
    request.current = controller;
    form.setSubmitting(true);
    const result = await signIn(body, controller.signal);
    request.current = null;
    if (controller.signal.aborted) return;
    form.setSubmitting(false);

    if (result.me) {
      if (ended) await recheckAfterLogin();
      else replace(result.me, version);
      return;
    }
    const failure = result.error;
    setError(failure);
    setNow(Date.now());
    for (const field of failure.fields) {
      if (field.field === 'login') form.setFieldError('login', 'Проверьте логин.');
      if (field.field === 'password') form.setFieldError('password', 'Проверьте пароль.');
    }
  }

  async function verifySession() {
    if (checking) return;
    setChecking(true);
    const status = await check({ preserveGuest: true, notifyIfChanged: true });
    if (status === 'authenticated' || status === 'restricted') return;
    setChecking(false);
    setError((current) => {
      if (!current) return current;
      return status === 'guest'
        ? {
            ...current,
            verifySession: false,
            message: 'Сессия ещё не открыта. Можно повторить вход.',
          }
        : { ...current, message: 'Не удалось проверить сессию. Повторите проверку.' };
    });
  }

  const firstError = form.errors.login ? 'login' : form.errors.password ? 'password' : null;

  return (
    <form
      className={styles.form}
      aria-labelledby="login-title"
      aria-busy={form.submitting}
      method="post"
      noValidate
      onSubmit={submit}
    >
      {ended && (
        <div className={styles.summary} role="status">
          <CircleAlert size={15} aria-hidden="true" />
          <p>Сеанс завершён. Войдите снова, чтобы вернуться.</p>
        </div>
      )}
      <AuthInput
        label={labels.login}
        name="login"
        autoComplete="username"
        autoCapitalize="none"
        key={form.key('login')}
        {...form.getInputProps('login')}
      />
      <AuthInput
        label={labels.password}
        name="password"
        autoComplete="current-password"
        type="password"
        key={form.key('password')}
        {...form.getInputProps('password')}
      />
      {(firstError || error) && (
        <div className={styles.summary} role="alert">
          <CircleAlert size={15} aria-hidden="true" />
          {error && <p>{error.message}</p>}
          {error?.verifySession && (
            <button type="button" disabled={checking} onClick={() => void verifySession()}>
              Проверить сессию
            </button>
          )}
          {firstError && (
            <button type="button" onClick={() => form.getInputNode(firstError)?.focus()}>
              {error ? `К полю «${labels[firstError]}»` : 'Заполните обязательные поля.'}
            </button>
          )}
        </div>
      )}
      {retryUntil > 0 && (
        <>
          {remaining > 0 && <p>Повторите через {remaining} с.</p>}
          <p role="status">{remaining === 0 && 'Можно повторить вход.'}</p>
        </>
      )}
      <button
        className={styles.submit}
        type="submit"
        disabled={form.submitting || remaining > 0 || error?.verifySession}
      >
        Войти
      </button>
      <details>
        <summary>Не получается войти?</summary>
        <p>
          Для локальной записи напишите администратору Prism: «Не могу войти в Prism. Помогите
          уточнить логин или сбросить пароль».
        </p>
        <p>
          Корпоративный пароль меняется в каталоге организации. За помощью обратитесь в её службу
          поддержки.
        </p>
        <button
          type="button"
          onClick={(event) => {
            event.currentTarget.closest('details')!.open = false;
            form.getInputNode('login')?.focus();
          }}
        >
          Вернуться ко входу
        </button>
      </details>
      {form.submitting && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Выполняем вход…
        </p>
      )}
      {checking && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Проверяем сессию…
        </p>
      )}
    </form>
  );
}
