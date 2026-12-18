import { TextInput } from '@mantine/core';
import { useForm } from '@mantine/form';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useSessionState } from '../../../entities/session';
import type { LoginRequest } from '../../../shared/api';
import { signIn } from '../api/signIn';
import styles from './AuthForm.module.css';

const labels = { login: 'Логин', password: 'Пароль' } as const;
const inputClasses = { label: styles.label, input: styles.input, error: styles.error };

export function Login() {
  const { check, replace, version } = useSessionState();
  const [visible, setVisible] = useState(false);
  const [error, setError] = useState<Awaited<ReturnType<typeof signIn>>['error']>();
  const [copyStatus, setCopyStatus] = useState('');
  const [checking, setChecking] = useState(false);
  const [retryUntil, setRetryUntil] = useState(0);
  const request = useRef<AbortController | null>(null);
  const form = useForm<LoginRequest>({
    mode: 'uncontrolled',
    initialValues: { login: '', password: '' },
    validate: {
      login: (value) => value === '' ? 'Введите логин.' : null,
      password: (value) => value === '' ? 'Введите пароль.' : null,
    },
  });

  useEffect(() => () => request.current?.abort(), []);
  useEffect(() => {
    if (retryUntil === 0) return;
    const timeout = window.setTimeout(() => setRetryUntil(0), Math.max(0, retryUntil - Date.now()));
    return () => window.clearTimeout(timeout);
  }, [retryUntil]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (request.current || error?.verifySession || retryUntil > Date.now()) return;

    const values = new FormData(event.currentTarget);
    const body = { login: String(values.get('login') ?? ''), password: String(values.get('password') ?? '') };
    // У некоторых менеджеров паролей автозаполнение не вызывает событие ввода.
    if (form.getValues().login !== body.login || form.getValues().password !== body.password) form.setValues(body);
    const invalid = form.validate();
    setError(undefined);
    setCopyStatus('');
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
      replace(result.me, version);
      return;
    }
    const failure = result.error;
    setError(failure);
    if (failure.retrySeconds) setRetryUntil(Date.now() + failure.retrySeconds * 1_000);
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
        ? { ...current, verifySession: false, message: 'Сессия ещё не открыта. Можно повторить вход.' }
        : { ...current, message: 'Не удалось проверить сессию. Повторите проверку.' };
    });
  }

  async function copyRequestId() {
    if (!error?.requestId) return;
    try {
      await navigator.clipboard.writeText(error.requestId);
      setCopyStatus('Код запроса скопирован.');
    } catch {
      setCopyStatus('Выделите и скопируйте код запроса вручную.');
    }
  }

  const firstError = form.errors.login ? 'login' : form.errors.password ? 'password' : null;

  return (
    <form className={styles.form} aria-labelledby="login-title" aria-busy={form.submitting} method="post" noValidate onSubmit={submit}>
      <h2 id="login-title">Вход</h2>
      {(firstError || error) && (
        <div className={styles.summary} role="alert">
          <p>{error?.message ?? 'Заполните обязательные поля.'}</p>
          {error?.retrySeconds ? <p>{retryUntil ? `Повторите через ${error.retrySeconds} с.` : 'Можно повторить вход.'}</p> : null}
          {error?.verifySession && (
            <button type="button" disabled={checking} onClick={() => void verifySession()}>Проверить сессию</button>
          )}
          {firstError && (
            <button type="button" onClick={() => form.getInputNode(firstError)?.focus()}>К полю «{labels[firstError]}»</button>
          )}
          {error?.requestId && (
            <>
              <p>Код запроса <code>{error.requestId}</code></p>
              <button type="button" onClick={() => void copyRequestId()}>Скопировать код запроса</button>
            </>
          )}
        </div>
      )}
      {copyStatus && <p role="status">{copyStatus}</p>}
      <TextInput
        unstyled classNames={inputClasses} label={labels.login} name="login" autoComplete="username"
        autoCapitalize="none" spellCheck={false} required withAsterisk={false}
        key={form.key('login')} {...form.getInputProps('login')}
      />
      <div className={styles.password}>
        <TextInput
          unstyled classNames={inputClasses} label={labels.password} name="password" autoComplete="current-password"
          type={visible ? 'text' : 'password'} spellCheck={false} required withAsterisk={false}
          key={form.key('password')} {...form.getInputProps('password')}
        />
        <button type="button" onClick={() => setVisible(!visible)}>{visible ? 'Скрыть пароль' : 'Показать пароль'}</button>
      </div>
      <button className={styles.submit} type="submit" disabled={form.submitting || retryUntil !== 0 || error?.verifySession}>Войти</button>
      {form.submitting && <p role="status">Выполняем вход…</p>}
      {checking && <p role="status">Проверяем сессию…</p>}
    </form>
  );
}
