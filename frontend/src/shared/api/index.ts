import {
  getPublicReport as sdkPublicReport,
  type GetPublicReportErrors,
  type GetPublicReportResponses as PublicResponses,
} from './generated';
import type { RequestResult } from './generated/client';

// Для точного JSON задайте parseAs: 'stream' и прочитайте успешный response через text().
// При отправке задайте body, чтобы SDK вызвал bodySerializer: () => snapshot.
export { pageParams, setCsrfProvider, setSessionObserver, type AccessFailure } from './client';
export * from './generated';
export { pages } from './pages';
export { apiError, isTemporaryReadError, readError, remainingFailure } from './errors';
export { fieldLabel, fieldSummary } from './fields';

// Hey API выводит из двух форматов ответа только HTML. Вложения приходят как Blob.
export type GetPublicReportResponses = {
  [Status in keyof PublicResponses]: PublicResponses[Status] | Blob;
};
export type GetPublicReportResponse = GetPublicReportResponses[keyof GetPublicReportResponses];
export const getPublicReport: <Throw extends boolean = false>(
  options: Parameters<typeof sdkPublicReport<Throw>>[0],
) => RequestResult<GetPublicReportResponses, GetPublicReportErrors, Throw> = sdkPublicReport;
export { isToken, readTokens } from './tokens';
export { readGroups } from './groups';
export { readUser, readUsers } from './users';
export { validActions } from './reportActions';
