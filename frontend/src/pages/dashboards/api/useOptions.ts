import { useDashboardRequest } from './useDashboardRequest';
import { useDebouncedValue } from '@mantine/hooks';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useEffect } from 'react';
import { useSessionState } from '../../../entities/session';
import { isTemporaryReadError, readError, type DashboardFilterField } from '../../../shared/api';
import { validFilters, type Values } from '../model/filters';

export function useOptions(
  id: string,
  version: number,
  fields: DashboardFilterField[],
  draft: Values,
  restart: (error?: Error) => void,
  repeated = false,
  minutes = 0,
) {
  const { requestDashboard, isPublic } = useDashboardRequest(id);
  const session = useSessionState();
  const parents = new Set(fields.flatMap((field) => field.depends_on ?? []));
  const dependencies = Object.fromEntries(Object.entries(draft).filter(([id]) => parents.has(id)));
  const input = JSON.stringify(dependencies);
  const [delayed] = useDebouncedValue(input, 250);
  const choices = fields.filter((f) => f.type === 'single' || f.type === 'multi');
  const ready = input === delayed && validFilters(fields, dependencies);
  const { data, error, refetch, isFetching, isPlaceholderData } = useQuery({
    queryKey: ['dashboard-options', session.version, id, version, input],
    refetchInterval: minutes ? minutes * 60000 : false,
    enabled: (repeated || !!choices.length) && ready,
    placeholderData: keepPreviousData,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    queryFn: async ({ signal }) => {
      const response = await requestDashboard({
        body: { panels: [], options_only: true, values: dependencies },
        signal,
      });
      if (!response.data) throw readError(response);
      return response.data;
    },
  });
  useEffect(() => {
    if (data && data.version !== version) restart();
    if (error && !isTemporaryReadError(error) && 'status' in error) {
      if (isPublic) restart(error);
      else if (error.status !== 422) restart(error.status === 409 ? undefined : error);
    }
  }, [data, error, isPublic, restart, version]);
  return { data, error, refetch, isFetching, isPlaceholderData, input, delayed, ready, choices };
}
