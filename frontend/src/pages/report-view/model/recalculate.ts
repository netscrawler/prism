import {
  displayedPeriod,
  parameterDraft,
  validateParameter,
} from '../../../features/report-parameters';
import type { DashboardVersionMetadata, ReportParameterViewer } from '../../../shared/api';

function compatible(type: ReportParameterViewer['type'], value: unknown) {
  if (type === 'integer' || type === 'number')
    return typeof value === 'number' || typeof value === 'bigint';
  return typeof value === (type === 'boolean' ? 'boolean' : 'string');
}

export function recalculate(
  form: { fields: ReportParameterViewer[]; presets?: string[]; zone: string },
  { params, period }: Pick<DashboardVersionMetadata, 'params' | 'period'>,
) {
  const removed = Object.keys(params).filter((name) => !form.fields.some((f) => f.name === name));
  if (period && !form.presets) removed.push('Период');
  const values = Object.fromEntries(
    form.fields.map(({ name, type }) => {
      const raw = params[name];
      return [name, compatible(type, raw) ? String(raw) : undefined];
    }),
  );
  const input = parameterDraft({ fields: form.fields }, { values });
  if (form.presets && period?.from && period.to) {
    try {
      input.draft = displayedPeriod(period, form.zone);
    } catch (error) {
      // Неизвестную браузеру зону или неверную дату покажет форма пустого интервала.
      if (!(error instanceof RangeError)) throw error;
    }
  }
  // Пропуск поля с default незаметно изменил бы выборку на сервере.
  const missing: string[] = [];
  const fields = form.fields.map((field) => {
    const value = input.values[field.name];
    if (value === undefined || validateParameter(field, value)) {
      missing.push(field.title || field.name);
      input.values[field.name] = undefined;
    }
    return field.default != null || input.values[field.name] === undefined
      ? { ...field, required: true }
      : field;
  });
  return { input, fields, removed, missing };
}
