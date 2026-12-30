import type { FieldError } from '../../../shared/api';
import styles from './Parameters.module.css';
import type { resolvePeriod, PeriodDraft } from '../model/period';

export const periodLabels: Record<string, string> = {
  today: 'Сегодня',
  yesterday: 'Вчера',
  week: 'Предыдущие 7 полных дней',
  month: 'Предыдущий календарный месяц',
};

export function Period({
  id,
  errors,
  draft,
  resolved,
  presets,
  onChange,
}: {
  id: string;
  errors: FieldError[];
  draft: PeriodDraft;
  resolved: ReturnType<typeof resolvePeriod>;
  presets: string[];
  onChange: (draft: PeriodDraft) => void;
}) {
  const { minutes, error, fromOffsets, toOffsets } = resolved;
  function boundary(field: 'from' | 'to', offsets: string[] = []) {
    const offset = field === 'from' ? 'fromOffset' : 'toOffset';
    const exact = field === 'from' ? 'fromExact' : 'toExact';
    return (
      <>
        <label>
          {field === 'from' ? 'Начало (включительно)' : 'Конец (не включая)'}
          <input
            type="datetime-local"
            required
            value={draft[field]}
            onChange={(event) =>
              onChange({ ...draft, [field]: event.target.value, [offset]: '', [exact]: undefined })
            }
          />
        </label>
        {offsets.length > 1 && (
          <label>
            {field === 'from' ? 'Смещение начала' : 'Смещение конца'}
            <select
              required
              value={draft[offset]}
              onChange={(event) =>
                onChange({ ...draft, [offset]: event.target.value, [exact]: undefined })
              }
            >
              <option value="">Выберите смещение</option>
              {offsets.map((value) => (
                <option key={value} value={value}>
                  UTC{value}
                </option>
              ))}
            </select>
          </label>
        )}
      </>
    );
  }
  return (
    <>
      <div className={styles.field}>
        <label htmlFor={id}>Период</label>
        <select
          id={id}
          aria-invalid={Boolean(error || errors.length)}
          aria-describedby={id + '-info'}
          value={draft.preset}
          onChange={(event) => onChange({ ...draft, preset: event.target.value })}
        >
          {presets.map((value) => (
            <option key={value} value={value}>
              {periodLabels[value]}
            </option>
          ))}
          <option value="custom">Произвольный интервал</option>
        </select>
        <div id={id + '-info'}>
          {error && <small role="alert">{error}</small>}
          {errors.map((e, i) => (
            <small key={i} role="alert">
              {e.message || 'Проверьте период.'}
            </small>
          ))}
        </div>
      </div>
      {draft.preset === 'custom' && (
        <>
          {boundary('from', fromOffsets)}
          {boundary('to', toOffsets)}
        </>
      )}
      {minutes !== undefined && (
        <small role="status">
          {Math.floor(minutes / 60)} ч{minutes % 60 ? ' ' + (minutes % 60) + ' мин' : ''}
        </small>
      )}
    </>
  );
}
