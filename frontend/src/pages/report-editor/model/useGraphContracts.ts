import { useQuery } from '@tanstack/react-query';
import { getDictionaries, readError } from '../../../shared/api';
import { reportSchema } from '../api/reportSchema';

export function useGraphContracts(version: number, enabled = true) {
  return useQuery({
    queryKey: ['graph-contracts', version],
    // При слиянии объектов теряется допустимое имя подключения «__proto__» в http_secrets.
    structuralSharing: false,
    gcTime: 0,
    retry: false,
    enabled,
    queryFn: async ({ signal }) => {
      const [contracts, dictionaries] = await Promise.all([
        reportSchema(signal),
        getDictionaries({ signal }),
      ]);
      if (!dictionaries.data) throw readError(dictionaries);
      return { ...contracts, dictionaries: dictionaries.data };
    },
  });
}
