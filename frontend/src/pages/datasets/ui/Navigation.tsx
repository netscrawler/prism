import { ArrowLeft } from 'lucide-react';
import type { ReactNode } from 'react';
import { Link, NavLink, useLocation } from 'react-router';
import { pageParams } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { ActionBar } from '../../../shared/ui/ActionBar';
import styles from '../../../shared/ui/Resource.module.css';
import css from './Datasets.module.css';

export function Actions({ children }: { children?: ReactNode }) {
  const { state } = useLocation();
  return (
    <ActionBar>
      <Link to="/datasets" state={state}>
        <ArrowLeft size={15} aria-hidden /> К наборам данных
      </Link>
      {children}
    </ActionBar>
  );
}

export function Tabs({
  id,
  canView = true,
  author = true,
}: {
  id: string;
  canView?: boolean;
  author?: boolean;
}) {
  const { state } = useLocation();
  return (
    <nav className={css.tabs} aria-label="Разделы набора данных">
      <NavLink end to={linkTo('/datasets/:id', { id })} state={state}>
        Обзор
      </NavLink>
      {canView && (
        <NavLink to={linkTo('/datasets/:id/edit', { id })} state={state}>
          Редактор
        </NavLink>
      )}
      <NavLink to={linkTo('/datasets/:id/data', { id })} state={state}>
        Данные
      </NavLink>
      {canView && (
        <>
          <NavLink to={linkTo('/datasets/:id/parameters', { id })} state={state}>
            Параметры
          </NavLink>
          <NavLink to={linkTo('/datasets/:id/refresh', { id })} state={state}>
            Обновление
          </NavLink>
          <NavLink to={linkTo('/datasets/:id/dependencies', { id })} state={state}>
            Зависимости
          </NavLink>
          <NavLink to={linkTo('/datasets/:id/history', { id })} state={state}>
            История
          </NavLink>
          <NavLink to={linkTo('/datasets/:id/runs', { id })} state={state}>
            Запуски
          </NavLink>
          {author && (
            <NavLink to={linkTo('/datasets/:id/access', { id })} state={state}>
              Доступ
            </NavLink>
          )}
        </>
      )}
    </nav>
  );
}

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
