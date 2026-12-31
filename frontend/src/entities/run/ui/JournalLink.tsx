import { useQueryClient } from '@tanstack/react-query';
import { useId } from 'react';
import { Link } from 'react-router';

export function JournalLink({
  reportId,
  children = 'Запуски',
}: {
  reportId: string;
  children?: string;
}) {
  const queries = useQueryClient();
  const filterKey = useId();
  return (
    <Link
      to="/runs"
      state={{ filterKey }}
      onClick={() => {
        queries.setQueryData(['list-return', 'runs-filter', filterKey], reportId);
      }}
    >
      {children}
    </Link>
  );
}
