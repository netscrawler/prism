import type { ReportParameterViewer as Field } from '../../../shared/api';
import { initialPeriod, type PeriodDraft } from './period';
import { defaults, type FieldValues } from './values';

export type ParameterDraft = { draft: PeriodDraft; values: FieldValues };

export function parameterDraft(
  {
    fields,
    defaultPeriod,
    presets,
  }: { fields: Field[]; defaultPeriod?: string; presets?: string[] },
  input?: Partial<ParameterDraft>,
) {
  const preset =
    defaultPeriod && presets?.includes(defaultPeriod) ? defaultPeriod : (presets?.[0] ?? 'custom');
  return {
    draft: input?.draft ?? initialPeriod(preset),
    values: defaults(fields, input?.values),
  };
}
