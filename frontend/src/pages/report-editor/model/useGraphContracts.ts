import { reportHeaders, useDraft } from '../../../entities/report-draft';
import { useQuery } from '@tanstack/react-query';
import { getDictionaries, readError } from '../../../shared/api';
import { reportSchema } from '../api/reportSchema';

export function useGraphContracts(version: number, enabled = true, dataset = false) {
  const { draft } = useDraft();
  const headers = dataset ? {} : reportHeaders(draft?.base.id, draft?.connectionDraft);
  return useQuery({
    queryKey: ['graph-contracts', version, headers],
    // При слиянии объектов теряется допустимое имя подключения «__proto__» в http_secrets.
    structuralSharing: false,
    gcTime: 0,
    retry: false,
    enabled,
    queryFn: async ({ signal }) => {
      const [contracts, dictionaries] = await Promise.all([
        reportSchema(signal),
        getDictionaries({ signal, headers }),
      ]);
      if (!dictionaries.data) throw readError(dictionaries);
      return { ...contracts, dictionaries: dictionaries.data };
    },
  });
}
