import { createContext, useContext } from 'react';
import { viewDashboard, viewPublicDashboard, type ViewDashboardData } from '../../../shared/api';

export const PublicAccess = createContext<{ token: string; password?: string } | null>(null);

export function useDashboardRequest(id: string) {
  const access = useContext(PublicAccess);
  function requestDashboard({
    body,
    ...options
  }: {
    body: ViewDashboardData['body'];
    signal: AbortSignal;
    parseAs?: 'text';
  }) {
    return access
      ? viewPublicDashboard({
          ...options,
          path: { token: access.token },
          body: { ...body, password: access.password },
        })
      : viewDashboard({ ...options, path: { id }, body });
  }
  return { requestDashboard, isPublic: !!access };
}
