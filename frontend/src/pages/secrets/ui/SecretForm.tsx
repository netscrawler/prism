import { useLayoutEffect, useRef, useState } from 'react';
import { useUnsavedForm } from '../../../shared/routes';
import { SecretField } from '../../../shared/ui/SecretField';
import styles from '../../../shared/ui/ResourceForm.module.css';
import type { Failure } from '../api/secrets';
import { corrections, secretErrors, type Input, type Issues } from '../model/form';

type Props = {
  host?: string;
  busy: boolean;
  blocked: boolean;
  failure?: Failure;
  onChange: (field: string) => void;
  onSubmit: (input: Input) => void;
};

const labels = { name: 'Имя', host: 'Хост', value: 'Значение' };

function serverErrors(failure?: Failure) {
  const issues: Issues = {};
  if (failure?.error === 'secret_name_conflict')
    issues.name = 'Секрет с таким именем уже существует.';
  for (const field of failure?.fields ?? []) {
    const key = field.field || field.path?.slice(1);
    if (field.code === 'secret_host_conflict')
      issues.host = 'Хост несовместим с узлами HTTP в связанных отчётах.';
    else if (key === 'host' || key === 'name' || key === 'value') issues[key] ??= corrections[key];
  }
  return issues;
}

export function SecretForm({ host, busy, blocked, failure, onChange, onSubmit }: Props) {
  const form = useRef<HTMLFormElement>(null);
  const refresh = useUnsavedForm(form, 'секрета', (element) =>
    Array.from(element.querySelectorAll('input')).some(
      (input) =>
        input.type !== 'checkbox' && input.value !== (input.name === 'host' ? (host ?? '') : ''),
    ),
  );
  const [local, setLocal] = useState<Issues>({});
  const errors = { ...local, ...serverErrors(failure) };
  const create = host === undefined;
  const [confirmed, setConfirmed] = useState(false);
  useLayoutEffect(() => {
    if (blocked) setConfirmed(false);
  }, [blocked]);
  const disabled = blocked || (!create && !confirmed);
  return (
    <form
      className={styles.form}
      ref={form}
      autoComplete="off"
      noValidate
      onChange={(event) => {
        if (!(event.target instanceof HTMLInputElement)) return;
        if (event.target.type === 'checkbox') return;
        setConfirmed(false);
        refresh();
        const key = event.target.name as keyof Issues;
        if (local[key]) {
          const remaining = { ...local };
          delete remaining[key];
          setLocal(remaining);
        }
        onChange(key);
      }}
      onSubmit={(event) => {
        event.preventDefault();
        if (busy || disabled) return;
        const data = new FormData(event.currentTarget);
        const input = { host: String(data.get('host')).trim(), value: String(data.get('value')) };
        const body = create ? { ...input, name: String(data.get('name')) } : input;
        const issues = secretErrors(body);
        setLocal(issues);
        if (!Object.keys(issues).length) {
          setConfirmed(false);
          onSubmit(body);
        }
      }}
    >
      <fieldset disabled={busy}>
        {Object.keys(errors).length > 0 && (
          <div role="alert">
            Исправьте поля{' '}
            {Object.keys(errors).map((key) => (
              <button
                type="button"
                key={key}
                onClick={() => {
                  const input = form.current?.elements.namedItem(key);
                  if (input instanceof HTMLInputElement) input.focus();
                }}
              >
                {labels[key as keyof Issues]}
              </button>
            ))}
          </div>
        )}
        {create && (
          <div>
            <label>
              Имя *
              <input
                name="name"
                required
                aria-invalid={!!errors.name}
                aria-describedby="secret-name"
              />
            </label>
            <p id="secret-name" role={errors.name ? 'alert' : undefined}>
              {errors.name ?? 'После создания изменить имя нельзя.'}
            </p>
          </div>
        )}
        <div>
          <label>
            Хост *
            <input
              name="host"
              required
              defaultValue={host}
              placeholder="api.example.org:443"
              spellCheck={false}
              aria-invalid={!!errors.host}
              aria-describedby="secret-host"
            />
          </label>
          <p id="secret-host" role={errors.host ? 'alert' : undefined}>
            {errors.host ?? 'Без схемы, пути и данных пользователя. Порт необязателен.'}
          </p>
        </div>
        <div>
          <SecretField
            path="value"
            label={create ? 'Значение *' : 'Новое значение *'}
            required
            invalid={!!errors.value}
            describedBy="secret-value"
          />
          <p id="secret-value" role={errors.value ? 'alert' : undefined}>
            {errors.value ?? 'От 1 до 65536 байт в UTF-8. После записи прочитать значение нельзя.'}
          </p>
        </div>
        {!create && (
          <label style={{ display: 'flex', alignItems: 'center' }}>
            <input
              type="checkbox"
              required
              disabled={blocked}
              checked={confirmed}
              onChange={(event) => setConfirmed(event.target.checked)}
              style={{ width: 'auto' }}
            />
            Подтверждаю замену для всех потребителей
          </label>
        )}
        <div className={styles.actions}>
          <button type="submit" className={styles.save} disabled={disabled}>
            {create ? 'Создать' : 'Заменить'}
          </button>
        </div>
      </fieldset>
    </form>
  );
}
