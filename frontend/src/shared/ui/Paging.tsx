import { pageParams } from '../api';
import styles from './Resource.module.css';

export function Paging({
  page,
  total,
  setPage,
}: {
  page: number;
  total: number;
  setPage: (page: number) => void;
}) {
  const { limit } = pageParams();
  const pages = Math.ceil(total / limit);
  return (
    <div className={styles.row}>
      <span role="status">Всего: {total}</span>
      {pages > 1 && (
        <>
          <button disabled={page === 1} onClick={() => setPage(page - 1)}>
            Назад
          </button>
          {page} из {pages}
          <button disabled={page === pages} onClick={() => setPage(page + 1)}>
            Далее
          </button>
        </>
      )}
    </div>
  );
}
