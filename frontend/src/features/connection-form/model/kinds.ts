import type { Connection, ConnectionKind } from '../../../shared/api';

export const kindNames: Record<ConnectionKind, string> = {
  postgres: 'PostgreSQL',
  grafana: 'Grafana',
  prometheus: 'Prometheus',
  zabbix: 'Zabbix',
  http: 'HTTP',
  metabase: 'Metabase',
  jira: 'Jira',
  appmetrica: 'AppMetrica',
};

export function destination({ kind, postgres, properties }: Connection) {
  if (postgres)
    return postgres.host + ':' + postgres.port + ' / ' + (postgres.database || postgres.user);
  if (kind === 'prometheus' && properties.grafana)
    return [properties.grafana, properties.datasource_uid].join(' / ');
  return String(
    properties.base_url ||
      properties.url ||
      properties.JiraHost ||
      properties.domain ||
      kindNames[kind],
  );
}
