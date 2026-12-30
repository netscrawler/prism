import { periodLabels, type ParameterDraft } from '../../../features/report-parameters';
import type { ReportParameterViewer, ReportRunPeriod } from '../../../shared/api';
import styles from './Report.module.css';

export type Applied = { json: string; input: ParameterDraft };

export function AppliedConditions({
  applied,
  fields,
}: {
  applied: Applied;
  fields: ReportParameterViewer[];
}) {
  const { period } = JSON.parse(applied.json) as { period?: ReportRunPeriod };
  if (!period && !fields.length) return null;
  return (
    <span className={styles.caption}>
      <strong>Применённые условия</strong>
      {period && (
        <span>
          {'from' in period ? `[${period.from}, ${period.to})` : periodLabels[period.preset]}
        </span>
      )}
      {fields.map(({ name, title }) => {
        const value = applied.input.values[name];
        return (
          <span key={name}>
            {title || name} = {value === '' ? 'Пустая строка' : (value ?? 'Не задано')}
          </span>
        );
      })}
    </span>
  );
}
