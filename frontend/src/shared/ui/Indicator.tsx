import { CircleCheck, CircleX, TriangleAlert } from 'lucide-react';
import type { DashboardVisualization } from '../api';
import css from './Indicator.module.css';

type Value = number | string;
type View = Extract<DashboardVisualization, { value: Value | null }>;

export function format(n: Value) {
  return String(n).replace('.', ',').replace('-', '−');
}

export const alerts = {
  critical: { color: 'var(--bad)', Icon: CircleX, text: 'Критично' },
  warning: { color: 'var(--warn)', Icon: TriangleAlert, text: 'Предупреждение' },
};

function status(value: number | bigint, warning?: number, critical?: number) {
  if (critical !== undefined && value >= critical) return alerts.critical;
  if (warning !== undefined && value >= warning) return alerts.warning;
  if (warning !== undefined || critical !== undefined)
    return { color: 'var(--good)', Icon: CircleCheck, text: 'В норме' };
}

export function Indicator({ view }: { view: View }) {
  const { value, label, warning, critical } = view;
  if (value === null) return <p role="status">Нет данных</p>;
  const text = format(value);
  const state = status(typeof value === 'string' ? BigInt(value) : value, warning, critical);
  return (
    <div className={css.indicator} style={{ color: state?.color ?? 'var(--sky)' }}>
      <span className={css.label}>{label}</span>
      {'min' in view ? (
        <Scale
          arc={view.kind === 'gauge'}
          min={view.min}
          max={view.max}
          label={label}
          value={value}
        />
      ) : (
        <strong style={{ '--characters': text.length } as React.CSSProperties}>{text}</strong>
      )}
      {view.kind === 'kpi' && view.delta !== undefined && (
        <span className={css.label}>
          Изменение {Number(view.delta) > 0 && '+'}
          {format(view.delta)}
        </span>
      )}
      {view.kind === 'sparkline' && <Sparkline values={view.values} label={label} />}
      {state && (
        <>
          <span className={css.status}>
            <state.Icon size={15} aria-hidden />
            {state.text}
          </span>
          <div className={css.limits}>
            {warning !== undefined && <span>Предупреждение ≥ {format(warning)}</span>}
            {critical !== undefined && <span>Критично ≥ {format(critical)}</span>}
          </div>
        </>
      )}
    </div>
  );
}

function fraction(value: number, min: number, max: number) {
  if (max === min) return 0.5;
  if (!Number.isFinite(max - min)) return (value / 2 - min / 2) / (max / 2 - min / 2);
  return (value - min) / (max - min);
}

const arcPath = 'M24.7 136.5 A98 98 0 1 1 215.3 136.5';

function Scale({
  arc,
  min,
  max,
  label,
  value,
}: {
  arc: boolean;
  min: number;
  max: number;
  label: string;
  value: Value;
}) {
  const clipped = Math.min(max, Math.max(Number(value), min));
  let percent = 100 * fraction(clipped, min, max);
  if (
    typeof value === 'string' &&
    Number.isInteger(min) &&
    Number.isInteger(max) &&
    Number.isFinite(max - min)
  ) {
    const exact = BigInt(value);
    if (exact > min && exact < max) percent = 100 * (Number(exact - BigInt(min)) / (max - min));
  }
  return (
    <div
      className={arc ? css.arc : css.bar}
      role="meter"
      aria-label={label}
      aria-valuenow={clipped}
      aria-valuetext={format(value)}
      aria-valuemin={min}
      aria-valuemax={max}
    >
      {arc && (
        <svg viewBox="0 0 240 155" fill="none" strokeWidth="13" aria-hidden>
          <path d={arcPath} stroke="var(--bg3)" />
          <path
            d={arcPath}
            stroke="currentColor"
            pathLength="100"
            strokeDasharray={percent + ' 100'}
          />
        </svg>
      )}
      <strong>{format(value)}</strong>
      {!arc && (
        <div className={css.track}>
          <div style={{ width: percent + '%' }} />
        </div>
      )}
      <div className={css.bounds}>
        <span>{format(min)}</span>
        <span>{format(max)}</span>
      </div>
    </div>
  );
}

function Sparkline({ values, label }: { values: (Value | null)[]; label: string }) {
  // Вычитаем начало отсчёта до округления координат соседних BIGINT.
  const first = values.find((v) => typeof v === 'string');
  const origin = first === undefined ? undefined : BigInt(first);
  function coordinate(n: Value) {
    return origin === undefined ? Number(n) : Number(BigInt(n) - origin);
  }
  let min = Infinity;
  let max = -Infinity;
  for (const n of values) {
    if (n === null) continue;
    const y = coordinate(n);
    min = Math.min(min, y);
    max = Math.max(max, y);
  }
  let path = '';
  values.forEach((n, i) => {
    if (n === null) return;
    const x = 2 + 236 * fraction(i, 0, values.length - 1);
    const y = 44 - 40 * fraction(coordinate(n), min, max);
    // Нулевая линия с круглым концом оставляет видимой одиночную точку.
    path += (values[i - 1] == null ? 'M' : 'L') + x + ' ' + y + 'h0';
  });
  return (
    <svg
      viewBox="0 0 240 48"
      className={css.spark}
      role="img"
      aria-label={'Динамика «' + label + '»'}
    >
      <desc>{values.map((n) => (n === null ? 'пропуск' : format(n))).join(', ')}</desc>
      <path
        d={path}
        fill="none"
        stroke="currentColor"
        strokeWidth="2.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}
