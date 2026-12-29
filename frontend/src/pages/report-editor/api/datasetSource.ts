import { useQuery } from '@tanstack/react-query';
import { useSessionState } from '../../../entities/session';
import {
  getDatasetSource,
  listDatasets,
  pages,
  readError,
  type DatasetSummary,
} from '../../../shared/api';

export function usePublishedDatasets(enabled = true) {
  const { version } = useSessionState();
  return useQuery({
    queryKey: ['published-datasets', version],
    retry: false,
    enabled,
    queryFn: async ({ signal }) => {
      const items = await pages<DatasetSummary>((query) => listDatasets({ query, signal }));
      const published = items.filter((item) => item.published);
      const names = new Set<string>();
      const duplicates = new Set<string>();
      for (const { name } of published) {
        if (names.has(name)) duplicates.add(name);
        names.add(name);
      }
      return published.map(({ id, name, level }) => ({
        id,
        level,
        label: duplicates.has(name) ? name + ' · ' + id : name,
      }));
    },
  });
}

export function useDatasetSource(id: string, version?: number) {
  const session = useSessionState();
  return useQuery({
    queryKey: ['dataset-source', session.version, id, version],
    retry: false,
    enabled: !!id && version !== 0,
    queryFn: async ({ signal }) => {
      const result = await getDatasetSource({ path: { id }, query: { version }, signal });
      if (!result.data) throw readError(result);
      return result.data;
    },
  });
}
