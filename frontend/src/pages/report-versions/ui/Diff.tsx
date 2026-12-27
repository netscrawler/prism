import { useQuery } from '@tanstack/react-query';
import { compare } from '../api/history';
import { Failure } from '../../../shared/ui/Failure';

export function Diff({
  id,
  from,
  to,
  onUnavailable,
}: {
  id: string;
  from: number;
  to: number;
  onUnavailable: (error: Error) => void;
}) {
  const { data, error, refetch } = useQuery({
    queryKey: ['version-diff', id, from, to],
    queryFn: ({ signal }) => compare(id, from, to, signal),
    retry: false,
    gcTime: 0,
  });
  if (error) return <Failure onUnavailable={onUnavailable} error={error} retry={refetch} />;
  if (!data) return <p role="status">Сравниваем версии…</p>;
  if (!data.length) return <p role="status">Различий нет.</p>;
  return (
    <table aria-label="Сравнение версий">
      <thead>
        <tr>
          <th>Путь</th>
          <th>Было · {from}</th>
          <th>Стало · {to}</th>
        </tr>
      </thead>
      <tbody>
        {data.map(({ path, before, after }) => (
          <tr key={path}>
            <th scope="row">
              <code>{path || 'Корень'}</code>
            </th>
            {[before, after].map((value, i) => (
              <td key={i}>{value === undefined ? <em>Отсутствует</em> : <code>{value}</code>}</td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}
