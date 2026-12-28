import { Plus, Trash2 } from 'lucide-react';
import { flushSync } from 'react-dom';
import { removeAction } from './listActions';
import styles from './NodeForm.module.css';

const path = '/properties/casts';
const targets = {
  string: 'Текст',
  int32: 'Целое (32 бита)',
  int64: 'Целое (64 бита)',
  float32: 'Вещественное (32 бита)',
  float64: 'Вещественное (64 бита)',
  decimal: 'Десятичное (18, 4)',
  bool: 'Логическое',
  date: 'Дата',
  timestamp: 'Дата и время',
  json: 'JSON',
};
const date = (type: string) => type === 'date' || type === 'timestamp';
export const rounded = (type: string) => ['int32', 'int64', 'decimal'].includes(type);
export const responses = (
  <>
    <option value="null">Заменить на NULL</option>
    <option value="fail">Остановить узел</option>
  </>
);

export const targetOptions = Object.entries(targets).map(([key, title]) => (
  <option value={key} key={key}>
    {title}
  </option>
));
export const roundingOptions = (
  <>
    <option value="half_away">Математическое</option>
    <option value="half_even">При равенстве к чётному</option>
    <option value="trunc">К нулю</option>
    <option value="floor">Вниз</option>
    <option value="ceil">Вверх</option>
  </>
);

type Rule = {
  column: string;
  target_type: string;
  format?: string;
  rounding?: string;
  on_error?: string;
};

type Props = {
  columns: string;
  properties: Record<string, unknown>;
  onChange: (key: string, value: unknown) => void;
};

export function CastRules({ columns, properties, onChange }: Props) {
  const rules = (properties.casts ?? []) as Rule[];
  function add() {
    flushSync(() => onChange('casts', [...rules, { column: '', target_type: 'string' }]));
    document.getElementById(columns + '-' + rules.length)?.focus();
  }

  return (
    <>
      <label>
        При ошибке
        <select
          name="/properties/on_error"
          value={String(properties.on_error ?? 'null')}
          onChange={(e) => onChange('on_error', e.target.value)}
        >
          {responses}
        </select>
      </label>
      {rules.map((rule, index) => {
        const base = path + '/' + index + '/';
        const number = index + 1;
        function update(key: keyof Rule, value: string) {
          const next = { ...rule, [key]: value };
          if (!value && key !== 'column') delete next[key];
          if (key === 'target_type') {
            if (!date(value)) delete next.format;
            if (!rounded(value)) delete next.rounding;
          }
          onChange(
            'casts',
            rules.map((item, i) => (index === i ? next : item)),
          );
        }

        return (
          <div className={styles.cast} key={index}>
            <label>
              Поле {number}
              <input
                required
                id={columns + '-' + index}
                name={base + 'column'}
                list={columns}
                value={rule.column ?? ''}
                onChange={(e) => update('column', e.target.value)}
              />
            </label>
            <button
              aria-label={'Удалить правило ' + number}
              {...removeAction(path, index, rules.length, () =>
                onChange(
                  'casts',
                  rules.filter((_, i) => i !== index),
                ),
              )}
            >
              <Trash2 size={14} />
            </button>
            <label>
              Тип
              <select
                required
                aria-label={'Тип ' + number}
                name={base + 'target_type'}
                value={rule.target_type ?? ''}
                onChange={(e) => update('target_type', e.target.value)}
              >
                {!Object.hasOwn(targets, rule.target_type) && (
                  <option value={rule.target_type ?? ''}>Выберите тип…</option>
                )}
                {targetOptions}
              </select>
            </label>
            {date(rule.target_type) && (
              <label>
                Формат даты
                <input
                  aria-label={'Формат даты ' + number}
                  name={base + 'format'}
                  value={rule.format ?? ''}
                  placeholder={rule.target_type === 'date' ? '%d.%m.%Y' : '%d.%m.%Y %H:%M:%S'}
                  onChange={(e) => update('format', e.target.value)}
                />
              </label>
            )}
            {rounded(rule.target_type) && (
              <label>
                Округление{rule.target_type === 'decimal' && ' до 4 знаков'}
                <select
                  aria-label={'Округление ' + number}
                  name={base + 'rounding'}
                  value={rule.rounding ?? 'half_away'}
                  onChange={(e) => update('rounding', e.target.value)}
                >
                  {roundingOptions}
                </select>
              </label>
            )}
            <label>
              При ошибке
              <select
                aria-label={'При ошибке ' + number}
                name={base + 'on_error'}
                value={rule.on_error ?? ''}
                onChange={(e) => update('on_error', e.target.value)}
              >
                <option value="">Как у узла</option>
                {responses}
              </select>
            </label>
          </div>
        );
      })}
      {new Set(rules.map((rule) => rule.column)).size !== rules.length && (
        <p className={styles.error}>Имена полей не должны повторяться.</p>
      )}
      <button id={'add-' + path} data-field={path} onClick={add}>
        <Plus size={14} /> Добавить правило
      </button>
    </>
  );
}
