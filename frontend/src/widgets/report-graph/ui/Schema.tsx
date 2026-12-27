import { useResizeObserver } from '@mantine/hooks';
import { useQuery } from '@tanstack/react-query';
import { getComponents, readError } from '../../../shared/api';
import { Graph } from './Graph';
import { readGraph } from '../model/graph';
import { Failure } from '../../../shared/ui/Failure';
import styles from './Graph.module.css';

export default function Schema({
  text,
  selected,
  select,
}: {
  text: string;
  selected: string;
  select: (id: string) => void;
}) {
  const [ref, { width }] = useResizeObserver<HTMLDivElement>();
  const { data, error, refetch } = useQuery({
    queryKey: ['snapshot-components'],
    retry: false,
    gcTime: 0,
    queryFn: async ({ signal }) => {
      const result = await getComponents({ signal });
      if (!result.data) throw readError(result);
      return result.data;
    },
    select: (catalog) => readGraph(text, catalog).nodes,
  });
  if (error) return <Failure error={error} retry={refetch} />;
  if (!data) return <p role="status">Загружаем схему…</p>;
  return (
    <>
      {selected && !data.some((n) => n.id === selected) && (
        <p role="alert">Узла «{selected}» в этой схеме нет.</p>
      )}
      {data.length ? (
        <div ref={ref} className={styles.graph}>
          <Graph key={width} readOnly nodes={data} selected={selected} onSelect={select} />
        </div>
      ) : (
        <p>В схеме нет узлов.</p>
      )}
    </>
  );
}
