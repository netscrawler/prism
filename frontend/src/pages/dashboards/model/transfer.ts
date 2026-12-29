import { parseSource } from '../../../entities/report-draft';
import type { DashboardDraft } from '../../../shared/api';
import { serializeLayout } from './serialize';

export function parseTransfer(raw: string): DashboardDraft {
  parseSource(raw);
  const doc = JSON.parse(raw);
  if (
    typeof doc?.name !== 'string' ||
    !doc.name.trim() ||
    (doc.description !== undefined && typeof doc.description !== 'string') ||
    doc.definition?.schema_version !== 2 ||
    !Array.isArray(doc.definition.panels) ||
    Object.keys(doc).some((key) => !['name', 'description', 'definition'].includes(key))
  )
    throw new Error('Проверьте название и определение дашборда в формате Prism v2.');
  return doc;
}

function credential(name: string) {
  const key = name.trim().replace(/[-_]/g, '').toLowerCase();
  return /(?:authorization|cookie|token|apikey|password|secret)$/.test(key);
}

function credentialParam(name: string) {
  return name.trim().toLowerCase() === 'key' || credential(name);
}

function sensitive(value: unknown, httpProperties = false): boolean {
  if (typeof value === 'string') {
    if (/\/(shared|public)\/dashboards\/|https?:\/\/[^/?#\s]+@/i.test(value)) return true;
    const start = value.indexOf('?');
    if (start < 0) return false;
    const query = new URLSearchParams(value.slice(start));
    return [...query.keys()].some(credentialParam);
  }
  if (!value || typeof value !== 'object') return false;
  const obj = value as Record<string, unknown>;
  const auth = obj.auth_header;
  if (
    typeof auth === 'string' &&
    obj.headers &&
    typeof obj.headers === 'object' &&
    Object.keys(obj.headers).some((key) => key.trim().toLowerCase() === auth.trim().toLowerCase())
  )
    return true;
  return Object.entries(obj).some(([key, child]) => {
    // В src.http поле properties.secret хранит только имя секрета Prism.
    if (httpProperties && key === 'secret') return false;
    if (httpProperties && key === 'params' && child && typeof child === 'object')
      return Object.keys(child).some(credentialParam) || sensitive(child);
    return (
      credential(key) || sensitive(child, key === 'properties' && obj.component === 'src.http')
    );
  });
}

export function exportTransfer(raw: string) {
  const { name, description, definition }: DashboardDraft = JSON.parse(raw);
  for (const panel of definition.panels) delete panel.library;
  const doc = { name, description, definition };
  if (sensitive(doc))
    throw new Error(
      'В конфигурации есть учётные данные или публичная ссылка. Уберите их перед скачиванием.',
    );
  return serializeLayout(doc, raw);
}
