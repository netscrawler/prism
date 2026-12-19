import { useId, useState } from 'react';
import { RotateCcw } from 'lucide-react';
import type { FieldError, ReportParameterViewer as Field } from '../../../shared/api';
import { initialPeriod, resolvePeriod, type PeriodDraft } from '../model/period';
import { defaults, resolveValues, snapshot } from '../model/values';
import { Period } from './Period';
import { Options } from './Options';
import styles from './Parameters.module.css';

export type ParameterDraft = { draft: PeriodDraft; values: Record<string, string> };
type Props = {
  initial?: ParameterDraft;
  remember?: (input: ParameterDraft) => void;
  onUnavailable?: (error: Error & { requestId?: string }) => void;
  zone: string;
  fields: Field[];
  presets?: string[];
  defaultPeriod?: string;
  reportId?: string;
  changed?: ReadonlySet<string>;
  errors?: FieldError[];
  actual?: { from: string; to: string };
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
  errors,
  actual,
  onApply,
}: Props) {
  const prefix = useId();
  const preset =
    defaultPeriod && presets?.includes(defaultPeriod) ? defaultPeriod : (presets?.[0] ?? 'custom');
  const reset = () => ({ draft: initialPeriod(preset), values: defaults(fields) });
  const [{ draft, values }, setInput] = useState(() => initial ?? reset());
  function update(input: ParameterDraft) {
    setInput(input);
    remember?.(input);
  }
  const resolved = presets ? resolvePeriod(draft, zone) : {};
  const { period } = resolved;
  const { params, errors: localErrors } = resolveValues(fields, values);
  const valid = params !== undefined && (!presets || !!period);
  return (
    <form
      aria-label="Параметры отчёта"
      className={styles.form}
      onSubmit={(event) => {
        event.preventDefault();
        if (valid) onApply?.(snapshot(params, period));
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
      <div className={styles.fields}>
        {presets && (
          <Period
            draft={draft}
            resolved={resolved}
            presets={presets}
            onChange={(draft) => update({ draft, values })}
          />
        )}
        {fields.map((f) => {
          const title = f.title || f.name;
          const key = prefix + f.name;
          const select = (v: string) => update({ draft, values: { ...values, [f.name]: v } });
          const messages = errors?.filter((e) => e.path === '/params/' + f.name) ?? [];
          const error = localErrors[f.name];
          const input = {
            id: key,
            required: f.required,
            value: values[f.name] ?? '',
            'aria-describedby': key + '-info',
            'aria-invalid': Boolean(error || messages.length),
            onChange: (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) =>
              select(e.target.value),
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
                      <option key={v} value={v}>
                        {v}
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
                  placeholder={f.type === 'datetime' ? '2026-01-01T12:00:00+03:00' : undefined}
                />
              )}
              <div id={key + '-info'}>
                {f.description && <small>{f.description}</small>}
                {error && <small className={styles.error}>{error}</small>}
                {messages.map((m, i) => (
                  <small role="alert" key={i}>
                    {m.message || 'Проверьте значение.'}
                  </small>
                ))}
              </div>
              {reportId && f.has_options && !f.enum && !changed?.has(f.name) && (
                <Options
                  onUnavailable={onUnavailable}
                  id={reportId}
                  name={f.name}
                  title={title}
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
            <button type="submit" disabled={!valid}>
              Применить
            </button>
          )}
        </div>
      </div>
    </form>
  );
}
