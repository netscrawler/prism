import type { ConnectionKind } from '../../../shared/api';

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
