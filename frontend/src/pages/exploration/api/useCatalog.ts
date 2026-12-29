import { getExplorationCatalog, readError } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';

export function useCatalog(account: string, connection: string, enabled: boolean) {
  return useSourceQuery(
    ['exploration', account, 'catalog', connection],
    enabled,
    async (signal) => {
      const result = await getExplorationCatalog({ query: { connection }, signal });
      if (!result.data) throw readError(result);
      return result.data;
    },
  );
}
