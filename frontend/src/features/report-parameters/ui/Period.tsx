import type { resolvePeriod, PeriodDraft } from '../model/period';

const labels: Record<string, string> = {
  today: 'Сегодня',
  yesterday: 'Вчера',
  week: 'Предыдущие 7 полных дней',
  month: 'Предыдущий календарный месяц',
};

export function Period({
  draft,
  resolved,
  presets,
  onChange,
}: {
  draft: PeriodDraft;
  resolved: ReturnType<typeof resolvePeriod>;
  presets: string[];
  onChange: (draft: PeriodDraft) => void;
}) {
  const { minutes, error, fromOffsets, toOffsets } = resolved;
  function boundary(field: 'from' | 'to', offsets: string[] = []) {
    const offset = field === 'from' ? 'fromOffset' : 'toOffset';
    return (
      <>
        <label>
          {field === 'from' ? 'Начало (включительно)' : 'Конец (не включая)'}
          <input
            type="datetime-local"
            required
            value={draft[field]}
            onChange={(event) => onChange({ ...draft, [field]: event.target.value, [offset]: '' })}
          />
        </label>
        {offsets.length > 1 && (
          <label>
            {field === 'from' ? 'Смещение начала' : 'Смещение конца'}
            <select
              required
              value={draft[offset]}
              onChange={(event) => onChange({ ...draft, [offset]: event.target.value })}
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
      <label>
        Период
        <select
          value={draft.preset}
          onChange={(event) => onChange({ ...draft, preset: event.target.value })}
        >
          {presets.map((value) => (
            <option key={value} value={value}>
              {labels[value]}
            </option>
          ))}
          <option value="custom">Произвольный интервал</option>
        </select>
      </label>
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
      {error && <small role="alert">{error}</small>}
    </>
  );
}
