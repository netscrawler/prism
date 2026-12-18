import { useForm } from '@mantine/form';
import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { isBrowserSession } from '../../../entities/session';
import { apiError, changePassword, type Me } from '../../../shared/api';
import { validateConfirmation, validateNewPassword } from '../model/password';
import authStyles from './AuthForm.module.css';
import styles from './Password.module.css';

const initialValues = { current_password: '', new_password: '', confirmation: '' };
const fields = [
  { name: 'current_password', label: 'Текущий пароль', autocomplete: 'current-password' },
  { name: 'new_password', label: 'Новый пароль', autocomplete: 'new-password' },
  { name: 'confirmation', label: 'Подтверждение пароля', autocomplete: 'new-password' },
] as const;

type Props = {
  mustChange: boolean;
  onChanged: (me: Me) => void;
  onUncertain: () => void | Promise<void>;
};

export function Password({ mustChange, onChanged, onUncertain }: Props) {
  const id = useId();
  const pending = useRef<AbortController | null>(null);
  const [failure, setFailure] = useState<{ message?: string; requestId?: string | null }>();
  const [copyStatus, setCopyStatus] = useState('');
  const form = useForm({
    initialValues,
    validate: {
      current_password: (value) => value === '' ? 'Введите текущий пароль.' : null,
      new_password: validateNewPassword,
      confirmation: (value, { new_password }) => validateConfirmation(value, new_password),
    },
  });

  useEffect(() => () => pending.current?.abort(), []);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending.current) return;

    const data = new FormData(event.currentTarget);
    const values = {
      current_password: String(data.get('current_password') ?? ''),
      new_password: String(data.get('new_password') ?? ''),
      confirmation: String(data.get('confirmation') ?? ''),
    };
    // У некоторых менеджеров паролей автозаполнение не вызывает событие ввода.
    const previous = form.getValues();
    if (fields.some(({ name }) => values[name] !== previous[name])) form.setValues(values);
    const invalid = form.validate();
    setFailure(undefined);
    setCopyStatus('');
    if (invalid.hasErrors) {
      const field = fields.find(({ name }) => invalid.errors[name]);
      if (field) form.getInputNode(field.name)?.focus();
      return;
    }

    const request = new AbortController();
    pending.current = request;
    form.setSubmitting(true);
    const { current_password, new_password } = values;
    try {
      const result = await changePassword({ body: { current_password, new_password }, signal: request.signal });
      if (request.signal.aborted) return;
      if (isBrowserSession(result.data) && !result.data.must_change_password) {
        form.reset();
        onChanged(result.data);
        return;
      }

      const error = apiError(result);
      if (error.status === 401 && error.error === 'invalid_credentials') {
        form.setFieldError('current_password', 'Текущий пароль неверен.');
        form.getInputNode('current_password')?.focus();
        setFailure({ requestId: error.requestId });
        return;
      }

      for (const { field } of error.fields) {
        if (field === 'current_password') form.setFieldError(field, 'Проверьте текущий пароль.');
        if (field === 'new_password') form.setFieldError(field, 'Проверьте длину и символы нового пароля.');
      }

      const unknownResult = !error.status || error.status >= 500 || result.response?.ok;
      setFailure({
        message: unknownResult ? 'Не удалось подтвердить смену пароля. Проверьте сессию перед повтором.' : error.message,
        requestId: error.requestId,
      });
      if (unknownResult || error.status === 401 || error.status === 403) await onUncertain();
    } finally {
      pending.current = null;
      if (!request.signal.aborted) form.setSubmitting(false);
    }
  }

  async function copyRequestId() {
    if (!failure?.requestId) return;
    try {
      await navigator.clipboard.writeText(failure.requestId);
      setCopyStatus('Код запроса скопирован.');
    } catch {
      setCopyStatus('Выделите и скопируйте код запроса вручную.');
    }
  }

  const invalidFields = fields.filter(({ name }) => form.errors[name]);
  return (
    <form
      className={authStyles.form}
      aria-labelledby={`${id}-heading`}
      aria-describedby={`${id}-notice`}
      method="post"
      noValidate
      onSubmit={submit}
    >
      <h2 id={`${id}-heading`}>{mustChange ? 'Обязательная смена пароля' : 'Смена пароля'}</h2>
      <p className={authStyles.summary} id={`${id}-notice`}>
        После смены пароля остальные сессии завершатся, а API-токены и коды привязки Telegram будут отозваны.
      </p>
      {(invalidFields.length > 0 || failure?.message || failure?.requestId) && (
        <div className={authStyles.summary} role="alert">
          {failure?.message && <p>{failure.message}</p>}
          {invalidFields.length > 0 && (
            <ul className={styles.errors}>
              {invalidFields.map(({ name, label }) => (
                <li key={name}>
                  <a href={`#${id}-${name}`} onClick={(event) => {
                    event.preventDefault();
                    form.getInputNode(name)?.focus();
                  }}>{label}. {form.errors[name]}</a>
                </li>
              ))}
            </ul>
          )}
          {failure?.requestId && (
            <>
              <p>Код запроса <code>{failure.requestId}</code></p>
              <button type="button" onClick={() => void copyRequestId()}>Скопировать код запроса</button>
            </>
          )}
        </div>
      )}
      {fields.map(({ name, label, autocomplete }) => {
        const errorId = `${id}-${name}-error`;
        const hintId = `${id}-length`;
        const error = form.errors[name];
        const describedBy = [name === 'new_password' && hintId, error && errorId]
          .filter(Boolean).join(' ');
        return (
          <div className={styles.field} key={name}>
            <label htmlFor={`${id}-${name}`}>{label}</label>
            <input
              {...form.getInputProps(name, { withError: false })}
              className={authStyles.input}
              id={`${id}-${name}`}
              name={name}
              type="password"
              autoComplete={autocomplete}
              required
              readOnly={form.submitting}
              aria-invalid={Boolean(error)}
              aria-describedby={describedBy || undefined}
            />
            {name === 'new_password' && <p id={hintId}>От 12 до 128 символов, до 512 байт.</p>}
            {error && <p id={errorId}>{error}</p>}
          </div>
        );
      })}
      <button className={authStyles.submit} type="submit" disabled={form.submitting}>Сменить пароль</button>
      <p className={styles.status} role="status">{form.submitting ? 'Меняем пароль…' : copyStatus}</p>
    </form>
  );
}
