import { useRef } from 'react';
import { seconds } from '../../../shared/seconds';
import type { Schema } from '../model/schema';
import { SchemaFields } from './SchemaFields';
import styles from './SchemaFields.module.css';

type Options = Record<string, unknown>;
const formats: Record<string, string[]> = {
  root: ['json', 'yaml', 'xml'],
  sheet: ['xlsx'],
  delimiter: ['csv'],
};
const units: Record<string, bigint> = {
  h: 3600000000000n,
  m: 60000000000n,
  s: 1000000000n,
  ms: 1000000n,
  us: 1000n,
  µs: 1000n,
  μs: 1000n,
  ns: 1n,
};

// Не округляем старую длительность при показе и не переписываем её до правки.
function timeoutSeconds(value: string) {
  const raw = value.replace(/^\+/, '');
  const part = /(\d+(?:\.\d*)?|\.\d+)(ms|[uµμ]s|ns|h|m|s)/gy;
  let ns = 0n;
  let end = 0;
  for (const match of raw.matchAll(part)) {
    const [whole, fraction = ''] = match[1]!.split('.');
    if (whole!.replace(/^0+/, '').length > 19) return;
    const digits = fraction.slice(0, 19);
    ns += (BigInt(whole + digits) * units[match[2]!]!) / 10n ** BigInt(digits.length);
    end = match.index + match[0].length;
  }
  if (!raw || end !== raw.length || ns > 9223372036854775807n || !ns) return;
  return /^([\d.]+)s$/.test(raw) ? raw.slice(0, -1) : seconds(ns);
}

export function HttpOptions({
  schema,
  value,
  onChange,
}: {
  schema: Schema;
  value: Options;
  onChange: (next: Options) => void;
}) {
  const hidden = useRef<Options>({});
  const inheritedHeader = useRef<unknown>(undefined);
  const fields = { ...schema.properties };
  delete fields.timeout;
  if (value.format)
    for (const [name, allowed] of Object.entries(formats)) {
      if (!allowed.includes(String(value.format))) delete fields[name];
    }
  if (value.auth !== 'header' && (value.auth || value.auth_header === undefined))
    delete fields.auth_header;
  const raw = String(value.timeout ?? '');
  const input = timeoutSeconds(raw);
  const invalid = !!raw && !input;
  function change(key: string, v: unknown) {
    const next = { ...value, [key]: v };
    if (v === undefined) delete next[key];
    function toggle(name: string, show: boolean) {
      if (!show && name in next) {
        hidden.current[name] = next[name];
        delete next[name];
      } else if (show && !(name in next) && name in hidden.current) {
        next[name] = hidden.current[name];
        delete hidden.current[name];
      }
    }
    if (key === 'format')
      for (const [name, allowed] of Object.entries(formats))
        toggle(name, !v || allowed.includes(String(v)));
    if (key === 'auth') {
      if (!value.auth) {
        inheritedHeader.current = value.auth_header;
        if (v !== 'header' || 'auth_header' in hidden.current) delete next.auth_header;
      }
      toggle('auth_header', v === 'header');
      if (!v && inheritedHeader.current !== undefined) next.auth_header = inheritedHeader.current;
    }
    onChange(next);
  }
  return (
    <section className={styles.group}>
      <h3>Настройки запроса</h3>
      <p>
        «Не задано» и пустая строка действуют одинаково. Формат определяется по ответу, авторизация
        — по подключению. Для секрета узла по умолчанию используется Bearer.
      </p>
      <SchemaFields
        base="/properties/options"
        fields={fields}
        required={schema.required ?? []}
        value={value}
        onChange={change}
      />
      {schema.properties?.timeout && (
        <label>
          <span>Тайм-аут, с</span>
          <input
            aria-label="Тайм-аут, с"
            name="/properties/options/timeout"
            inputMode="decimal"
            value={input ?? raw.replace(/^([\d.,]+)s$/, '$1')}
            aria-invalid={invalid}
            onChange={(e) => {
              const text = e.target.value.replace(',', '.');
              change('timeout', /^[\d.]+$/.test(text) ? text + 's' : text || undefined);
            }}
          />
          {invalid && <span className={styles.error}>Введите положительное число секунд.</span>}
          <span>Пусто — тайм-аут подключения или 30 с.</span>
        </label>
      )}
    </section>
  );
}
