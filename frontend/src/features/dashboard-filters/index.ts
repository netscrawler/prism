export { useDashboardRequest, PublicAccess } from './api/useDashboardRequest';
export { useOptions } from './api/useOptions';
export { changeFilter, validFilters, validNumber, type Values } from './model/filters';
export { expand, hasRepeat, panelTitle, type Instance } from './model/repeat';
export { FilterFields } from './ui/FilterFields';

export function panelActionKey(version: number, account: string, key: string) {
  return ['dashboard-panel', version, account, key];
}
