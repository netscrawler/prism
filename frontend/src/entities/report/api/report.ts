import { rights } from './rights';
import { readPrecise } from './precise';
import {
  readError,
  getReport,
  type GetReportResponse,
  type ReportParameterViewer,
  type ReportOutputViewer,
} from '../../../shared/api';

function invalid(): never {
  throw new Error('Не удалось прочитать описание отчёта.');
}

function output(node_id: unknown, title: unknown, formats: unknown): ReportOutputViewer {
  if (
    typeof node_id !== 'string' ||
    !/^[a-z0-9_]{1,64}$/.test(node_id) ||
    typeof title !== 'string' ||
    !Array.isArray(formats) ||
    !formats.length ||
    !formats.every(
      (value) =>
        typeof value === 'string' && ['html', 'pdf', 'png', 'text', 'xlsx', 'csv'].includes(value),
    )
  )
    invalid();
  return { node_id, title, formats, dashboard: formats.includes('html') };
}

function liveMinutes(enabled: unknown, ttl: unknown) {
  if (enabled === undefined || enabled === false) return undefined;
  if (
    enabled !== true ||
    typeof ttl !== 'string' ||
    !/^[1-9]\d{0,3}$/.test(ttl) ||
    Number(ttl) > 1440
  )
    invalid();
  return Number(ttl);
}

export async function readReport(id: string, full: boolean, signal: AbortSignal) {
  const { error, response } = await getReport({ path: { id }, signal, parseAs: 'stream' });
  if (!response?.ok) throw readError({ error, response });
  return readReportResponse(response, id, full);
}

export async function readReportResponse(response: Response, id: string, full: boolean) {
  const data = (await readPrecise(response).catch(invalid)) as GetReportResponse;
  if (typeof data?.id !== 'string' || data.id.toLowerCase() !== id.toLowerCase()) invalid();
  const { active } = data;
  if (typeof active !== 'boolean') invalid();
  const hasDsl = 'dsl' in data;
  const access = rights(data);
  if (access.actions.edit !== hasDsl || (hasDsl && (!full || !data.dsl))) invalid();

  const source = hasDsl ? data.dsl : data;
  const {
    title,
    name,
    parameters = [],
    uses_period = true,
    default_period,
    period_presets,
  } = source;
  if (!Array.isArray(parameters) || typeof uses_period !== 'boolean') invalid();
  const presets = hasDsl ? ['today', 'yesterday', 'week', 'month'] : (period_presets ?? []);
  if (!Array.isArray(presets)) invalid();
  const form = {
    ...access,
    revision: String(data.revision),
    presets: uses_period ? presets : undefined,
    defaultPeriod: typeof default_period === 'string' ? default_period : 'today',
    parameters: parameters.map(
      (p: ReportParameterViewer & { options_from?: unknown }): ReportParameterViewer => {
        if (
          !p ||
          typeof p.name !== 'string' ||
          !['string', 'integer', 'number', 'boolean', 'date', 'datetime'].includes(p.type)
        )
          invalid();
        const { name, type, title, description, minimum, maximum } = p;
        return {
          name,
          type,
          title,
          description,
          minimum,
          maximum,
          default: p.default,
          enum: p.enum,
          required: p.required === true,
          has_options: hasDsl ? !!p.options_from : p.has_options === true,
        };
      },
    ),
  };
  if (typeof title !== 'string' || typeof name !== 'string') invalid();
  if (!hasDsl) {
    if (!Array.isArray(data.outputs)) invalid();
    const outputs = data.outputs.map((item) => output(item?.node_id, item?.title, item?.formats));
    const liveTtl = liveMinutes(data.live_enabled, data.cache_ttl_minutes);
    return { ...form, title, name, active, archived: false, outputs, liveTtl };
  }
  const { active: dslActive = false, nodes } = data.dsl;
  if (dslActive !== active || typeof data.archived !== 'boolean' || !Array.isArray(nodes))
    invalid();
  const outputs: ReportOutputViewer[] = [];
  for (const node of nodes) {
    if (typeof node?.component !== 'string') invalid();
    if (node.component === 'snk.report') {
      outputs.push(output(node.id, node.properties?.title || title, node.properties?.formats));
    }
  }
  let liveTtl: number | undefined;
  const { live } = data.dsl;
  if (active && !data.archived && live !== undefined) {
    if (!live || typeof live !== 'object' || Array.isArray(live)) invalid();
    liveTtl = liveMinutes(
      'enabled' in live ? live.enabled : false,
      'cache_ttl_minutes' in live ? live.cache_ttl_minutes : '10',
    );
  }
  return {
    ...form,
    title,
    name,
    active,
    archived: data.archived,
    outputs,
    liveTtl,
    updatedAt: data.updated_at,
    publicView: data.access?.all === true,
  };
}

export function selectOutput(outputs: ReportOutputViewer[], node?: string, file?: string) {
  if (node !== undefined) return outputs.find((o) => o.node_id === node && o.dashboard);
  if (file !== undefined) return outputs.find((o) => o.node_id === file && !o.dashboard);
  return outputs.find((o) => o.dashboard) ?? outputs[0];
}
