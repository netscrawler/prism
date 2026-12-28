import { useId, useLayoutEffect, useState } from 'react';
import { RotateCcw } from 'lucide-react';
import type { FieldError, ReportParameterViewer as Field } from '../../../shared/api';
import { initialPeriod, resolvePeriod, type PeriodDraft } from '../model/period';
import { defaults, resolveValues, snapshot, type FieldValues } from '../model/values';
import { Period } from './Period';
import { Options } from './Options';
import styles from './Parameters.module.css';

export type ParameterDraft = { draft: PeriodDraft; values: FieldValues };
type Props = {
  initial?: Partial<ParameterDraft>;
  remember?: (input: ParameterDraft) => void;
  onUnavailable?: (error: Error & { requestId?: string }) => void;
  zone: string;
  fields: Field[];
  presets?: string[];
  defaultPeriod?: string;
  reportId?: string;
  changed?: ReadonlySet<string>;
  errors?: FieldError[];
  errorsFor?: string;
  actual?: { from: string; to: string };
  onSnapshot?: (json: string | null) => void;
  locked?: boolean;
  onApply?: (json: string) => void;
};

export function Parameters({
  initial,
  remember,
  onUnavailable,
  zone,
  fields,
  presets,
  defaultPeriod,
  reportId,
  changed,
  errors = [],
  errorsFor,
  actual,
  onSnapshot,
  locked,
  onApply,
}: Props) {
  const prefix = useId();
  const preset =
    defaultPeriod && presets?.includes(defaultPeriod) ? defaultPeriod : (presets?.[0] ?? 'custom');
  const reset = (input?: Partial<ParameterDraft>) => ({
    draft: input?.draft ?? initialPeriod(preset),
    values: defaults(fields, input?.values),
  });
  const [{ draft, values }, setInput] = useState(() => reset(initial));
  function update(input: ParameterDraft) {
    setInput(input);
    remember?.(input);
  }
  const resolved = presets ? resolvePeriod(draft, zone) : {};
  const { period } = resolved;
  if (period && 'from' in period && (draft.fromExact || draft.toExact)) actual = period;
  const { params, errors: localErrors } = resolveValues(fields, values);
  const valid = params !== undefined && (!presets || !!period);
  const json = valid ? snapshot(params, period) : null;
  useLayoutEffect(() => onSnapshot?.(json), [json, onSnapshot]);
  if (!presets && fields.length === 0) return null;
  // Сравниваем с лексемой из снимка, чтобы соседние значения int64 оставались различимы.
  const applied =
    errors.length && errorsFor
      ? JSON.parse(errorsFor, (_key, value: unknown, context?: { source?: string }) =>
          typeof value === 'number' ? (context?.source ?? String(value)) : value,
        )
      : undefined;
  const periodErrors =
    presets && (!applied || JSON.stringify(applied.period) === JSON.stringify(period))
      ? errors.filter((e) => e.path === '/period')
      : [];
  const invalid = new Map<string, string>();
  if (periodErrors.length) invalid.set(prefix + '/period', 'Период');
  const controls = fields.map((f) => {
    const title = f.title || f.name;
    const path = '/params/' + f.name;
    const key = prefix + path;
    const original =
      applied && Object.hasOwn(applied.params, f.name) ? String(applied.params[f.name]) : '';
    const messages =
      !applied || original === (values[f.name] ?? '') ? errors.filter((e) => e.path === path) : [];
    if (messages.length) invalid.set(key, title);
    return { f, title, key, messages };
  });
  return (
    <form
      aria-label="Параметры отчёта"
      className={styles.form}
      onSubmit={(event) => {
        event.preventDefault();
        if (json && !locked) onApply?.(json);
      }}
    >
      <div className={styles.heading}>
        <span>Часовой пояс · {zone}</span>
        {presets && actual && (
          <span>
            Фактический период · [{actual.from}, {actual.to})
          </span>
        )}
      </div>
      {invalid.size > 0 && (
        <div className={styles.summary} role="group" aria-label="Ошибки формы">
          Проверьте поля
          {Array.from(invalid, ([id, title]) => (
            <button
              type="button"
              key={id}
              aria-controls={id}
              onClick={() => document.getElementById(id)?.focus()}
            >
              {title}
            </button>
          ))}
        </div>
      )}
      <div className={styles.fields}>
        {presets && (
          <Period
            id={prefix + '/period'}
            errors={periodErrors}
            draft={draft}
            resolved={resolved}
            presets={presets}
            onChange={(draft) => update({ draft, values })}
          />
        )}
        {controls.map(({ f, title, key, messages }) => {
          const value = values[f.name];
          const select = (v: string | undefined) =>
            update({ draft, values: { ...values, [f.name]: v } });
          const error = localErrors[f.name];
          const dynamic = f.has_options && !f.enum;
          const optionsId = dynamic && !changed?.has(f.name) ? reportId : undefined;
          const input = {
            id: key,
            required: f.required && (f.enum !== undefined || value !== ''),
            // Префикс отличает пустую строку в enum от пропуска.
            value: f.enum && value !== undefined ? '=' + value : (value ?? ''),
            'aria-describedby': key + '-info',
            'aria-invalid': Boolean(error || messages.length),
            onChange: (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) =>
              select(
                f.enum && e.target.value ? e.target.value.slice(1) : e.target.value || undefined,
              ),
          };
          return (
            <div className={styles.field} key={f.name}>
              <label htmlFor={key}>
                {title}
                {f.required && <span aria-hidden> *</span>}
              </label>
              {f.enum || f.type === 'boolean' ? (
                <select {...input}>
                  <option value="">Не задано</option>
                  {f.enum ? (
                    f.enum.map((v) => (
                      <option key={String(v)} value={'=' + v}>
                        {v === '' ? 'Пустая строка' : String(v)}
                      </option>
                    ))
                  ) : (
                    <>
                      <option value="true">Да</option>
                      <option value="false">Нет</option>
                    </>
                  )}
                </select>
              ) : (
                <input
                  {...input}
                  type={f.type === 'date' ? 'date' : 'text'}
                  inputMode={
                    f.type === 'integer' ? 'numeric' : f.type === 'number' ? 'decimal' : undefined
                  }
                  placeholder={
                    value === ''
                      ? 'Пустая строка'
                      : f.type === 'datetime'
                        ? '2026-01-01T12:00:00+03:00'
                        : undefined
                  }
                />
              )}
              <div id={key + '-info'}>
                {f.description && <small>{f.description}</small>}
                {dynamic && !optionsId && (
                  <small>
                    Источник вариантов не проверен. При ручном вводе список не загружается.
                  </small>
                )}
                {error && <small className={styles.error}>{error}</small>}
                {messages.map((m, i) => (
                  <small role="alert" key={i}>
                    {m.message || 'Проверьте значение.'}
                  </small>
                ))}
              </div>
              {optionsId && (
                <Options
                  key={optionsId + ':' + f.type}
                  onUnavailable={onUnavailable}
                  id={optionsId}
                  name={f.name}
                  title={title}
                  manual={
                    f.type === 'boolean'
                      ? 'Выберите «Да» или «Нет» в поле выше.'
                      : 'Введите значение вручную.'
                  }
                  select={select}
                />
              )}
            </div>
          );
        })}
        <div className={styles.actions}>
          <button
            type="button"
            onClick={() => {
              update(reset());
            }}
          >
            <RotateCcw size={15} aria-hidden />
            Сбросить
          </button>
          {onApply && (
            <button type="submit" disabled={!valid || locked}>
              Применить
            </button>
          )}
        </div>
      </div>
    </form>
  );
}
