import { useResizeObserver } from '@mantine/hooks';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { getComponents, readError } from '../../../shared/api';
import { Graph, readGraph } from '../../../widgets/report-graph';
import { Failure } from './Failure';
import styles from './Versions.module.css';

export default function Schema({ text, node }: { text: string; node?: string }) {
  const [ref, { width }] = useResizeObserver<HTMLDivElement>();
  const [selected, select] = useState(node ?? '');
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
        <p role="alert">Узла «{selected}» в этой версии нет.</p>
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
