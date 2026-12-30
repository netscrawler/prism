import { expect, it } from 'vitest';
import type { DashboardVariable } from '../../../shared/api';
import { createVariableEditor, variableTargets } from './variableScope';

it('учитывает переименование, удаление и новый состав области при возврате', () => {
  const { edit } = createVariableEditor();
  const targets = variableTargets({
    schema_version: 2,
    panels: [{ id: 'a' }, { id: 'b' }],
    tabs: [{ id: 'orders', items: [{ panel: 'b' }] }],
  });
  const city: DashboardVariable = {
    id: 'city',
    type: 'text',
    column: 'city',
    scope: 'tab',
    target: 'orders',
    exclude: ['a', 'b'],
  };
  const away = edit(city, { scope: 'dashboard' }, targets);
  const renamed = edit(away, { id: 'place' }, targets);
  expect(edit(renamed, { scope: 'tab' }, targets).exclude).toEqual(['b']);
  expect(edit({ ...away }, { scope: 'tab' }, targets).exclude).toBeUndefined();
});

it('не переносит исключения и цель на новую панель с прежним ID', () => {
  const { edit, prune } = createVariableEditor();
  const panels = [{ id: 'panel_1' }, { id: 'panel_2' }];
  const targets = variableTargets({ schema_version: 2, panels });
  const city: DashboardVariable = {
    id: 'city',
    type: 'text',
    column: 'city',
    scope: 'dashboard',
    exclude: ['panel_2'],
  };
  const panel = edit(city, { scope: 'panel', target: 'panel_2' }, targets);
  const away = edit(panel, { scope: 'tab' }, { ...targets, tab: [{ id: 'tab_1', panels: [] }] });
  prune({ schema_version: 2, panels: [panels[0]!], tabs: [{ id: 'tab_1' }], variables: [away] });
  expect(edit(away, { scope: 'panel' }, targets).target).toBe('panel_1');
  expect(edit(away, { scope: 'dashboard' }, targets).exclude ?? []).toEqual([]);
});
