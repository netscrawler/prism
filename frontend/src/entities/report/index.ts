export { readReport, readReportResponse, selectOutput } from './api/report';
export { readCatalog, checkCreatedName } from './api/list';
export { loadView, loadOptions } from './model/view';
export { readPrecise } from './api/precise';
export { deliveries, recipientsList } from './api/recipientsList';
export { ReportActions, reportMenu } from './ui/ReportActions';
export { AccessSummary, permissions } from './ui/AccessSummary';
export { RecipientLimit, DisabledCron } from './ui/DeliveryLimits';

export function reportActionKey(version: number, id: string, key: string | undefined) {
  return ['report-parameters', version, id, 'action', key];
}

export function reportDeliveryKey(version: number, id: string, key: string | undefined) {
  return ['report-parameters', version, id, 'delivery-return', key];
}
