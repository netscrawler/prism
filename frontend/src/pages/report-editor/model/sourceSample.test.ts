import { expect, it } from 'vitest';
import type { EditorComponent } from '../../../shared/api';
import { sourceSample } from './sourceSample';

it.each([
  ['jira', 'project = test', true],
  ['grafana_alerts', 'active', true],
  ['prometheus', 'up', true],
  ['zabbix', '{"method":"host.get"}', true],
  ['zabbix', '{"method":"host.update"}', false],
  ['zabbix', '{', false],
  ['grafana_alerts', 'custom', false],
  ['jira', ' ', false],
  ['postgres', 'SELECT 1', false],
  ['http', 'https://example.org/', false],
  ['metabase', '42', false],
  ['appmetrica', 'https://example.org/', false],
] as const)('автоматическая выборка %s с запросом %s — %s', (kind, query, auto) => {
  const component = 'src.' + kind;
  const catalog = [
    { name: component, kind: 'source', connection: { kinds: [kind], default: 'test' } },
  ] as EditorComponent[];
  const node = { id: 'a', component, properties: { query, card_uuid: query } };
  expect(sourceSample(node, catalog, [])?.auto).toBe(false);
  expect(sourceSample(node, catalog, [{ id: 'one', kind, name: 'test' }])?.auto).toBe(auto);
});
