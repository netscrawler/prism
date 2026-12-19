import { useQueryClient } from '@tanstack/react-query';
import { useId } from 'react';
import { Link } from 'react-router';

export function JournalLink({
  reportId,
  onOpen,
  className,
}: {
  reportId: string;
  onOpen?: (id: string) => void;
  className?: string;
}) {
  const queries = useQueryClient();
  const filterKey = useId();
  return (
    <Link
      className={className}
      id={'runs-' + reportId}
      to="/runs"
      state={{ filterKey }}
      onClick={(event) => {
        queries.setQueryData(['list-return', 'runs-filter', filterKey], reportId);
        onOpen?.(event.currentTarget.id);
      }}
    >
      Запуски
    </Link>
  );
}
